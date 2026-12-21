package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"hash/crc32"
	"io"
	"slices"
)

const usbSector = 512
const gptEntrySize = 128
const bootPartitionName = "PiBootBridge"

var efiPartitionType = [16]byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0x00, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b}

type usbLayout struct {
	mbr, header, entries           []byte
	total, table, first, last      uint64
	backup, bootStart, bootSectors uint64
	// existing marks a USB that already has a PiBootBridge partition from an
	// earlier run. Its boot volume is rewritten in place and the partition
	// table is left exactly as it is.
	existing bool
}

func readUSBLayout(r io.ReaderAt, size, sector int64) (usbLayout, error) {
	const unsupported = "in-place preparation requires a valid GPT USB with 512-byte logical sectors and unallocated space"
	if sector != usbSector || size%usbSector != 0 || size < imageSize {
		return usbLayout{}, fmt.Errorf("%s", unsupported)
	}
	total := uint64(size / usbSector)
	mbr := read(r, 0, usbSector)
	if len(mbr) == 0 || le.Uint16(mbr[510:]) != 0xaa55 || mbr[450] != 0xee ||
		le.Uint32(mbr[454:]) != 1 || !allZero(mbr[462:510]) {
		return usbLayout{}, fmt.Errorf("%s", unsupported)
	}
	header := read(r, usbSector, usbSector)
	if !validGPTHeader(header) || le.Uint64(header[24:]) != 1 {
		return usbLayout{}, fmt.Errorf("%s", unsupported)
	}
	backup := le.Uint64(header[32:])
	first, last, table := le.Uint64(header[40:]), le.Uint64(header[48:]), le.Uint64(header[72:])
	count := le.Uint32(header[80:])
	if count < 2 || count > 4096 || le.Uint32(header[84:]) != gptEntrySize {
		return usbLayout{}, fmt.Errorf("unsupported GPT entry array")
	}
	entryBytes := int(count) * gptEntrySize
	tableSectors := uint64((entryBytes + usbSector - 1) / usbSector)
	if table < 2 || table >= first || tableSectors > first-table || first > last ||
		last >= backup || backup >= total || backup-last <= tableSectors {
		return usbLayout{}, fmt.Errorf("invalid GPT sector ranges")
	}
	entries := read(r, int64(table)*usbSector, int(tableSectors)*usbSector)
	if len(entries) == 0 || crc32.ChecksumIEEE(entries[:entryBytes]) != le.Uint32(header[88:]) {
		return usbLayout{}, fmt.Errorf("invalid primary GPT entry checksum")
	}

	alternate := read(r, int64(backup)*usbSector, usbSector)
	if !validGPTHeader(alternate) || le.Uint64(alternate[24:]) != backup ||
		le.Uint64(alternate[32:]) != 1 || !bytes.Equal(alternate[40:72], header[40:72]) ||
		!bytes.Equal(alternate[80:92], header[80:92]) {
		return usbLayout{}, fmt.Errorf("invalid or inconsistent backup GPT")
	}
	alternateTable := le.Uint64(alternate[72:])
	if alternateTable <= last || alternateTable >= backup || tableSectors > backup-alternateTable {
		return usbLayout{}, fmt.Errorf("invalid backup GPT entry placement")
	}
	alternateEntries := read(r, int64(alternateTable)*usbSector, len(entries))
	if len(alternateEntries) == 0 || !bytes.Equal(alternateEntries[:entryBytes], entries[:entryBytes]) {
		return usbLayout{}, fmt.Errorf("inconsistent backup GPT entries")
	}

	type bounds struct{ start, end uint64 }
	var used []bounds
	alignment := uint64(bootPartitionOffset / usbSector)
	bootSectors := uint64((imageSize - bootPartitionOffset) / usbSector)
	existing := -1
	for i := 0; i < entryBytes; i += gptEntrySize {
		e := entries[i : i+gptEntrySize]
		if allZero(e[:16]) {
			continue
		}
		start, end := le.Uint64(e[32:]), le.Uint64(e[40:])
		if start < first || end > last || start > end {
			return usbLayout{}, fmt.Errorf("invalid GPT partition sector range")
		}
		if bytes.Equal(e[56:128], bootGPTName()) {
			// Only rewrite a partition that matches what PiBootBridge creates:
			// the first entry, an EFI system partition of the boot volume's
			// size, aligned like a new one, on a GPT already moved to the end.
			if i != 0 || existing >= 0 || !bytes.Equal(e[:16], efiPartitionType[:]) ||
				end-start+1 != bootSectors || start%alignment != 0 || backup != total-1 {
				return usbLayout{}, fmt.Errorf("this USB has a PiBootBridge partition that does not match the expected layout; reflash the installer and retry")
			}
			existing = i
		}
		used = append(used, bounds{start, end})
	}
	if existing == 0 {
		if len(used) < 2 {
			return usbLayout{}, fmt.Errorf("the GPT needs an existing installer partition")
		}
		start := le.Uint64(entries[32:])
		return usbLayout{mbr, header, entries, total, table, first, last, backup, start, bootSectors, true}, nil
	}
	if len(used) == 0 || len(used) == int(count) {
		return usbLayout{}, fmt.Errorf("the GPT needs an existing installer partition and one free entry")
	}
	slices.SortFunc(used, func(a, b bounds) int {
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		return 0
	})
	for i := 1; i < len(used); i++ {
		if used[i].start <= used[i-1].end {
			return usbLayout{}, fmt.Errorf("overlapping GPT partitions")
		}
	}
	next := used[len(used)-1].end + 1
	// A flashed ISO retains its backup GPT at the end of the original file.
	// Keep that entire ISO footprint intact apart from the primary table.
	if backup < total-1 {
		next = backup + 1
	}
	bootStart := (next + alignment - 1) / alignment * alignment
	usableEnd := total - 1 - tableSectors // exclusive
	if bootStart >= usableEnd || bootSectors > usableEnd-bootStart {
		return usbLayout{}, fmt.Errorf("the USB needs at least 96 MiB of unallocated space after the installer")
	}
	return usbLayout{mbr, header, entries, total, table, first, last, backup, bootStart, bootSectors, false}, nil
}

