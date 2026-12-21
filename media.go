package main

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"unicode/utf16"
)

var le = binary.LittleEndian

// Raw disks may require reads aligned to their logical sectors.
type sectorReader struct {
	io.ReaderAt
	sector int64
}

func (r sectorReader) ReadAt(buf []byte, off int64) (int, error) {
	start := off / r.sector * r.sector
	end := (off + int64(len(buf)) + r.sector - 1) / r.sector * r.sector
	if off == start && int64(len(buf)) == end-start {
		return r.ReaderAt.ReadAt(buf, off)
	}
	aligned := make([]byte, end-start)
	n, err := r.ReaderAt.ReadAt(aligned, start)
	if n < int(off-start)+len(buf) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return 0, err
	}
	return copy(buf, aligned[off-start:]), nil
}

type extent struct{ off, size int64 }

func read(r io.ReaderAt, off int64, size int) []byte {
	buf := make([]byte, size)
	n, _ := r.ReadAt(buf, off)
	if n != size {
		return nil
	}
	return buf
}

func partitions(r io.ReaderAt, total, sector int64) []extent {
	result := []extent{{0, total}}
	add := func(first, count uint64) {
		sectors := uint64(total / sector)
		if first > 0 && first < sectors && count > 0 && count <= sectors-first {
			p := extent{int64(first) * sector, int64(count) * sector}
			for _, existing := range result {
				if existing == p {
					return
				}
			}
			result = append(result, p)
		}
	}
	mbr := read(r, 0, 512)
	if len(mbr) > 0 && le.Uint16(mbr[510:]) == 0xaa55 {
		for offset := 446; offset < 510; offset += 16 {
			e := mbr[offset:]
			if e[4] != 0 && e[4] != 0xee {
				add(uint64(le.Uint32(e[8:])), uint64(le.Uint32(e[12:])))
			}
		}
	}
	gpt := read(r, sector, 92)
	if len(gpt) == 0 || string(gpt[:8]) != "EFI PART" {
		return result
	}
	base, count, entry := le.Uint64(gpt[72:]), le.Uint32(gpt[80:]), le.Uint32(gpt[84:])
	if count > 4096 || entry < 128 || entry > 4096 || base >= uint64(total/sector) {
		return result
	}
	for i := uint32(0); i < count; i++ {
		off := int64(base)*sector + int64(i)*int64(entry)
		if off > total-48 {
			break
		}
		e := read(r, off, 48)
		if len(e) == 0 || string(e[:16]) == strings.Repeat("\x00", 16) {
			continue
		}
		first, last := le.Uint64(e[32:]), le.Uint64(e[40:])
		if last >= first && last < uint64(total/sector) {
			add(first, last-first+1)
		}
	}
	return result
}

type fatVolume struct {
	r                         *io.SectionReader
	bps, cluster, table, data int64
	rootOffset, rootLength    int64
	root, clusters            uint32
	bits                      int
}

func openFAT(r io.ReaderAt, p extent) *fatVolume {
	s := io.NewSectionReader(r, p.off, p.size)
	b := read(s, 0, 512)
	if len(b) == 0 || le.Uint16(b[510:]) != 0xaa55 || (b[0] != 0xeb && b[0] != 0xe9) {
		return nil
	}
	bps, spc := int64(le.Uint16(b[11:])), int64(b[13])
	if bps < 512 || bps > 4096 || bps&(bps-1) != 0 || spc == 0 || spc > 128 || spc&(spc-1) != 0 {
		return nil
	}
	reserved, tables := int64(le.Uint16(b[14:])), int64(b[16])
	rootLength := int64(le.Uint16(b[17:])) * 32
	length, fat := int64(le.Uint16(b[19:])), int64(le.Uint16(b[22:]))
	if length == 0 {
		length = int64(le.Uint32(b[32:]))
	}
	if fat == 0 {
		fat = int64(le.Uint32(b[36:]))
	}
	rootOffset := reserved + tables*fat
	data := rootOffset + (rootLength+bps-1)/bps
	if reserved == 0 || tables == 0 || fat == 0 || length*bps > p.size || length <= data {
		return nil
	}
	count := uint32((length - data) / spc)
	v := &fatVolume{s, bps, spc * bps, reserved * bps, data * bps, rootOffset * bps, rootLength, 0, count, 12}
	if rootLength == 0 {
		v.root, v.bits = le.Uint32(b[44:]), 32
	} else if count >= 4085 {
		v.bits = 16
	}
	fatBytes := (int64(count+2)*int64(v.bits) + 7) / 8
	if fatBytes > fat*bps {
		return nil
	}
	return v
}

type fatEntry struct {
	cluster uint32
	size    int
	dir     bool
}

func (v *fatVolume) next(n uint32) uint32 {
	offset, size := int64(n)*int64(v.bits)/8, 2
	if v.bits == 32 {
		size = 4
	}
	b := read(v.r, v.table+offset, size)
	if len(b) == 0 {
		return 0
	}
	if v.bits == 32 {
		return le.Uint32(b) & 0x0fffffff
	}
	value := uint32(le.Uint16(b))
	if v.bits == 12 {
		if n%2 == 1 {
			return value >> 4
		}
		return value & 0xfff
	}
	return value
}

func (v *fatVolume) chain(n uint32, visit func([]byte) bool) {
	seen := make(map[uint32]bool)
	for n >= 2 && n-2 < v.clusters && len(seen) < 32768 && !seen[n] {
		seen[n] = true
		block := read(v.r, v.data+int64(n-2)*v.cluster, int(v.cluster))
		if len(block) == 0 || visit(block) {
			return
		}
		n = v.next(n)
	}
}

