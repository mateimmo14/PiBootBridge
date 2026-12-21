package main

import (
	"slices"
	"strings"
	"testing"
)

func selectedIs(want string) func(string) bool {
	return func(path string) bool { return path == want }
}

func mountedPaths(devices []linuxBlockDevice) []string {
	var paths []string
	for _, d := range devices {
		paths = append(paths, d.Path+"="+strings.Join(d.mountpoints(), ","))
	}
	return paths
}

// Captured from util-linux 2.42.4 (the Arch package) with lsblkColumns. Without
// a NAME column lsblk prints the disk and its partitions as siblings, and an
// unmounted device has an empty mountpoints list.
const lsblkArch = `{
   "blockdevices": [
      {"path": "/dev/sdb", "pkname": null, "type": "disk", "mountpoints": []},
      {"path": "/dev/sdb1", "pkname": "/dev/sdb", "type": "part", "mountpoints": ["/run/media/user/CIORBA", "/mnt/second"]},
      {"path": "/dev/sdb2", "pkname": "/dev/sdb", "type": "part", "mountpoints": []},
      {"path": "/dev/sdb3", "pkname": "/dev/sdb", "type": "part", "mountpoints": []}
   ]
}`

// Captured from util-linux 2.39.3, which prints [null] for an unmounted device.
const lsblkNullMounts = `{
   "blockdevices": [
      {"path": "/dev/sdb", "pkname": null, "type": "disk", "mountpoints": [null]},
      {"path": "/dev/sdb1", "pkname": "/dev/sdb", "type": "part", "mountpoints": [null]},
      {"path": "/dev/sdb2", "pkname": "/dev/sdb", "type": "part", "mountpoints": ["/media/user/CIORBA"]}
   ]
}`

func TestParseLinuxUSBFlatArchReport(t *testing.T) {
	mounted, err := parseLinuxUSB([]byte(lsblkArch), "/dev/sdb", selectedIs("/dev/sdb"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/dev/sdb1=/run/media/user/CIORBA,/mnt/second"}
	if got := mountedPaths(mounted); !slices.Equal(got, want) {
		t.Fatalf("mounted = %v, want %v", got, want)
	}
}

func TestParseLinuxUSBNullMountpoints(t *testing.T) {
	mounted, err := parseLinuxUSB([]byte(lsblkNullMounts), "/dev/sdb", selectedIs("/dev/sdb"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/dev/sdb2=/media/user/CIORBA"}
	if got := mountedPaths(mounted); !slices.Equal(got, want) {
		t.Fatalf("mounted = %v, want %v", got, want)
	}
}

func TestParseLinuxUSBNestedReport(t *testing.T) {
	nested := `{"blockdevices": [{"path": "/dev/sdb", "type": "disk", "mountpoints": [null],
		"children": [{"path": "/dev/sdb1", "type": "part", "mountpoints": ["/mnt/usb"]},
			{"path": "/dev/sdb2", "type": "part", "mountpoints": [null]}]}]}`
	mounted, err := parseLinuxUSB([]byte(nested), "/dev/sdb", selectedIs("/dev/sdb"))
	if err != nil {
		t.Fatal(err)
	}
	if got := mountedPaths(mounted); !slices.Equal(got, []string{"/dev/sdb1=/mnt/usb"}) {
		t.Fatalf("mounted = %v", got)
	}
}

func TestParseLinuxUSBWholeDiskMount(t *testing.T) {
	// A hybrid ISO can be automounted as iso9660 on the whole disk.
	report := `{"blockdevices": [
		{"path": "/dev/sdc", "pkname": null, "type": "disk", "mountpoints": ["/run/media/user/ISO"]},
		{"path": "/dev/sdc1", "pkname": "/dev/sdc", "type": "part", "mountpoints": []}]}`
	mounted, err := parseLinuxUSB([]byte(report), "/dev/sdc", selectedIs("/dev/sdc"))
	if err != nil {
		t.Fatal(err)
	}
	if got := mountedPaths(mounted); !slices.Equal(got, []string{"/dev/sdc=/run/media/user/ISO"}) {
		t.Fatalf("mounted = %v", got)
	}
}

func TestParseLinuxUSBRejectsOtherDisk(t *testing.T) {
	_, err := parseLinuxUSB([]byte(lsblkArch), "/dev/sdc", selectedIs("/dev/sdc"))
	if err == nil {
		t.Fatal("accepted a report for a different disk")
	}
	for _, want := range []string{"/dev/sdc", "/dev/sdb (type disk, parent none", "/dev/sdb1 (type part, parent /dev/sdb, mounted at [/run/media/user/CIORBA, /mnt/second])"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not show %q", err, want)
		}
	}
}

func TestParseLinuxUSBRejectsUnexpectedShapes(t *testing.T) {
	for name, report := range map[string]string{
		"partition selected": `{"blockdevices": [{"path": "/dev/sdb1", "pkname": null, "type": "part", "mountpoints": []}]}`,
		"two disks": `{"blockdevices": [{"path": "/dev/sdb", "pkname": null, "type": "disk", "mountpoints": []},
			{"path": "/dev/sdc", "pkname": null, "type": "disk", "mountpoints": []}]}`,
		"empty": `{"blockdevices": []}`,
		"foreign partition": `{"blockdevices": [{"path": "/dev/sdb", "pkname": null, "type": "disk", "mountpoints": []},
			{"path": "/dev/sdc1", "pkname": "/dev/sdc", "type": "part", "mountpoints": ["/mnt"]}]}`,
		"crypt holder": `{"blockdevices": [{"path": "/dev/sdb", "pkname": null, "type": "disk", "mountpoints": []},
			{"path": "/dev/sdb1", "pkname": "/dev/sdb", "type": "part", "mountpoints": []},
			{"path": "/dev/mapper/usb", "pkname": "/dev/sdb1", "type": "crypt", "mountpoints": ["/mnt/secret"]}]}`,
		"swap": `{"blockdevices": [{"path": "/dev/sdb", "pkname": null, "type": "disk", "mountpoints": []},
			{"path": "/dev/sdb1", "pkname": "/dev/sdb", "type": "part", "mountpoints": ["[SWAP]"]}]}`,
		"not json": `lsblk: /dev/sdb: not a block device`,
	} {
		if _, err := parseLinuxUSB([]byte(report), "/dev/sdb", selectedIs("/dev/sdb")); err == nil {
			t.Errorf("%s: accepted %s", name, report)
		}
	}
}
