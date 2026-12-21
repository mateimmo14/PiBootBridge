//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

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
	fd, err := unix.Open(d.Path, unix.O_RDWR|unix.O_EXCL|unix.O_CLOEXEC, 0)
	if err != nil && runtime.GOOS == "darwin" {
		// Darwin's character disk devices reject O_EXCL even after diskutil
		// successfully unmounted every volume. The explicit unmount above is
		// the macOS exclusivity step. Flock still serializes PiBootBridge runs.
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
