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

The first version implements USB inspection, companion-image creation, the five-second UEFI menu and installer partitioning guidance. The repository has unit coverage for EFI architecture detection, companion filesystem creation and output overwrite protection. The official Debian ARM64 mini installer produced companion images for the Pi 3B+, 4B and 5. QEMU AArch64 running EDK2 reached Debian's GRUB menu through both the timed default and the arrow-key target-selection flow. No physical Pi has been tested.

To reproduce the emulator check, use the [Debian ARM64 mini installer](https://deb.debian.org/debian/dists/stable/main/installer-arm64/current/images/netboot/mini.iso) as both the scan input and second virtual USB disk. Generate a Pi 4B companion with `--model 4b --image mini.iso --output companion.img`. Boot QEMU's AArch64 `virt` machine with EDK2 and attach the companion as the first USB disk. Confirm that the default and arrow-key selections each reach Debian's GRUB menu. QEMU runs the embedded menu under its own firmware and does not validate the board-specific firmware.

Next task is a physical Pi 4B smoke test with a Debian ARM64 installer USB, the companion on microSD, and a separate disposable destination drive. Verify both the timed boot and arrow-key path, check that the installer can see the target and keep the companion available when booting the installed OS. Record the board revision, EEPROM version, media, installer version and results here and in the README where relevant. After that, assess a single-drive mode for writable installer layouts that can keep the firmware in a separate FAT partition without changing the existing payload.
