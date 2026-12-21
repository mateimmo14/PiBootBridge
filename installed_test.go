package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/disk"
	"github.com/diskfs/go-diskfs/filesystem"
	"github.com/diskfs/go-diskfs/partition/gpt"
)

func TestLinuxDrivesHideSystemDisks(t *testing.T) {
	// A Pi booted from the PiBootBridge live USB with a fresh SD card, and a
	// PC whose root sits on LUKS inside an NVMe partition.
	tree := `{"blockdevices": [
		{"path": "/dev/sda", "pkname": null, "type": "disk", "mountpoints": [null]},
		{"path": "/dev/sda1", "pkname": "/dev/sda", "type": "part", "mountpoints": []},
		{"path": "/dev/sda2", "pkname": "/dev/sda", "type": "part", "mountpoints": ["/cdrom"]},
		{"path": "/dev/mmcblk0", "pkname": null, "type": "disk", "mountpoints": []},
		{"path": "/dev/mmcblk0p1", "pkname": "/dev/mmcblk0", "type": "part", "mountpoints": ["/media/ubuntu/ESP"]},
		{"path": "/dev/nvme0n1", "pkname": null, "type": "disk", "mountpoints": []},
		{"path": "/dev/nvme0n1p2", "pkname": "/dev/nvme0n1", "type": "part", "mountpoints": []},
		{"path": "/dev/mapper/root", "pkname": "/dev/nvme0n1p2", "type": "crypt", "mountpoints": ["/"]},
		{"path": "/dev/zram0", "pkname": null, "type": "disk", "mountpoints": ["[SWAP]"]}]}`
	system, err := linuxSystemDisks([]byte(tree))
	if err != nil {
		t.Fatal(err)
	}
	disks := `{"blockdevices": [
		{"path": "/dev/sda", "type": "disk", "tran": "usb", "model": "Flash Drive ", "size": 123983626752, "log-sec": 512},
		{"path": "/dev/mmcblk0", "type": "disk", "tran": null, "model": null, "size": 127865454592, "log-sec": 512},
		{"path": "/dev/mmcblk0boot0", "type": "disk", "tran": null, "model": null, "size": 4194304, "log-sec": 512},
		{"path": "/dev/nvme0n1", "type": "disk", "tran": "nvme", "model": "SSD", "size": 512110190592, "log-sec": 512},
		{"path": "/dev/zram0", "type": "disk", "tran": null, "model": null, "size": 4294967296, "log-sec": 4096},
		{"path": "/dev/sdb", "type": "disk", "tran": "usb", "model": "Reader", "size": 0, "log-sec": 512}]}`
	found, err := parseLinuxDrives([]byte(disks), system)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Path != "/dev/mmcblk0" || found[0].Name != "SD card" {
		t.Fatalf("want only the SD card, got %+v", found)
	}
}

