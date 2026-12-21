package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/diskfs/go-diskfs/partition/mbr"
)

type firmware struct {
	url, sha256 string
	partition   mbr.Type
	// config holds lines appended to the archive's config.txt, such as a
	// constant fan speed. The pinned profiles leave it empty.
	config string
}

const github = "https://github.com/"

var (
	pi3 = &firmware{github + "pftf/RPi3/releases/download/v1.53.1/RPi3_UEFI_Firmware_v1.53.1.zip",
		"1d2b94c48461216808e6b6081ea7567653e9818a659f61e97e69a9b526cc0b60", mbr.Fat32LBA, ""}
	pi4 = &firmware{github + "pftf/RPi4/releases/download/v1.53/RPi4_UEFI_Firmware_v1.53.zip",
		"ca9973e2a7a546b3df871cfb7382e656829114b6dfa424f40dc67cc90a217d88", mbr.EFISystem, ""}
	pi5C1 = &firmware{github + "worproject/rpi5-uefi/releases/download/v0.3/RPi5_UEFI_Release_v0.3.zip",
		"2337df318845448ebcc8a6a587d15dccec44b54c665ece21250d2f6170732724", mbr.EFISystem, ""}
	pi5D0 = &firmware{github + "NumberOneGit/rpi5-uefi/releases/download/v0.1/RPI5_D0.zip",
		"c4fbbec9cd0d1115c9adab884923061b960de42b4ca6d65ba5f08cb6b46c6fad", mbr.EFISystem, ""}
)

type model struct {
	id, name, nativeFile, advice string
	firmware                     *firmware
}

const eeprom = "Check that USB is enabled in the Pi's EEPROM boot order."
const pi5Validation = "PiBootBridge's UEFI installer flow still needs physical Pi 5 validation."
const otp = "Standalone USB boot requires the Raspberry Pi USB-host OTP setting. Raspberry Pi documents the permanent change."
const unsupported = "Use a model-specific OS image on the Pi's supported boot media. This model has no standalone USB mass-storage boot mode."

var models = []model{
	{"5", "Raspberry Pi 5 Model B (C1)", "BCM2712-RPI-5-B.DTB", eeprom + " " + pi5Validation, pi5C1},
	{"5-d0", "Raspberry Pi 5 Model B (D0)", "BCM2712-RPI-5-B.DTB", eeprom + " Use a current EEPROM dated June 9, 2025 or later for HDMI output. " + pi5Validation, pi5D0},
	{"4b", "Raspberry Pi 4 Model B", "START4.ELF", eeprom, pi4},
	{"400", "Raspberry Pi 400", "START4.ELF", eeprom, pi4},
	{"cm4", "Compute Module 4", "START4.ELF", eeprom + " Use a carrier with accessible boot media. On eMMC models, the eMMC replaces the microSD slot.", pi4},
	{"3bplus", "Raspberry Pi 3 Model B+", "START.ELF", "USB mass-storage boot is enabled out of the box.", pi3},
	{"3b", "Raspberry Pi 3 Model B", "START.ELF", otp + " A companion microSD can load UEFI without changing OTP.", pi3},
	{"3aplus", "Raspberry Pi 3 Model A+", "START.ELF", otp + " On the 3A+ this permanently disables USB device mode.", nil},
	{"zero2w", "Raspberry Pi Zero 2 W", "START.ELF", "USB boot is enabled out of the box. Use a powered OTG data adapter if needed.", nil},
	{"2bv12", "Raspberry Pi 2 Model B v1.2 or v1.3", "START.ELF", otp, nil},
	{"older", "Raspberry Pi 1, Pi 2 v1.1, original Zero or Zero W", "START.ELF", unsupported, nil},
	{"500", "Raspberry Pi 500 or 500+", "BCM2712-RPI-500.DTB", eeprom + " Use a board-specific image.", nil},
	{"cm5", "Compute Module 5", "BCM2712-RPI-CM5-CM5IO.DTB", eeprom + " Use a board-specific image.", nil},
	{"cm3", "Compute Module 3 or 3+", "START.ELF", otp + " Check the carrier's available boot media.", nil},
}

var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "PiBootBridge:", err)
		os.Exit(1)
	}
}

