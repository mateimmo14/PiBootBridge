package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/diskfs/go-diskfs"
)

// prepareUSB builds and publishes the PiBootBridge volume. extra is appended
// to the firmware's config.txt.
func prepareUSB(target drive, selection model, original media, planned usbLayout, extra string) error {
	archive, err := fetchFirmware(*selection.firmware)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "pibootbridge-usb-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	filename := filepath.Join(stage, "boot")
	temp, err := diskfs.Create(filename, imageSize, diskfs.SectorSize512)
	if err != nil {
		return err
	}
	fw := *selection.firmware
	fw.config = extra
	buildErr := populate(temp, fw, original, archive.File, true)
	closeErr := temp.Close()
	if buildErr != nil {
		return buildErr
	}
	if closeErr != nil {
		return closeErr
	}
	boot, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer boot.Close()
	currentDrives, err := drives()
	if err != nil {
		return err
	}
	if !slices.Contains(currentDrives, target) {
		return fmt.Errorf("the selected USB changed since inspection: selected %+v, now connected %+v", target, currentDrives)
	}
	f, release, err := lockUSB(target)
	if err != nil {
		return err
	}
	defer release()
	current, err := readUSBLayout(f, target.Size, target.Sector)
	if err != nil {
		return err
	}
	var changed []string
	if !bytes.Equal(planned.mbr, current.mbr) {
		changed = append(changed, "protective MBR")
	}
	if !bytes.Equal(planned.header, current.header) {
		changed = append(changed, "primary GPT header")
	}
	if !bytes.Equal(planned.entries, current.entries) {
		changed = append(changed, "GPT partition entries")
	}
	if len(changed) != 0 {
		return fmt.Errorf("the selected USB's partition table changed since inspection (%s differ)", strings.Join(changed, ", "))
	}
	scanned, err := inspect(f, target.Size, target.Sector, selection)
	if err != nil {
		return err
	}
	if scanned != original {
		return fmt.Errorf("the selected installer changed since inspection: first saw %+v, now %+v", original, scanned)
	}
	return applyUSBLayout(f, current, boot)
}

func applyUSBLayout(f *os.File, layout usbLayout, boot io.ReaderAt) error {
	next, err := layout.updated()
	if err != nil {
		return err
	}
	length := int64(layout.bootSectors) * usbSector
	start := int64(layout.bootStart) * usbSector
	buf := make([]byte, 1<<20)
	verify := make([]byte, len(buf))
	for off := int64(0); off < length; off += int64(len(buf)) {
		chunk := buf[:min(int64(len(buf)), length-off)]
		if _, err := boot.ReadAt(chunk, bootPartitionOffset+off); err != nil {
			return err
		}
		if _, err := f.WriteAt(chunk, start+off); err != nil {
			return fmt.Errorf("write new boot partition: %w", err)
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	for off := int64(0); off < length; off += int64(len(buf)) {
		chunk := buf[:min(int64(len(buf)), length-off)]
		if _, err := boot.ReadAt(chunk, bootPartitionOffset+off); err != nil {
			return err
		}
		if _, err := f.ReadAt(verify[:len(chunk)], start+off); err != nil {
			return err
		}
		if !bytes.Equal(chunk, verify[:len(chunk)]) {
			return fmt.Errorf("new boot partition failed readback verification")
		}
	}

	if bytes.Equal(next.mbr, layout.mbr) && bytes.Equal(next.header, layout.header) &&
		bytes.Equal(next.entries, layout.entries) {
		// A rewrite of an existing volume whose table is already in the form
		// the Pi reads leaves the partition table untouched.
		return nil
	}

	backupTable := next.backup - uint64(len(next.entries)/usbSector)
	backupHeader := bytes.Clone(next.header)
	le.PutUint64(backupHeader[24:], next.backup)
	le.PutUint64(backupHeader[32:], 1)
	le.PutUint64(backupHeader[72:], backupTable)
	updateHeaderChecksum(backupHeader)

	// Make the backup valid before replacing primary metadata. The installer
	// partitions are never modified, even if a metadata write fails.
	writeTable := func(table, header uint64, data []byte) error {
		if _, err := f.WriteAt(next.entries, int64(table)*usbSector); err != nil {
			return err
		}
		if _, err := f.WriteAt(data, int64(header)*usbSector); err != nil {
			return err
		}
		return f.Sync()
	}
	if err := writeTable(backupTable, next.backup, backupHeader); err != nil {
		return fmt.Errorf("publish backup GPT: %w", err)
	}
	if err := writeTable(next.table, 1, next.header); err != nil {
		return fmt.Errorf("publish primary GPT: %w", err)
	}
	if _, err := f.WriteAt(next.mbr, 0); err != nil {
		return fmt.Errorf("update protective MBR: %w", err)
	}
	if err := f.Sync(); err != nil {
		return err
	}
	for _, block := range []struct {
		lba  uint64
		data []byte
	}{
		{0, next.mbr}, {1, next.header}, {next.table, next.entries},
		{next.backup, backupHeader}, {backupTable, next.entries},
	} {
		if !bytes.Equal(read(f, int64(block.lba)*usbSector, len(block.data)), block.data) {
			return fmt.Errorf("partition table failed readback verification at sector %d", block.lba)
		}
	}
	return nil
}
