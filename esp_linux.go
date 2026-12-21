//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// linuxPartitionByUUID finds the partition device of the selected disk whose
// GPT unique GUID matches.
func linuxPartitionByUUID(disk, guid string) (string, error) {
	out, err := command("lsblk", "--json", "--list", "--paths", "--output", "PATH,PKNAME,TYPE,PARTUUID", disk)
	if err != nil {
		return "", fmt.Errorf("could not list the selected disk's partitions: %w", err)
	}
	var report struct {
		Devices []struct {
			Path, Pkname, Type, Partuuid string
		} `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return "", err
	}
	for _, d := range report.Devices {
		if d.Type == "part" && d.Pkname == disk && strings.EqualFold(d.Partuuid, guid) {
			return d.Path, nil
		}
	}
	return "", fmt.Errorf("the kernel has no partition device for the EFI system partition %s on %s", guid, disk)
}

// writeInstalledFirmware mounts the installed system's EFI system partition
// with the kernel's own FAT driver, adds the new files, then checks every
// firmware file on the raw disk.
func writeInstalledFirmware(target drive, esp installedESP, add, all []firmwareFile) error {
	if err := unmountLinuxUSB(target.Path); err != nil {
		return err
	}
	part, err := linuxPartitionByUUID(target.Path, gptGUID(esp.guid))
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "pibootbridge-esp-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	if _, err := command("mount", "-t", "vfat", "-o", "rw,nosuid,nodev,noexec", part, dir); err != nil {
		return fmt.Errorf("could not mount the EFI system partition %s: %w", part, err)
	}
	writeErr := copyFirmwareInto(dir, add)
	unix.Sync()
	if _, err := command("umount", dir); err != nil {
		return fmt.Errorf("could not unmount the EFI system partition %s: %w", part, err)
	}
	if writeErr != nil {
		return writeErr
	}
	f, err := os.Open(target.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	// The partition device and the whole disk keep separate caches. Drop the
	// disk's cache so the check reads what the FAT driver wrote.
	if err := unix.IoctlSetInt(int(f.Fd()), unix.BLKFLSBUF, 0); err != nil {
		return fmt.Errorf("could not refresh the disk cache before verification: %w", err)
	}
	return verifyFirmwareFiles(f, esp, all)
}
