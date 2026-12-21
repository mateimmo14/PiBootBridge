package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Firmware-only mode adds a model's Pi firmware files to the EFI system
// partition of an installed ARM64 system, such as an SD card or SSD that an
// installer has just written. The Pi bootloader then loads the UEFI firmware
// from that partition, and UEFI starts the system's own EFI/BOOT/BOOTAA64.EFI.
// No partition is added or moved, and existing files are never overwritten.

type firmwareFile struct {
	name string
	data []byte
}

// filesFromArchive extracts the regular files of a verified firmware archive.
func filesFromArchive(files []*zip.File) ([]firmwareFile, error) {
	var out []firmwareFile
	for _, entry := range files {
		name := path.Clean(entry.Name)
		if name == "." || !filepath.IsLocal(name) || strings.Contains(name, "\\") {
			return nil, fmt.Errorf("invalid firmware archive path %q", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > 16<<20 {
			return nil, fmt.Errorf("invalid firmware archive entry %s", entry.Name)
		}
		r, err := entry.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(r, 16<<20))
		r.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, firmwareFile{name, data})
	}
	return out, nil
}

// filesFromVolume reads a model's firmware from a PiBootBridge volume and
// accepts it only if every file matches the pinned archive's manifest.
func filesFromVolume(v *fatVolume, manifest map[string]string) ([]firmwareFile, bool) {
	if _, ours := v.file("PIBRIDGE.DAT"); !ours || len(manifest) == 0 {
		return nil, false
	}
	var out []firmwareFile
	for _, name := range slices.Sorted(mapKeys(manifest)) {
		entry, ok := v.file(strings.Split(name, "/")...)
		if !ok {
			return nil, false
		}
		data := v.contents(entry)
		if data == nil && entry.size != 0 {
			return nil, false
		}
		// A prepared config.txt may end with PiBootBridge's own fan
		// settings. Only the upstream part has to match the manifest.
		candidates := [][]byte{data}
		if name == "config.txt" {
			candidates = configCandidates(data)
		}
		var verified []byte
		found := false
		for _, c := range candidates {
			if fmt.Sprintf("%x", sha256.Sum256(c)) == manifest[name] {
				verified, found = c, true
				break
			}
		}
		if !found {
			return nil, false
		}
		out = append(out, firmwareFile{name, verified})
	}
	return out, true
}

func mapKeys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// loadFirmwareFiles downloads the pinned archive. Without a network, it falls
// back to the same files on a connected PiBootBridge volume, for example the
// installer USB that booted the Pi.
func loadFirmwareFiles(fw *firmware, disks []string) ([]firmwareFile, error) {
	archive, downloadErr := fetchFirmware(*fw)
	if downloadErr == nil {
		return filesFromArchive(archive.File)
	}
	manifest := firmwareManifests[fw]
	for _, disk := range disks {
		f, err := os.Open(disk)
		if err != nil {
			continue
		}
		size, err := f.Seek(0, io.SeekEnd)
		if err == nil && size > 0 {
			for _, p := range partitions(sectorReader{f, 512}, size, 512) {
				if v := openFAT(sectorReader{f, 512}, p); v != nil {
					if files, ok := filesFromVolume(v, manifest); ok {
						f.Close()
						return files, nil
					}
				}
			}
		}
		f.Close()
	}
	return nil, fmt.Errorf("could not download the firmware (%v) and no connected PiBootBridge volume has this model's verified firmware", downloadErr)
}

type installedESP struct {
	index          int
	start, sectors uint64
	guid           [16]byte
	clusters       uint32
	fat32          bool
	existing       []string // firmware files already present with the same content
}

// maxPiWalkPartitions is how many partitions the Pi bootloader's partition
// walk checks for config.txt and a device tree.
const maxPiWalkPartitions = 8

