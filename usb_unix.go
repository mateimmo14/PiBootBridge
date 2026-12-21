//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// sameLinuxDisk reports whether path is a block device with the same kernel
// device number as the selected disk, so /dev aliases still match.
func sameLinuxDisk(path, selected string) bool {
	var device, expected unix.Stat_t
	if unix.Stat(path, &device) != nil || unix.Stat(selected, &expected) != nil {
		return false
	}
	return device.Mode&unix.S_IFMT == unix.S_IFBLK && device.Rdev == expected.Rdev
}

func inspectLinuxUSB(path string) ([]linuxBlockDevice, error) {
	out, err := command("lsblk", append(lsblkColumns, path)...)
	if err != nil {
		return nil, fmt.Errorf("could not inspect the selected USB's partitions: %w", err)
	}
	return parseLinuxUSB(out, path, func(p string) bool { return sameLinuxDisk(p, path) })
}

// unmountLinuxUSB unmounts the selected disk and its partitions, then asks
// lsblk again until nothing on the disk is mounted.
func unmountLinuxUSB(path string) error {
	for attempt := 0; ; attempt++ {
		mounted, err := inspectLinuxUSB(path)
		if err != nil {
			return err
		}
		if len(mounted) == 0 {
			return nil
		}
		if attempt == 3 {
			return fmt.Errorf("the selected USB is still mounted after unmounting: %s. Close any file-manager windows using it and retry", describeLinuxDevices(mounted))
		}
		for _, device := range mounted {
			// udisks tracks desktop automounts and cleans up their mount
			// directories. Plain umount covers mounts udisks did not make.
			if _, err := command("udisksctl", "unmount", "--block-device", device.Path); err == nil {
				continue
			}
			for _, mountpoint := range device.mountpoints() {
				if _, err := command("umount", mountpoint); err != nil {
					return fmt.Errorf("could not unmount %s from %s. Close any file-manager windows using it and retry: %w", device.Path, mountpoint, err)
				}
			}
		}
	}
}

func lockUSB(d drive) (*os.File, func(), error) {
	before, err := os.Stat(d.Path)
	if err != nil {
		return nil, nil, err
	}
	if before.Mode()&os.ModeDevice == 0 {
		return nil, nil, fmt.Errorf("%s is not a raw device", d.Path)
	}
	if runtime.GOOS == "darwin" {
		if _, err := command("diskutil", "unmountDisk", d.ID); err != nil {
			return nil, nil, fmt.Errorf("could not unmount the selected USB: %w", err)
		}
	}
	if runtime.GOOS == "linux" {
		if err := unmountLinuxUSB(d.Path); err != nil {
			return nil, nil, err
		}
	}
	fd, err := unix.Open(d.Path, unix.O_RDWR|unix.O_EXCL|unix.O_CLOEXEC, 0)
	if err == unix.EBUSY && runtime.GOOS == "linux" {
		// Linux refuses O_EXCL while anything on the disk is mounted or held,
		// which makes it the kernel's own check that the unmount succeeded.
		return nil, nil, fmt.Errorf("the selected USB is still in use by a mount or another program. Close it and retry: %w", err)
	}
	if err != nil && runtime.GOOS == "darwin" {
		// Darwin's character disk devices reject O_EXCL even after diskutil
		// successfully unmounted every volume. The explicit unmount is the
		// exclusivity step there. Flock still serializes PiBootBridge runs.
		fd, err = unix.Open(d.Path, unix.O_RDWR|unix.O_CLOEXEC, 0)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not open the selected USB; unmount its volumes and use administrator privileges: %w", err)
	}
	f := os.NewFile(uintptr(fd), d.Path)
	release := func() { f.Close() }
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		release()
		return nil, nil, fmt.Errorf("the selected USB device changed while it was being opened")
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		release()
		return nil, nil, fmt.Errorf("could not lock the selected USB: %w", err)
	}
	return f, release, nil
}
