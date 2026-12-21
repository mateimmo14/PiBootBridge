package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// lsblkColumns are the columns PiBootBridge asks lsblk for when it checks the
// selected Linux USB. lsblk only nests children under the NAME column, so with
// these columns every version prints a flat list: the disk, then each
// partition and holder with PKNAME naming its parent. --list makes that flat
// shape explicit instead of relying on the default.
var lsblkColumns = []string{"--json", "--list", "--paths", "--output", "PATH,PKNAME,TYPE,MOUNTPOINTS"}

type linuxBlockDevice struct {
	Path     string             `json:"path"`
	Parent   string             `json:"pkname"`
	Type     string             `json:"type"`
	Mounts   []string           `json:"mountpoints"`
	Children []linuxBlockDevice `json:"children"`
}

// mountpoints drops the null placeholder util-linux before 2.40 prints for an
// unmounted device ("mountpoints": [null]), which decodes as an empty string.
func (d linuxBlockDevice) mountpoints() []string {
	var mounts []string
	for _, m := range d.Mounts {
		if m != "" {
			mounts = append(mounts, m)
		}
	}
	return mounts
}

func (d linuxBlockDevice) String() string {
	parent := d.Parent
	if parent == "" {
		parent = "none"
	}
	return fmt.Sprintf("%s (type %s, parent %s, mounted at [%s])", d.Path, d.Type, parent, strings.Join(d.mountpoints(), ", "))
}

func describeLinuxDevices(devices []linuxBlockDevice) string {
	if len(devices) == 0 {
		return "no devices"
	}
	var parts []string
	for _, d := range devices {
		parts = append(parts, d.String())
	}
	return strings.Join(parts, "; ")
}

func flattenLinuxDevices(devices []linuxBlockDevice, parent string, out *[]linuxBlockDevice) {
	for _, d := range devices {
		if d.Parent == "" {
			d.Parent = parent
		}
		children := d.Children
		d.Children = nil
		*out = append(*out, d)
		flattenLinuxDevices(children, d.Path, out)
	}
}

// parseLinuxUSB checks an lsblk report for the selected USB. The report must
// describe exactly one whole disk, the selected one, and every other entry must
// be a partition of that disk. It returns the disk and partition entries that
// are mounted. Nested output from other lsblk column choices is accepted too.
func parseLinuxUSB(out []byte, selected string, isSelected func(string) bool) ([]linuxBlockDevice, error) {
	var report struct {
		Devices []linuxBlockDevice `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return nil, fmt.Errorf("could not read lsblk's report for %s: %w", selected, err)
	}
	var devices []linuxBlockDevice
	flattenLinuxDevices(report.Devices, "", &devices)
	var roots []linuxBlockDevice
	for _, d := range devices {
		if d.Parent == "" {
			roots = append(roots, d)
		}
	}
	if len(roots) != 1 || roots[0].Type != "disk" || !isSelected(roots[0].Path) {
		return nil, fmt.Errorf("lsblk did not report %s as one whole disk; it reported %s", selected, describeLinuxDevices(devices))
	}
	disk := roots[0].Path
	var mounted []linuxBlockDevice
	for _, d := range devices {
		if d.Path != disk && (d.Type != "part" || d.Parent != disk) {
			// LVM, dm-crypt, RAID and similar holders keep the USB busy. Their
			// teardown belongs to the user, not to an automatic unmount.
			return nil, fmt.Errorf("%s is in use by %s. Close or deactivate it and retry", selected, d)
		}
		for _, m := range d.mountpoints() {
			if m == "[SWAP]" {
				return nil, fmt.Errorf("%s is active swap. Run swapoff %s and retry", d.Path, d.Path)
			}
		}
		if len(d.mountpoints()) != 0 {
			mounted = append(mounted, d)
		}
	}
	return mounted, nil
}
