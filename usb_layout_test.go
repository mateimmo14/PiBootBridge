package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/partition/gpt"
)

func TestApplyUSBLayout(t *testing.T) {
	dir := t.TempDir()
	diskPath := filepath.Join(dir, "flashed-usb")
	const isoSize = 32 << 20
	disk, err := diskfs.Create(diskPath, isoSize, diskfs.SectorSize512)
	if err != nil {
		t.Fatal(err)
	}
	table := &gpt.Table{
		ProtectiveMBR: true, LogicalSectorSize: usbSector, PhysicalSectorSize: usbSector,
		Partitions: []*gpt.Partition{
			{Index: 1, Start: 2048, End: 4095, Type: gpt.EFISystemPartition, Name: "Installer"},
		},
	}
	if err := disk.Partition(table); err != nil {
		t.Fatal(err)
	}
	if err := disk.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(diskPath, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteAt([]byte("original installer bytes"), 2048*usbSector); err != nil {
		t.Fatal(err)
	}
	before := read(f, 34*usbSector, isoSize-34*usbSector)

	const deviceSize = 256 << 20
	if err := f.Truncate(deviceSize); err != nil {
		t.Fatal(err)
	}
	layout, err := readUSBLayout(f, deviceSize, usbSector)
	if err != nil {
		t.Fatal(err)
	}
	bootPath := filepath.Join(dir, "staged-boot")
	stage, err := diskfs.Create(bootPath, imageSize, diskfs.SectorSize512)
	if err != nil {
		t.Fatal(err)
	}
	if err := populate(stage, *pi5D0, media{loaderSize: 1}, nil, true); err != nil {
		stage.Close()
		t.Fatal(err)
	}
	if err := stage.Close(); err != nil {
		t.Fatal(err)
	}
	boot, err := os.Open(bootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer boot.Close()
	if err := applyUSBLayout(f, layout, boot); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, read(f, 34*usbSector, len(before))) {
		t.Fatal("data within original installer footprint changed")
	}
	primary := read(f, usbSector, usbSector)
	backup := read(f, deviceSize-usbSector, usbSector)
	if !validGPTHeader(primary) || !validGPTHeader(backup) {
		t.Fatal("both relocated GPT headers must be valid")
	}
	entries := read(f, int64(layout.table)*usbSector, len(layout.entries))
	if !bytes.Equal(entries[:16], efiPartitionType[:]) ||
		!bytes.Equal(entries[gptEntrySize:2*gptEntrySize], layout.entries[:gptEntrySize]) {
		t.Fatal("the boot volume must be first and the installer entry must survive unchanged")
	}
	bootVolume := openFAT(f, extent{int64(layout.bootStart) * usbSector, int64(layout.bootSectors) * usbSector})
	if bootVolume == nil {
		t.Fatal("the added partition must contain FAT")
	}
	entry, ok := bootVolume.file("EFI", "BOOT", "BOOTAA64.EFI")
	if !ok || !bytes.Equal(bootVolume.contents(entry), bootMenu) {
		t.Fatal("the added volume must contain the boot menu")
	}
	entry, ok = bootVolume.file("PIBRIDGE.DAT")
	if !ok || !bytes.Equal(bootVolume.contents(entry), []byte{1, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0}) {
		t.Fatal("the boot menu must be configured to look for the installer on the same USB")
	}
	if _, err := readUSBLayout(f, deviceSize, usbSector); err == nil {
		t.Fatal("a prepared USB must refuse a second partition")
	}
}