func run(args []string, input io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet("pibootbridge", flag.ContinueOnError)
	flags.SetOutput(out)
	id := flags.String("model", "", "Raspberry Pi model ID")
	device := flags.String("usb", "", "disk ID from --list (same as --disk)")
	flags.StringVar(device, "disk", "", "disk ID from --list: a USB drive, SD card or other disk")
	fan := flags.String("fan", "", "Pi 5 D0 fan: auto, or a constant speed from 0 to 100 percent (asked when omitted)")
	firmwareOnly := flags.Bool("firmware-only", false, "add the Pi firmware to an installed system's EFI partition instead of adding a partition")
	image := flags.String("image", "", "inspect a regular disk image file instead of a USB")
	output := flags.String("output", "", "with --image, create a separate companion image for emulation")
	check := flags.Bool("check", false, "inspect media without writing to it")
	list := flags.Bool("list", false, "list models and connected disks")
	showVersion := flags.Bool("version", false, "print the build version")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	fanGiven := false
	flags.Visit(func(f *flag.Flag) { fanGiven = fanGiven || f.Name == "fan" })
	if fanGiven {
		if _, err := parseFanSpeed(*fan); err != nil {
			return err
		}
	}
	if *showVersion {
		fmt.Fprintln(out, version)
		return nil
	}
	if flags.NArg() != 0 || (*device != "" && *image != "") || (*output != "" && (*image == "" || *check)) ||
		(*firmwareOnly && *image != "") {
		return fmt.Errorf("invalid arguments; see --help")
	}

	in := bufio.NewReader(input)
	var selection model
	if *list || *id == "" {
		fmt.Fprintln(out, "Raspberry Pi models")
		for i, m := range models {
			fmt.Fprintf(out, "  %2d. %s (%s)\n", i+1, m.name, m.id)
		}
		fmt.Fprintln(out, "\nPi 5 Model B comes with two chip versions. C1 is the original and D0 is newer.")
		fmt.Fprintln(out, "  2 GB or 16 GB of RAM means D0. A 4 GB or 8 GB board can be either.")
		fmt.Fprintln(out, "  To check on the Pi in Raspberry Pi OS, run sudo vclog -m | grep bcm2712d0")
		fmt.Fprintln(out, "  If the output says the bcm2712d0 overlay loaded, choose D0.")
		fmt.Fprintln(out, "  If the boot log is available and shows no such overlay, choose C1.")
	}
	if !*list {
		var err error
		selection, err = selectModel(*id, in, out)
		if err != nil {
			return err
		}
		if fanGiven && !fanSupported(selection) {
			return fmt.Errorf("--fan is available for the Pi 5 D0 profile (5-d0); the C1 profile's 2024 device tree has no fan settings, and the other models have no fan header")
		}
	}

	var path string
	var geometry extent
	var target drive
	if *image != "" && !*list {
		path = *image
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("--image requires a regular file")
		}
		geometry = extent{512, info.Size()}
	} else {
		usb, err := drives()
		if err != nil {
			return err
		}
		if *list || *device == "" {
			fmt.Fprintln(out, "\nDisks (the disk this computer runs from is not listed)")
			for i, d := range usb {
				fmt.Fprintf(out, "  %2d. %s\n", i+1, d)
			}
			if len(usb) == 0 {
				fmt.Fprintln(out, "  No disks found.")
			}
		}
		if *list {
			return nil
		}
		if len(usb) == 0 {
			return fmt.Errorf("connect the flashed USB or the disk to prepare, and run PiBootBridge again")
		}
		if *device == "" {
			i, err := choice(in, out, "Disk number", len(usb))
			if err != nil {
				return err
			}
			*device = usb[i].ID
		}
		for _, d := range usb {
			if d.ID == *device {
				target = d
				path, geometry = d.Path, extent{d.Sector, d.Size}
				fmt.Fprintln(out, d)
				break
			}
		}
		if path == "" {
			return fmt.Errorf("disk %q was not found", *device)
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %s (raw USB access may require administrator privileges): %w", path, err)
	}
	defer f.Close()
	result, err := inspect(f, geometry.size, geometry.off, selection)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "\n"+selection.name)
	fmt.Fprintln(out, selection.advice)
	if result.native {
		fmt.Fprintln(out, "Found Raspberry Pi boot files. Check that the OS image lists this exact model.")
	}
	if result.loader == "" {
		if result.pc {
			fmt.Fprintln(out, "Found an x86 EFI loader. Use a release with a Raspberry Pi build or an ARM64 UEFI installer.")
		} else if result.iso {
			fmt.Fprintln(out, "Found an ISO without an ARM64 loader on a USB-visible FAT partition.")
		} else if !result.native {
			fmt.Fprintln(out, "No usable ARM64 removable-media loader or matching Pi boot files were detected.")
		}
	} else {
		fmt.Fprintln(out, "Found an AArch64 UEFI boot application. The OS still needs support for this board.")
		if selection.firmware == nil {
			fmt.Fprintln(out, "PiBootBridge has no companion firmware profile for this model.")
		}
	}
	if result.loader == "" || selection.firmware == nil {
		if *output != "" {
			return fmt.Errorf("cannot build a UEFI companion for this media and model")
		}
		return nil
	}

	if *output != "" {
		fmt.Fprintln(out, "Downloading the verified firmware and building the companion image…")
		if err := createCompanion(*output, *selection.firmware, result); err != nil {
			return err
		}
		fmt.Fprintf(out, "Created %s.\n", *output)
		return nil
	}
	if *image != "" {
		return nil
	}
	if *firmwareOnly {
		return addFirmware(f, target, selection, *check, fanSetting{*fan, fanGiven}, in, out)
	}
	if result.native {
		if *check {
			return nil
		}
		return fmt.Errorf("this USB already has native boot files for this Raspberry Pi model")
	}
	if selection.firmware == pi3 {
		return fmt.Errorf("in-place GPT preparation is available for Pi 4 and Pi 5 models")
	}
	layout, err := readUSBLayout(f, target.Size, target.Sector)
	if err != nil {
		// A disk with an installed system has no free space for a new
		// partition, but its own EFI partition can hold the Pi firmware.
		if _, espErr := findInstalledESP(f, target.Size, target.Sector); espErr == nil {
			fmt.Fprintf(out, "\nThis disk has no room for a PiBootBridge partition (%v),\n", err)
			fmt.Fprintln(out, "but it holds an installed ARM64 system with its own EFI partition.")
			return addFirmware(f, target, selection, *check, fanSetting{*fan, fanGiven}, in, out)
		}
		return err
	}
	if *check {
		if layout.existing {
			fmt.Fprintln(out, "The USB already has a PiBootBridge partition, which can be rewritten.")
		} else {
			fmt.Fprintln(out, "The USB layout has room for a PiBootBridge partition.")
		}
		return nil
	}
	if err := f.Close(); err != nil {
		return err
	}
	extra, err := fanChoice(selection, fanSetting{*fan, fanGiven}, in, out)
	if err != nil {
		return err
	}
	if layout.existing {
		fmt.Fprintf(out, "\nRewrite the existing PiBootBridge partition on %s?\n", target)
		fmt.Fprintln(out, "This replaces the PiBootBridge firmware and menu. The partition table and installer data stay unchanged.")
	} else {
		fmt.Fprintf(out, "\nAdd a PiBootBridge partition to %s in its unused space?\n", target)
		fmt.Fprintln(out, "This rewrites the partition table and keeps the existing installer data.")
	}
	fmt.Fprintf(out, "Type %s to confirm: ", target.ID)
	answer, _ := in.ReadString('\n')
	if strings.TrimSpace(answer) != target.ID {
		fmt.Fprintln(out, "USB unchanged.")
		return nil
	}
	fmt.Fprintln(out, "Downloading the verified firmware and preparing the selected USB…")
	if err := prepareUSB(target, selection, result, layout, extra); err != nil {
		return err
	}
	fmt.Fprintf(out, "Prepared %s. Safely remove it and boot the Pi from this USB.\n", target.ID)
	return nil
}