// espDisk writes a GPT disk with an installed system's EFI partition at the
// given entry and returns its path and the partition's GUID.
func espDisk(t *testing.T, entry int, files map[string][]byte) (string, string) {
	t.Helper()
	name := filepath.Join(t.TempDir(), "installed")
	const size = 160 << 20
	d, err := diskfs.Create(name, size, diskfs.SectorSize512)
	if err != nil {
		t.Fatal(err)
	}
	var parts []*gpt.Partition
	start := uint64(2048)
	for i := 0; i < entry; i++ {
		parts = append(parts, &gpt.Partition{Index: i + 1, Start: start, End: start + 2047, Type: gpt.LinuxFilesystem, Name: "other"})
		start += 2048
	}
	parts = append(parts, &gpt.Partition{Index: entry + 1, Start: start, End: start + (80<<20)/512 - 1, Type: gpt.EFISystemPartition, Name: "EFI"})
	if err := d.Partition(&gpt.Table{ProtectiveMBR: true, LogicalSectorSize: 512, PhysicalSectorSize: 512, Partitions: parts}); err != nil {
		t.Fatal(err)
	}
	fs, err := d.CreateFilesystem(disk.FilesystemSpec{Partition: entry + 1, FSType: filesystem.TypeFat32, VolumeLabel: "ESP"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range slices.Sorted(mapKeysBytes(files)) {
		if err := writeFile(fs, path, bytes.NewReader(files[path])); err != nil {
			t.Fatal(err)
		}
	}
	guid := d.Table.GetPartitions()[entry].UUID()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	return name, guid
}

func mapKeysBytes(m map[string][]byte) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func TestFindInstalledESPAndPlanFiles(t *testing.T) {
	name, guid := espDisk(t, 1, map[string][]byte{
		"EFI/BOOT/BOOTAA64.EFI": bootMenu,
		"config.txt":            []byte("someone else's config"),
		"RPI_EFI.fd":            []byte("firmware"),
	})
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	esp, err := findInstalledESP(f, 160<<20, 512)
	if err != nil {
		t.Fatal(err)
	}
	if esp.index != 1 || !esp.fat32 || !strings.EqualFold(gptGUID(esp.guid), guid) {
		t.Fatalf("unexpected ESP %+v (GUID %s, want %s)", esp, gptGUID(esp.guid), guid)
	}
	files := []firmwareFile{{"RPI_EFI.fd", []byte("firmware")}, {"overlays/x.dtbo", []byte("overlay")}}
	add, err := planFirmwareFiles(f, &esp, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(add) != 1 || add[0].name != "overlays/x.dtbo" || !slices.Equal(esp.existing, []string{"RPI_EFI.fd"}) {
		t.Fatalf("identical files must be skipped: add %v existing %v", add, esp.existing)
	}
	if _, err := planFirmwareFiles(f, &esp, []firmwareFile{{"config.txt", []byte("ours")}}); err == nil || !strings.Contains(err.Error(), "config.txt") {
		t.Fatalf("a different config.txt must be refused, got %v", err)
	}
	if err := verifyFirmwareFiles(f, esp, files[:1]); err != nil {
		t.Fatal(err)
	}
	if verifyFirmwareFiles(f, esp, files) == nil {
		t.Fatal("verification accepted a missing file")
	}
}

func TestFindInstalledESPRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		entry int
		files map[string][]byte
	}{
		"no fallback loader":  {0, map[string][]byte{"EFI/ubuntu/grubaa64.efi": bootMenu}},
		"x86 loader only":     {0, map[string][]byte{"EFI/BOOT/BOOTX64.EFI": []byte("MZ")}},
		"beyond the Pi walk":  {8, map[string][]byte{"EFI/BOOT/BOOTAA64.EFI": bootMenu}},
		"PiBootBridge volume": {0, map[string][]byte{"EFI/BOOT/BOOTAA64.EFI": bootMenu, "PIBRIDGE.DAT": {1}}},
	} {
		path, _ := espDisk(t, tc.entry, tc.files)
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := findInstalledESP(f, 160<<20, 512); err == nil {
			t.Errorf("%s: accepted", name)
		}
		f.Close()
	}
}

func TestFindInstalledESPRefusesISOGPT(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "iso"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	writeISOStyleGPT(t, f, 8192)
	if _, err := findInstalledESP(f, 8192*512, 512); err == nil || !strings.Contains(err.Error(), "248") {
		t.Fatalf("a 248-entry GPT must be refused, got %v", err)
	}
}

func TestFilesFromVolumeChecksManifest(t *testing.T) {
	archive := map[string][]byte{"config.txt": []byte("armstub=RPI_EFI.fd\n"), "RPI_EFI.fd": []byte("uefi"), "overlays/d0.dtbo": []byte("dtbo")}
	manifest := map[string]string{}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(mapKeysBytes(archive)) {
		manifest[name] = fmt.Sprintf("%x", sha256.Sum256(archive[name]))
		e, _ := w.Create(name)
		e.Write(archive[name])
	}
	w.Close()
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "pibridge.img")
	if err := writeCompanion(name, *pi5D0, media{loaderSize: 1, crc: 2}, zr.File); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	v := openFAT(f, extent{bootPartitionOffset, imageSize - bootPartitionOffset})
	files, ok := filesFromVolume(v, manifest)
	if !ok || len(files) != 3 {
		t.Fatalf("verified files not accepted: %v", files)
	}
	manifest["RPI_EFI.fd"] = strings.Repeat("0", 64)
	if _, ok := filesFromVolume(v, manifest); ok {
		t.Fatal("accepted a file that does not match the manifest")
	}
}

func TestCopyFirmwareIntoNeverReplaces(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "config.txt"), []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	err := copyFirmwareInto(root, []firmwareFile{{"overlays/a.dtbo", []byte("a")}, {"config.txt", []byte("replace")}})
	if err == nil {
		t.Fatal("replaced an existing file")
	}
	if data, _ := os.ReadFile(filepath.Join(root, "config.txt")); string(data) != "keep" {
		t.Fatal("existing file changed")
	}
	if _, err := os.Stat(filepath.Join(root, "overlays")); !os.IsNotExist(err) {
		t.Fatal("files created before the failure must be removed")
	}
	if err := copyFirmwareInto(root, []firmwareFile{{"overlays/a.dtbo", []byte("a")}, {"RPI_EFI.fd", []byte("b")}}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "overlays", "a.dtbo")); string(data) != "a" {
		t.Fatal("new file not written")
	}
}

func TestFirmwareManifestsCoverEveryProfile(t *testing.T) {
	for _, m := range models {
		if m.firmware != nil && len(firmwareManifests[m.firmware]) == 0 {
			t.Errorf("%s has no firmware manifest", m.id)
		}
	}
}