// findInstalledESP finds the one EFI system partition of an installed ARM64
// system and checks that the Pi bootloader can reach it.
func findInstalledESP(r io.ReaderAt, size, sector int64) (installedESP, error) {
	if sector != usbSector {
		return installedESP{}, fmt.Errorf("the Pi bootloader needs a disk with 512-byte logical sectors")
	}
	r = sectorReader{r, sector}
	// The Pi bootloader only looks for a GPT behind a protective MBR entry.
	mbr := read(r, 0, usbSector)
	protective := false
	for off := 446; mbr != nil && off < 510; off += 16 {
		protective = protective || mbr[off+4] == 0xee
	}
	if mbr == nil || le.Uint16(mbr[510:]) != 0xaa55 || !protective {
		return installedESP{}, fmt.Errorf("adding Pi firmware to an installed system needs a GPT disk with a protective MBR")
	}
	header := read(r, usbSector, usbSector)
	if !validGPTHeader(header) {
		return installedESP{}, fmt.Errorf("adding Pi firmware to an installed system needs a GPT disk")
	}
	table, count := le.Uint64(header[72:]), le.Uint32(header[80:])
	if le.Uint32(header[84:]) != gptEntrySize || count == 0 || count > 4096 {
		return installedESP{}, fmt.Errorf("unsupported GPT entry array")
	}
	entries := read(r, int64(table)*usbSector, int(count)*gptEntrySize)
	if entries == nil || crc32.ChecksumIEEE(entries) != le.Uint32(header[88:]) {
		return installedESP{}, fmt.Errorf("invalid primary GPT entry checksum")
	}
	if count > piGPTEntries {
		return installedESP{}, fmt.Errorf("this disk's GPT has %d entries; the Raspberry Pi bootloader only reads GPTs with %d", count, piGPTEntries)
	}
	var found []installedESP
	for i := 0; i < int(count); i++ {
		e := entries[i*gptEntrySize : (i+1)*gptEntrySize]
		if !bytes.Equal(e[:16], efiPartitionType[:]) {
			continue
		}
		start, end := le.Uint64(e[32:]), le.Uint64(e[40:])
		if end < start || end >= uint64(size/usbSector) {
			continue
		}
		v := openFAT(r, extent{int64(start) * usbSector, int64(end-start+1) * usbSector})
		if v == nil {
			continue
		}
		if _, ours := v.file("PIBRIDGE.DAT"); ours {
			continue
		}
		loader, ok := v.file("EFI", "BOOT", "BOOTAA64.EFI")
		if !ok || !armEFI(v.contents(loader)) {
			continue
		}
		esp := installedESP{index: i, start: start, sectors: end - start + 1, clusters: v.clusters, fat32: v.bits == 32}
		copy(esp.guid[:], e[16:32])
		found = append(found, esp)
	}
	switch {
	case len(found) == 0:
		return installedESP{}, fmt.Errorf("no EFI system partition with an ARM64 EFI/BOOT/BOOTAA64.EFI was found. Install the system first; UEFI on the Pi needs that fallback loader")
	case len(found) > 1:
		return installedESP{}, fmt.Errorf("this disk has %d EFI system partitions with ARM64 loaders; PiBootBridge cannot tell which one to use", len(found))
	}
	if found[0].index >= maxPiWalkPartitions {
		return installedESP{}, fmt.Errorf("the EFI system partition is GPT entry %d; the Pi bootloader only checks the first %d", found[0].index+1, maxPiWalkPartitions)
	}
	return found[0], nil
}

// planFirmwareFiles returns the files to add and refuses to replace any file
// that already exists with different content.
func planFirmwareFiles(r io.ReaderAt, esp *installedESP, files []firmwareFile) ([]firmwareFile, error) {
	v := openFAT(sectorReader{r, usbSector}, extent{int64(esp.start) * usbSector, int64(esp.sectors) * usbSector})
	if v == nil {
		return nil, fmt.Errorf("the EFI system partition could not be read as FAT")
	}
	var add []firmwareFile
	var conflicts []string
	esp.existing = nil
	for _, file := range files {
		entry, ok := v.file(strings.Split(file.name, "/")...)
		switch {
		case !ok:
			add = append(add, file)
		case bytes.Equal(v.contents(entry), file.data) || (entry.size == 0 && len(file.data) == 0):
			esp.existing = append(esp.existing, file.name)
		default:
			conflicts = append(conflicts, file.name)
		}
	}
	if len(conflicts) != 0 {
		return nil, fmt.Errorf("the EFI system partition already has different versions of %s; PiBootBridge will not replace them", strings.Join(conflicts, ", "))
	}
	return add, nil
}

// verifyFirmwareFiles reads every firmware file back from the raw disk.
func verifyFirmwareFiles(r io.ReaderAt, esp installedESP, files []firmwareFile) error {
	v := openFAT(sectorReader{r, usbSector}, extent{int64(esp.start) * usbSector, int64(esp.sectors) * usbSector})
	if v == nil {
		return fmt.Errorf("the EFI system partition could not be read back as FAT")
	}
	for _, file := range files {
		entry, ok := v.file(strings.Split(file.name, "/")...)
		if !ok || (!bytes.Equal(v.contents(entry), file.data) && !(entry.size == 0 && len(file.data) == 0)) {
			return fmt.Errorf("%s did not read back correctly from the EFI system partition", file.name)
		}
	}
	return nil
}

// gptGUID formats a GPT unique partition GUID the way lsblk prints PARTUUID.
func gptGUID(b [16]byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", le.Uint32(b[0:]), le.Uint16(b[4:]), le.Uint16(b[6:]), b[8:10], b[10:16])
}

// copyFirmwareInto writes new files under a mounted EFI system partition. It
// never replaces a file, and removes what it created if any write fails.
func copyFirmwareInto(root string, files []firmwareFile) error {
	var created []string
	fail := func(err error) error {
		for i := len(created) - 1; i >= 0; i-- {
			os.Remove(created[i])
		}
		return err
	}
	for _, file := range files {
		name := filepath.Join(root, filepath.FromSlash(file.name))
		if dir := filepath.Dir(name); dir != root {
			if _, err := os.Stat(dir); os.IsNotExist(err) {
				if err := os.MkdirAll(dir, 0755); err != nil {
					return fail(err)
				}
				created = append(created, dir)
			}
		}
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return fail(fmt.Errorf("could not create %s on the EFI system partition: %w", file.name, err))
		}
		created = append(created, name)
		_, err = f.Write(file.data)
		if err == nil {
			err = f.Sync()
		}
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return fail(fmt.Errorf("could not write %s to the EFI system partition: %w", file.name, err))
		}
	}
	return nil
}
