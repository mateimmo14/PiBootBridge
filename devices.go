package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

type drive struct {
	ID, Path, Name string
	Size, Sector   int64
}

func (d drive) String() string {
	return fmt.Sprintf("%s (%s, %.1f GiB)", d.ID, d.Name, float64(d.Size)/(1<<30))
}

func command(name string, args ...string) ([]byte, error) {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}

func drives() ([]drive, error) {
	switch runtime.GOOS {
	case "linux":
		return linuxDrives()
	case "darwin":
		return macDrives()
	case "windows":
		return windowsDrives()
	default:
		return nil, fmt.Errorf("USB discovery is unavailable on %s", runtime.GOOS)
	}
}

// linuxDrives lists every whole disk except virtual ones and disks that hold
// the running system, such as the root, boot or swap filesystems or a live
// system's boot medium. SD cards, NVMe drives and USB disks all appear.
func linuxDrives() ([]drive, error) {
	out, err := command("lsblk", "--json", "--bytes", "--nodeps", "--output", "PATH,TYPE,TRAN,MODEL,SIZE,LOG-SEC")
	if err != nil {
		return nil, err
	}
	tree, err := command("lsblk", "--json", "--list", "--paths", "--output", "PATH,PKNAME,TYPE,MOUNTPOINTS")
	if err != nil {
		return nil, err
	}
	system, err := linuxSystemDisks(tree)
	if err != nil {
		return nil, err
	}
	return parseLinuxDrives(out, system)
}

func parseLinuxDrives(out []byte, system map[string]bool) ([]drive, error) {
	var report struct {
		Devices []struct {
			Path, Type, Tran, Model string
			Size                    int64
			Sector                  int64 `json:"log-sec"`
		} `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return nil, err
	}
	var found []drive
	for _, d := range report.Devices {
		if d.Type != "disk" || d.Size <= 0 || system[d.Path] || virtualLinuxDisk(d.Path) {
			continue
		}
		name := strings.TrimSpace(d.Model)
		if name == "" {
			switch {
			case strings.HasPrefix(d.Path, "/dev/mmcblk"):
				name = "SD card"
			case d.Tran != "":
				name = strings.ToUpper(d.Tran) + " disk"
			default:
				name = "disk"
			}
		}
		found = append(found, drive{d.Path, d.Path, name, d.Size, d.Sector})
	}
	return found, nil
}

func virtualLinuxDisk(path string) bool {
	for _, prefix := range []string{"/dev/zram", "/dev/ram", "/dev/loop", "/dev/nbd", "/dev/sr", "/dev/md", "/dev/dm-"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	// eMMC boot and RPMB areas appear as disks but are not storage to boot.
	return strings.HasPrefix(path, "/dev/mmcblk") && (strings.Contains(path, "boot") || strings.HasSuffix(path, "rpmb"))
}

// systemMount reports mount points that belong to the running system. A disk
// holding any of them is never offered, because unmounting it would take the
// system down.
func systemMount(m string) bool {
	switch m {
	case "/", "/boot", "/boot/efi", "/efi", "/usr", "/var", "/home", "/cdrom", "/isodevice", "[SWAP]":
		return true
	}
	return strings.HasPrefix(m, "/run/live/") || strings.HasPrefix(m, "/run/initramfs/") ||
		strings.HasPrefix(m, "/run/archiso/") || strings.HasPrefix(m, "/lib/live/")
}

// linuxSystemDisks finds the whole disks under any system mount, following
// partitions, LVM, RAID and dm-crypt holders up to their disks.
func linuxSystemDisks(out []byte) (map[string]bool, error) {
	var report struct {
		Devices []linuxBlockDevice `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return nil, err
	}
	var devices []linuxBlockDevice
	flattenLinuxDevices(report.Devices, "", &devices)
	parents := make(map[string][]string)
	types := make(map[string]string)
	for _, d := range devices {
		if d.Parent != "" && !slices.Contains(parents[d.Path], d.Parent) {
			parents[d.Path] = append(parents[d.Path], d.Parent)
		}
		types[d.Path] = d.Type
	}
	system := make(map[string]bool)
	var climb func(string, int)
	climb = func(path string, depth int) {
		if depth > 16 {
			return
		}
		if types[path] == "disk" || len(parents[path]) == 0 {
			system[path] = true
		}
		for _, parent := range parents[path] {
			climb(parent, depth+1)
		}
	}
	for _, d := range devices {
		for _, m := range d.mountpoints() {
			if systemMount(m) {
				climb(d.Path, 0)
			}
		}
	}
	return system, nil
}

// linuxDiskPaths lists every whole disk, including system ones, for reading
// firmware from a PiBootBridge volume.
func linuxDiskPaths() []string {
	out, err := command("lsblk", "--json", "--nodeps", "--paths", "--output", "PATH,TYPE")
	if err != nil {
		return nil
	}
	var report struct {
		Devices []struct{ Path, Type string } `json:"blockdevices"`
	}
	if json.Unmarshal(out, &report) != nil {
		return nil
	}
	var paths []string
	for _, d := range report.Devices {
		if d.Type == "disk" && !virtualLinuxDisk(d.Path) {
			paths = append(paths, d.Path)
		}
	}
	return paths
}

// allDiskPaths lists every whole disk that may hold a PiBootBridge volume,
// including ones hidden from the target list.
func allDiskPaths() []string {
	if runtime.GOOS == "linux" {
		return linuxDiskPaths()
	}
	found, _ := drives()
	var paths []string
	for _, d := range found {
		paths = append(paths, d.Path)
	}
	return paths
}

func diskutilJSON(dest any, args ...string) error {
	plist, err := command("diskutil", args...)
	if err != nil {
		return err
	}
	c := exec.Command("plutil", "-convert", "json", "-o", "-", "-")
	c.Stdin = strings.NewReader(string(plist))
	out, err := c.Output()
	if err != nil {
		return fmt.Errorf("plutil: %w", err)
	}
	return json.Unmarshal(out, dest)
}

func macDrives() ([]drive, error) {
	var list struct{ WholeDisks []string }
	if err := diskutilJSON(&list, "list", "-plist", "external", "physical"); err != nil {
		return nil, err
	}
	var found []drive
	for _, id := range list.WholeDisks {
		var d struct {
			BusProtocol, MediaName string
			Size, DeviceBlockSize  int64
		}
		if err := diskutilJSON(&d, "info", "-plist", id); err != nil {
			return nil, err
		}
		// External physical disks include USB drives and card readers.
		// The internal startup disk is never listed.
		if d.Size > 0 {
			found = append(found, drive{id, "/dev/r" + id, d.MediaName, d.Size, d.DeviceBlockSize})
		}
	}
	return found, nil
}

func windowsDrives() ([]drive, error) {
	script := `$ErrorActionPreference = 'Stop'; [Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $disks = @(Get-Disk | Where-Object { -not $_.IsBoot -and -not $_.IsSystem -and $_.Size -gt 0 -and -not $_.IsOffline -and $_.BusType -ne 'File Backed Virtual' } | Select-Object Number,FriendlyName,Size,LogicalSectorSize); ConvertTo-Json -InputObject $disks -Compress`
	out, err := command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return nil, err
	}
	var disks []struct {
		Number                  int
		FriendlyName            string
		Size, LogicalSectorSize int64
	}
	if err := json.Unmarshal(out, &disks); err != nil {
		return nil, err
	}
	var found []drive
	for _, d := range disks {
		id := strconv.Itoa(d.Number)
		found = append(found, drive{id, `\\.\PhysicalDrive` + id, d.FriendlyName, d.Size, d.LogicalSectorSize})
	}
	return found, nil
}
