package main

import (
	"bytes"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func TestCompanionFATAndLoader(t *testing.T) {
	name := filepath.Join(t.TempDir(), "boot.img")
	want := media{loaderSize: 123456, crc: 0xdecafbad}
	if err := writeCompanion(name, *pi4, want, nil); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	result, err := inspect(f, imageSize, 512, models[1])
	if err != nil {
		t.Fatal(err)
	}
	if result.loader != "" || result.native {
		t.Fatalf("PiBootBridge's own volume must not be detected as an installer: %+v", result)
	}

	parts := partitions(f, imageSize, 512)
	if len(parts) != 2 {
		t.Fatalf("unexpected partitions: %v", parts)
	}
	volume := openFAT(f, parts[1])
	entry, ok := volume.file("PIBRIDGE.DAT")
	if !ok {
		t.Fatal("UEFI configuration file missing")
	}
	if menu, ok := volume.file("EFI", "BOOT", "BOOTAA64.EFI"); !ok || crc32.ChecksumIEEE(volume.contents(menu)) != crc32.ChecksumIEEE(bootMenu) {
		t.Fatal("the companion must contain the boot menu")
	}
	config := volume.contents(entry)
	if !bytes.Equal(config, []byte{0x40, 0xe2, 0x01, 0, 0xad, 0xfb, 0xca, 0xde}) {
		t.Fatalf("unexpected UEFI configuration: %x", config)
	}
	if err := writeCompanion(name, *pi4, want, nil); !os.IsExist(err) {
		t.Fatalf("expected existing output to be protected, got %v", err)
	}
}

func TestArchitectureCheck(t *testing.T) {
	if !armEFI(bootMenu) {
		t.Fatal("bundled menu is not an ARM64 EFI application")
	}
	x86 := bytes.Clone(bootMenu)
	header := le.Uint32(x86[60:])
	le.PutUint16(x86[header+4:], 0x8664)
	if armEFI(x86) {
		t.Fatal("accepted an x86 EFI application")
	}
	if armEFI(bootMenu[:64]) {
		t.Fatal("accepted a truncated PE header")
	}
}