func allZero(b []byte) bool {
	for _, value := range b {
		if value != 0 {
			return false
		}
	}
	return true
}

func validGPTHeader(b []byte) bool {
	if len(b) != usbSector || string(b[:8]) != "EFI PART" || le.Uint32(b[8:]) != 0x10000 || le.Uint32(b[12:]) != 92 {
		return false
	}
	h := bytes.Clone(b[:92])
	expected := le.Uint32(h[16:])
	clear(h[16:20])
	return crc32.ChecksumIEEE(h) == expected
}

func bootGPTName() []byte {
	var name [72]byte
	for i, c := range bootPartitionName {
		le.PutUint16(name[i*2:], uint16(c))
	}
	return name[:]
}

// piGPTEntries is the GPT entry count the Raspberry Pi bootloader accepts.
// Its logs only ever show "num-partitions 128 entry-size 128", and a hybrid
// ISO's 248-entry table is skipped without a GPT line, so the Pi then finds no
// boot partition. 128 entries is also the count most partitioning tools write.
const piGPTEntries = 128

func (l usbLayout) updated() (usbLayout, error) {
	l.mbr, l.header, l.entries = bytes.Clone(l.mbr), bytes.Clone(l.header), bytes.Clone(l.entries)
	count := int(le.Uint32(l.header[80:]))
	if !l.existing {
		free := 0
		for !allZero(l.entries[free : free+16]) {
			free += gptEntrySize
		}
		// The first GPT entry is the boot volume. Existing partitions keep
		// their extents, IDs, attributes, and relative ordering.
		copy(l.entries[gptEntrySize:free+gptEntrySize], l.entries[:free])
		boot := l.entries[:gptEntrySize]
		clear(boot)
		copy(boot, efiPartitionType[:])
		if _, err := rand.Read(boot[16:32]); err != nil {
			return usbLayout{}, err
		}
		boot[23] = (boot[23] & 15) | 64
		boot[24] = (boot[24] & 63) | 128
		le.PutUint64(boot[32:], l.bootStart)
		le.PutUint64(boot[40:], l.bootStart+l.bootSectors-1)
		copy(boot[56:], bootGPTName())
	}
	if count > piGPTEntries {
		for i := piGPTEntries * gptEntrySize; i < count*gptEntrySize; i += gptEntrySize {
			if !allZero(l.entries[i : i+16]) {
				return usbLayout{}, fmt.Errorf("the Raspberry Pi bootloader reads at most %d GPT entries, and this USB uses entry %d", piGPTEntries, i/gptEntrySize+1)
			}
		}
		// Only empty entries are dropped. The array stays at the same LBA and
		// still ends before the first usable sector.
		count = piGPTEntries
		l.entries = l.entries[:count*gptEntrySize]
		le.PutUint32(l.header[80:], uint32(count))
	}

	l.backup = l.total - 1
	l.last = l.backup - uint64(len(l.entries)/usbSector) - 1
	le.PutUint64(l.header[32:], l.backup)
	le.PutUint64(l.header[48:], l.last)
	le.PutUint32(l.header[88:], crc32.ChecksumIEEE(l.entries[:count*gptEntrySize]))
	updateHeaderChecksum(l.header)
	le.PutUint32(l.mbr[458:], uint32(min(l.backup, uint64(0xffffffff))))
	return l, nil
}

func updateHeaderChecksum(b []byte) {
	clear(b[16:20])
	le.PutUint32(b[16:], crc32.ChecksumIEEE(b[:92]))
}
