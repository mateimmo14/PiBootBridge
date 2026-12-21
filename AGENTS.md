# PiBootBridge maintainer guide

PiBootBridge inspects installer USBs and creates model-specific Raspberry Pi UEFI companion images. The Go executable runs on macOS, Linux and Windows. The embedded ARM64 UEFI app runs on the Pi and launches the scanned installer from a separate volume. It selects the default after five seconds and lets arrow keys interrupt the timer.

## Repository rules

- Keep USB inspection read-only. Creating a companion must use a new regular output file and preserve any existing file at that path.
- Keep the installer in charge of selecting and partitioning its destination disk. Run hardware-specific setup through documented upstream firmware and verify checksums on firmware downloads.
- Document support per Pi model. An ARM64 installer needs its own board and driver support. Label experimental firmware and distinguish physical-board results from emulator results.
- Keep each host download a single executable with the UEFI menu embedded. Use the existing rolling **Download** release and keep its description empty.
- Before a handoff, update the work status and next action below. If the owner says “stop after this,” finish and verify the current task, update this handoff, and stop before starting the next task.

## Build and verification

Run the following from the repository root with Clang, LLD and the Go version in `go.mod`.

```sh
./firmware/build.sh
go test ./...
go vet ./...
go build -o pibootbridge .
```

`devices.go` discovers USB disks. `media.go` inspects partition tables, FAT and ARM64 EFI headers. `companion.go` builds the image. `firmware/menu.c` handles boot input and locates the original installer by bootloader size and CRC. `.github/workflows/release.yml` publishes the latest successful main build.

## Handoff

The app implements USB inspection, companion-image creation, the five-second UEFI menu and installer partitioning guidance. The repository has unit coverage for EFI architecture detection, companion filesystem creation and output overwrite protection. Pi 5 Model B has two pinned firmware profiles. The existing `5` ID uses WoR v0.3 for C1 and `5-d0` uses NumberOneGit RPI5-D0v1 for D0. The official Debian ARM64 mini installer produced companion images for the Pi 3B+, 4B and both Pi 5 profiles. Both menu paths reached Debian GRUB in QEMU using the 4B, C1 and D0 images. No physical Pi has been tested.

To reproduce the emulator check, use the [Debian ARM64 mini installer](https://deb.debian.org/debian/dists/stable/main/installer-arm64/current/images/netboot/mini.iso) as both the scan input and second virtual USB disk. Generate a companion with `--model 5-d0 --image mini.iso --output companion.img`, or substitute `5` or `4b`. Boot QEMU's AArch64 `virt` machine with EDK2 and attach the companion as the first USB disk. Confirm that the default and arrow-key selections each reach Debian's GRUB menu. QEMU runs the embedded menu under its own firmware. Board firmware, HDMI, USB and the installer kernel on the Pi need separate hardware checks.

The next task is to verify the Pi 5 installer flow on physical C1 and D0 boards. Use the matching companion on a spare microSD, current stable EEPROM, an HDMI display, a USB keyboard, a compatible ARM64 installer USB and a separate disposable destination drive. Check that the menu appears on a cold boot, the default launches after five seconds, the keyboard can choose the target-selection route, and the installer sees the destination. Complete an installation and boot the installed OS to establish a documented supported combination. Record the board stepping, RAM, EEPROM, installer version, media and results here and in the README. Keep hardware verification pending until there are results from both steppings. Then run the same checks on a Pi 4B and assess single-drive mode.