func (v *fatVolume) find(parent uint32, name string) (fatEntry, bool) {
	var entry fatEntry
	found := false
	var longName [260]uint16
	var longCount, longNext int
	var checksum byte
	scan := func(block []byte) bool {
		for i := 0; i+32 <= len(block); i += 32 {
			e := block[i : i+32]
			if e[0] == 0 {
				return true
			}
			if e[0] == 0xe5 {
				longCount = 0
				continue
			}
			if e[11] == 0x0f {
				order := int(e[0] & 0x1f)
				if e[0]&0x40 != 0 {
					longCount, longNext, checksum = order, order, e[13]
				}
				if order == 0 || order > 20 || order != longNext || e[13] != checksum {
					longCount = 0
					continue
				}
				target := longName[(order-1)*13 : order*13]
				for i, offset := range [...]int{1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30} {
					target[i] = le.Uint16(e[offset:])
				}
				longNext--
				continue
			}
			if e[11]&8 != 0 {
				longCount = 0
				continue
			}
			file := strings.TrimRight(string(e[:8]), " ")
			if ext := strings.TrimRight(string(e[8:11]), " "); ext != "" {
				file += "." + ext
			}
			longMatch := false
			if longCount > 0 && longCount <= 20 && longNext == 0 && shortNameChecksum(e[:11]) == checksum {
				units := longName[:longCount*13]
				for i, unit := range units {
					if unit == 0 || unit == 0xffff {
						units = units[:i]
						break
					}
				}
				longMatch = strings.EqualFold(string(utf16.Decode(units)), name)
			}
			longCount = 0
			if file == name || longMatch {
				entry = fatEntry{uint32(le.Uint16(e[26:])), int(le.Uint32(e[28:])), e[11]&16 != 0}
				if v.bits == 32 {
					entry.cluster |= uint32(le.Uint16(e[20:])) << 16
				}
				found = true
				return true
			}
		}
		return false
	}
	if parent == 0 && v.rootLength > 0 {
		scan(read(v.r, v.rootOffset, int(v.rootLength)))
	} else {
		if parent == 0 {
			parent = v.root
		}
		v.chain(parent, scan)
	}
	return entry, found
}

func shortNameChecksum(name []byte) byte {
	var sum byte
	for _, ch := range name {
		sum = (sum>>1 | sum<<7) + ch
	}
	return sum
}

func (v *fatVolume) file(path ...string) (fatEntry, bool) {
	var parent uint32
	for i, name := range path {
		entry, ok := v.find(parent, name)
		if !ok {
			return fatEntry{}, false
		}
		if i == len(path)-1 {
			return entry, !entry.dir
		}
		if !entry.dir || entry.cluster < 2 {
			break
		}
		parent = entry.cluster
	}
	return fatEntry{}, false
}

func (v *fatVolume) contents(e fatEntry) []byte {
	if e.size <= 0 || e.size > 32<<20 {
		return nil
	}
	out := make([]byte, 0, e.size)
	v.chain(e.cluster, func(block []byte) bool {
		out = append(out, block[:min(len(block), e.size-len(out))]...)
		return len(out) == e.size
	})
	if len(out) != e.size {
		return nil
	}
	return out
}

type media struct {
	native, pc, iso bool
	loader          string
	crc             uint32
	loaderSize      int
}

func inspect(r io.ReaderAt, size, sector int64, m model) (media, error) {
	if sector < 512 || sector > 4096 || sector&(sector-1) != 0 || size < sector {
		return media{}, fmt.Errorf("unsupported disk geometry")
	}
	r = sectorReader{r, sector}
	if read(r, 0, 512) == nil {
		return media{}, fmt.Errorf("cannot read the disk; reopen PiBootBridge with administrator privileges")
	}
	result := media{}
	iso := read(r, 16*2048, 7)
	result.iso = len(iso) != 0 && string(iso[1:6]) == "CD001"
	for _, p := range partitions(r, size, sector) {
		v := openFAT(r, p)
		if v == nil {
			continue
		}
		if _, ours := v.file("PIBRIDGE.DAT"); ours {
			// An earlier PiBootBridge run's boot volume holds Pi firmware and
			// the menu's own BOOTAA64.EFI. Only the installer counts here.
			continue
		}
		_, config := v.file("CONFIG.TXT")
		_, firmware := v.file(m.nativeFile)
		result.native = result.native || (config && firmware)
		_, x64 := v.file("EFI", "BOOT", "BOOTX64.EFI")
		_, ia32 := v.file("EFI", "BOOT", "BOOTIA32.EFI")
		result.pc = result.pc || x64 || ia32
		if result.loader == "" {
			if file, ok := v.file("EFI", "BOOT", "BOOTAA64.EFI"); ok {
				b := v.contents(file)
				if armEFI(b) {
					result.loader, result.loaderSize, result.crc = "BOOTAA64.EFI", len(b), crc32.ChecksumIEEE(b)
				}
			}
		}
	}
	return result, nil
}

func armEFI(b []byte) bool {
	if len(b) < 64 || string(b[:2]) != "MZ" {
		return false
	}
	header := int64(le.Uint32(b[60:]))
	return header <= int64(len(b))-94 &&
		string(b[header:header+4]) == "PE\x00\x00" &&
		le.Uint16(b[header+4:]) == 0xaa64 &&
		le.Uint16(b[header+24:]) == 0x20b &&
		le.Uint16(b[header+92:]) == 10
}
