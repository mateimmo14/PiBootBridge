//go:build darwin || linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

type linuxBlockDevice struct {
	Path, Type  string
	Mountpoint  string
	Mountpoints []string
	Children    []linuxBlockDevice
}

func sameLinuxDisk(path, selected string) bool {
	device, err := os.Stat(path)
	if err != nil {
		return false
	}
	expected, err := os.Stat(selected)
	return err == nil && device.Mode()&os.ModeDevice != 0 &&
		device.Sys().(*unix.Stat_t).Rdev == expected.Sys().(*unix.Stat_t).Rdev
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
		out, err := command("lsblk", "--json", "--paths", "--output", "PATH,TYPE,MOUNTPOINT,MOUNTPOINTS", d.Path)
		if err != nil {
			return nil, nil, fmt.Errorf("could not inspect the selected USB's mounted partitions: %w", err)
		}
		var report struct {
			Devices []linuxBlockDevice `json:"blockdevices"`
		}
		if err := json.Unmarshal(out, &report); err != nil {
			return nil, nil, err
		}
		if len(report.Devices) != 1 || !sameLinuxDisk(report.Devices[0].Path, d.Path) || report.Devices[0].Type != "disk" {
			return nil, nil, fmt.Errorf("the selected USB changed while its partitions were being inspected")
		}
		var partitions []string
		collectMountedPartitions(report.Devices[0].Children, &partitions)
		for _, device := range partitions {
			var unmountErr error
			if _, err := command("udisksctl", "unmount", "--block-device", device); err == nil {
				continue
			} else {
				unmountErr = err
			}
			if _, err := command("umount", device); err != nil {
				return nil, nil, fmt.Errorf("could not unmount USB partition %s. Close any file-manager windows using it and retry: udisksctl: %v; umount: %w", device, unmountErr, err)
			}
		}
	}
	fd, err := unix.Open(d.Path, unix.O_RDWR|unix.O_EXCL|unix.O_CLOEXEC, 0)
	if err != nil && (runtime.GOOS == "darwin" || runtime.GOOS == "linux") {
		// Darwin's character disk devices reject O_EXCL even after diskutil
		// successfully unmounted every volume. Explicit unmount is the
		// device exclusivity step. Flock still
		// serializes PiBootBridge runs when O_EXCL is unsupported.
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

func collectMountedPartitions(children []linuxBlockDevice, partitions *[]string) {
	for _, child := range children {
		if child.Type == "part" && (len(child.Mountpoints) != 0 || child.Mountpoint != "") {
			*partitions = append(*partitions, child.Path)
		}
		collectMountedPartitions(child.Children, partitions)
	}
}
