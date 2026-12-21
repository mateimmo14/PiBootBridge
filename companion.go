package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/disk"
	"github.com/diskfs/go-diskfs/filesystem"
	"github.com/diskfs/go-diskfs/partition/mbr"
)

//go:embed firmware/menu.efi
var bootMenu []byte

const imageSize = 96 << 20
const bootPartitionOffset = 1 << 20

func fetchFirmware(firmware firmware) (*zip.Reader, error) {
	client := http.Client{Timeout: 90 * time.Second}
	response, err := client.Get(firmware.url)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("firmware download returned %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != firmware.sha256 {
		return nil, fmt.Errorf("firmware download did not match its pinned SHA-256 digest")
	}
	return zip.NewReader(bytes.NewReader(data), int64(len(data)))
}

func createCompanion(name string, firmware firmware, media media) error {
	if _, err := os.Lstat(name); err == nil {
		return fmt.Errorf("%s already exists", name)
	} else if !os.IsNotExist(err) {
		return err
	}
	archive, err := fetchFirmware(firmware)
	if err != nil {
		return err
	}
	return writeCompanion(name, firmware, media, archive.File)
}

func writeCompanion(name string, firmware firmware, media media, files []*zip.File) error {
	stage, err := os.MkdirTemp(filepath.Dir(name), ".pibootbridge-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	d, err := diskfs.Create(filepath.Join(stage, "boot.img"), imageSize, diskfs.SectorSize512)
	if err != nil {
		return err
	}

	err = populate(d, firmware, media, files, false)
	closeErr := d.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}

	// Exclusive creation prevents a concurrent run from overwriting an image.
	src, err := os.Open(filepath.Join(stage, "boot.img"))
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, src)
	if copyErr == nil {
		copyErr = dst.Sync()
	}
	closeErr = dst.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(name)
		if copyErr != nil {
			return copyErr
		}
	}
	return closeErr
}

func populate(d *disk.Disk, firmware firmware, media media, files []*zip.File, sameDisk bool) error {
	if err := d.Partition(&mbr.Table{
		LogicalSectorSize: 512, PhysicalSectorSize: 512,
		Partitions: []*mbr.Partition{
			{Index: 1, Type: firmware.partition, Start: bootPartitionOffset / 512, Size: (imageSize - bootPartitionOffset) / 512},
		},
	}); err != nil {
		return err
	}
	fs, err := d.CreateFilesystem(disk.FilesystemSpec{Partition: 1, FSType: filesystem.TypeFat32, VolumeLabel: "PIBRIDGE"})
	if err != nil {
		return err
	}
	return populateBootFiles(fs, media, files, sameDisk, firmware.config)
}

// populateBootFiles writes the firmware archive, with extra appended to its
// config.txt, then the menu and its PIBRIDGE.DAT.
func populateBootFiles(fs filesystem.FileSystem, media media, files []*zip.File, sameDisk bool, extra string) error {
	for _, entry := range files {
		name := path.Clean(entry.Name)
		if name == "." || !filepath.IsLocal(name) || strings.Contains(name, "\\") {
			return fmt.Errorf("invalid firmware archive path %q", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := fs.Mkdir("/" + name); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > 16<<20 {
			return fmt.Errorf("invalid firmware archive entry %s", entry.Name)
		}
		f, err := entry.Open()
		if err != nil {
			return err
		}
		var source io.Reader = f
		if name == "config.txt" && extra != "" {
			data, readErr := io.ReadAll(io.LimitReader(f, 16<<20))
			if readErr != nil {
				f.Close()
				return readErr
			}
			source = bytes.NewReader(appendConfig(data, extra))
		}
		err = writeFile(fs, name, source)
		f.Close()
		if err != nil {
			return err
		}
	}
	var config [12]byte
	le.PutUint32(config[:], uint32(media.loaderSize))
	le.PutUint32(config[4:], media.crc)
	length := 8
	if sameDisk {
		le.PutUint32(config[8:], 1)
		length = len(config)
	}
	if err := writeFile(fs, "PIBRIDGE.DAT", bytes.NewReader(config[:length])); err != nil {
		return err
	}
	return writeFile(fs, "EFI/BOOT/BOOTAA64.EFI", bytes.NewReader(bootMenu))
}

func writeFile(fs filesystem.FileSystem, name string, source io.Reader) error {
	if dir := path.Dir(name); dir != "." {
		if err := fs.Mkdir("/" + dir); err != nil {
			return err
		}
	}
	f, err := fs.OpenFile("/"+name, os.O_CREATE|os.O_EXCL|os.O_RDWR)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, source)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