// addFirmware adds the selected model's Pi firmware to an installed system's
// EFI partition, after explicit confirmation.
func addFirmware(f *os.File, target drive, selection model, check bool, fan fanSetting, in *bufio.Reader, out io.Writer) error {
	if selection.firmware == nil || selection.firmware == pi3 {
		return fmt.Errorf("adding Pi firmware to an installed system is available for Pi 4 and Pi 5 models")
	}
	esp, err := findInstalledESP(f, target.Size, target.Sector)
	if err != nil {
		return err
	}
	kind := "FAT16"
	if esp.fat32 {
		kind = "FAT32"
	}
	fmt.Fprintf(out, "Found the installed system's EFI partition: GPT entry %d, %d MiB, %s.\n", esp.index+1, esp.sectors*usbSector>>20, kind)
	if esp.fat32 && esp.clusters < 65525 {
		fmt.Fprintln(out, "This FAT32 volume is small. Pi bootloaders before 2026-11-16 misread it as FAT16, so update the Pi's EEPROM first.")
	}
	if check {
		fmt.Fprintln(out, "PiBootBridge can add the Pi firmware to this partition.")
		return nil
	}
	extra, err := fanChoice(selection, fan, in, out)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Getting the verified firmware…")
	files, err := loadFirmwareFiles(selection.firmware, allDiskPaths())
	if err != nil {
		return err
	}
	files = withConfig(files, extra)
	add, err := planFirmwareFiles(f, &esp, files)
	if err != nil {
		return err
	}
	if len(add) == 0 {
		fmt.Fprintln(out, "The EFI partition already has this model's Pi firmware. Nothing to do.")
		return nil
	}
	fmt.Fprintf(out, "\nAdd %d Pi firmware files to the EFI partition on %s?\n", len(add), target)
	fmt.Fprintln(out, "No partition is changed and no existing file is replaced. The Pi then starts UEFI from this disk, and UEFI starts the installed system.")
	fmt.Fprintf(out, "Type %s to confirm: ", target.ID)
	answer, _ := in.ReadString('\n')
	if strings.TrimSpace(answer) != target.ID {
		fmt.Fprintln(out, "Disk unchanged.")
		return nil
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := writeInstalledFirmware(target, esp, add, files); err != nil {
		return err
	}
	fmt.Fprintf(out, "Added the Pi firmware to %s and verified it. Remove the installer USB and boot the Pi from this disk.\n", target.ID)
	return nil
}

// fanSetting is the --fan value and whether it was given.
type fanSetting struct {
	value string
	given bool
}

// fanChoice returns the config.txt lines for the selected fan speed. It asks
// when --fan was not given, and returns nothing for models without the
// device tree fan settings.
func fanChoice(selection model, fan fanSetting, in *bufio.Reader, out io.Writer) (string, error) {
	if !fanSupported(selection) {
		return "", nil
	}
	value := fan.value
	if !fan.given {
		fmt.Fprintln(out, "\nThe Pi 5 fan normally speeds up and slows down with the temperature.")
		fmt.Fprintln(out, "A constant speed takes effect once the OS runs in UEFI's Device Tree mode with the Raspberry Pi kernel's fan driver.")
		for {
			fmt.Fprint(out, "Constant fan speed from 0 to 100 percent, or Enter for automatic: ")
			line, err := in.ReadString('\n')
			if _, parseErr := parseFanSpeed(line); parseErr != nil && err == nil {
				fmt.Fprintln(out, parseErr)
				continue
			}
			value = line
			break
		}
	}
	percent, err := parseFanSpeed(value)
	if err != nil {
		return "", err
	}
	if percent == fanAuto {
		fmt.Fprintln(out, "Fan: automatic.")
		return "", nil
	}
	fmt.Fprintf(out, "Fan: constant %d%%.\n", percent)
	if percent == 0 {
		fmt.Fprintln(out, "The fan stays off. Under load the Pi slows itself down to stay cool.")
	}
	return fanConfig(percent), nil
}

func selectModel(id string, in *bufio.Reader, out io.Writer) (model, error) {
	if id == "" {
		i, err := choice(in, out, "Model number", len(models))
		if err != nil {
			return model{}, err
		}
		return models[i], nil
	}
	for _, m := range models {
		if m.id == id {
			return m, nil
		}
	}
	return model{}, fmt.Errorf("unknown model %q; run --list", id)
}

func choice(in *bufio.Reader, out io.Writer, prompt string, count int) (int, error) {
	for {
		fmt.Fprint(out, prompt+" or q to quit: ")
		line, err := in.ReadString('\n')
		if err != nil && len(line) == 0 {
			return 0, fmt.Errorf("selection ended")
		}
		if strings.EqualFold(strings.TrimSpace(line), "q") {
			return 0, fmt.Errorf("selection canceled")
		}
		i, err := strconv.Atoi(strings.TrimSpace(line))
		if err == nil && i >= 1 && i <= count {
			return i - 1, nil
		}
		fmt.Fprintf(out, "Enter a number from 1 to %d.\n", count)
	}
}
