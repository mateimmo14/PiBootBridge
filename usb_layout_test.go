package main

import (
	"bytes"
	"hash/crc32"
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
	media, err := inspect(f, deviceSize, usbSector, models[0])
	if err != nil || media.native || media.loader != "" {
		t.Fatalf("the PiBootBridge volume must not count as the installer: %+v %v", media, err)
	}

	// A second run rewrites the existing boot volume and leaves the table alone.
	metadata := read(f, 0, int(layout.table)*usbSector+len(layout.entries))
	again, err := readUSBLayout(f, deviceSize, usbSector)
	if err != nil {
		t.Fatal(err)
	}
	if !again.existing || again.bootStart != layout.bootStart {
		t.Fatalf("a prepared USB must reuse its PiBootBridge partition: %+v", again)
	}
	if _, err := f.WriteAt(make([]byte, 4096), int64(again.bootStart)*usbSector); err != nil {
		t.Fatal(err)
	}
	if err := applyUSBLayout(f, again, boot); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(metadata, read(f, 0, len(metadata))) || !bytes.Equal(backup, read(f, deviceSize-usbSector, usbSector)) {
		t.Fatal("rewriting the boot volume must leave the partition table unchanged")
	}
	if !bytes.Equal(before, read(f, 34*usbSector, len(before))) {
		t.Fatal("rewriting the boot volume changed installer data")
	}
	if openFAT(f, extent{int64(again.bootStart) * usbSector, int64(again.bootSectors) * usbSector}) == nil {
		t.Fatal("the rewritten partition must contain FAT")
	}
}

func TestReadUSBLayoutRejectsForeignPiBootBridgeEntry(t *testing.T) {
	dir := t.TempDir()
	diskPath := filepath.Join(dir, "usb")
	const size = 256 << 20
	disk, err := diskfs.Create(diskPath, size, diskfs.SectorSize512)
	if err != nil {
		t.Fatal(err)
	}
	table := &gpt.Table{
		ProtectiveMBR: true, LogicalSectorSize: usbSector, PhysicalSectorSize: usbSector,
		Partitions: []*gpt.Partition{
			{Index: 1, Start: 2048, End: 4095, Type: gpt.EFISystemPartition, Name: bootPartitionName},
			{Index: 2, Start: 4096, End: 8191, Type: gpt.EFISystemPartition, Name: "Installer"},
		},
	}
	if err := disk.Partition(table); err != nil {
		t.Fatal(err)
	}
	disk.Close()
	f, err := os.Open(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := readUSBLayout(f, size, usbSector); err == nil {
		t.Fatal("rewrote a PiBootBridge-named partition with an unexpected size")
	}
}

// writeISOStyleGPT writes a GPT like xorriso's hybrid ISOs: 248 entries at
// LBA 2, first usable LBA 64, and the backup at the end of the ISO image.
func writeISOStyleGPT(t *testing.T, f *os.File, isoSectors uint64) []byte {
	t.Helper()
	const count = 248
	mbr := make([]byte, usbSector)
	copy(mbr[446:], []byte{0, 0, 2, 0, 0xee, 0xff, 0xff, 0xff})
	le.PutUint32(mbr[454:], 1)
	le.PutUint32(mbr[458:], uint32(isoSectors-1))
	le.PutUint16(mbr[510:], 0xaa55)
	entries := make([]byte, count*gptEntrySize)
	for i, p := range []struct{ start, end uint64 }{{64, 2047}, {2048, 4095}} {
		e := entries[i*gptEntrySize:]
		copy(e, efiPartitionType[:])
		e[16], e[17] = byte(i+1), 0xaa
		le.PutUint64(e[32:], p.start)
		le.PutUint64(e[40:], p.end)
	}
	tableSectors := uint64(len(entries) / usbSector)
	header := func(self, other, table uint64) []byte {
		h := make([]byte, usbSector)
		copy(h, "EFI PART")
		le.PutUint32(h[8:], 0x10000)
		le.PutUint32(h[12:], 92)
		le.PutUint64(h[24:], self)
		le.PutUint64(h[32:], other)
		le.PutUint64(h[40:], 64)
		le.PutUint64(h[48:], isoSectors-2-tableSectors)
		h[56] = 0x42
		le.PutUint64(h[72:], table)
		le.PutUint32(h[80:], count)
		le.PutUint32(h[84:], gptEntrySize)
		le.PutUint32(h[88:], crc32.ChecksumIEEE(entries))
		updateHeaderChecksum(h)
		return h
	}
	backup := isoSectors - 1
	for _, w := range []struct {
		lba  uint64
		data []byte
	}{
		{0, mbr}, {1, header(1, backup, 2)}, {2, entries},
		{backup - tableSectors, entries}, {backup, header(backup, 1, backup-tableSectors)},
	} {
		if _, err := f.WriteAt(w.data, int64(w.lba)*usbSector); err != nil {
			t.Fatal(err)
		}
	}
	return entries
}

func TestApplyUSBLayoutShrinksISOGPTForPi(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "iso-usb"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const isoSectors, deviceSize = 8192, 256 << 20
	original := writeISOStyleGPT(t, f, isoSectors)
	if _, err := f.WriteAt([]byte("installer data"), 2048*usbSector); err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(deviceSize); err != nil {
		t.Fatal(err)
	}
	before := read(f, 64*usbSector, (isoSectors-64)*usbSector)
	layout, err := readUSBLayout(f, deviceSize, usbSector)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyUSBLayout(f, layout, zeroReader{}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, read(f, 64*usbSector, len(before))) {
		t.Fatal("installer data changed")
	}
	for _, lba := range []int64{1, deviceSize/usbSector - 1} {
		h := read(f, lba*usbSector, usbSector)
		if !validGPTHeader(h) || le.Uint32(h[80:]) != piGPTEntries {
			t.Fatalf("GPT header at LBA %d must be valid with %d entries", lba, piGPTEntries)
		}
		entries := read(f, int64(le.Uint64(h[72:]))*usbSector, piGPTEntries*gptEntrySize)
		if crc32.ChecksumIEEE(entries) != le.Uint32(h[88:]) {
			t.Fatalf("GPT entries at LBA %d fail their checksum", lba)
		}
		if !bytes.Equal(entries[gptEntrySize:3*gptEntrySize], original[:2*gptEntrySize]) {
			t.Fatal("installer entries must survive unchanged after the boot entry")
		}
	}
	// The rewritten table must also be readable by a standard GPT parser.
	d, err := diskfs.Open(f.Name(), diskfs.WithOpenMode(diskfs.ReadOnly))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	table, err := d.GetPartitionTable()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(table.GetPartitions()); n != 3 {
		t.Fatalf("standard parser found %d partitions, want 3", n)
	}

	// A rewrite of a USB prepared before the shrink also fixes its table.
	again, err := readUSBLayout(f, deviceSize, usbSector)
	if err != nil || !again.existing {
		t.Fatalf("existing layout not recognised: %v", err)
	}
	if next, err := again.updated(); err != nil || !bytes.Equal(next.header, again.header) {
		t.Fatalf("an already shrunk table must be left as it is: %v", err)
	}
}

type zeroReader struct{}

func (zeroReader) ReadAt(p []byte, _ int64) (int, error) {
	clear(p)
	return len(p), nil
}
