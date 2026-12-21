# PiBootBridge maintainer guide

PiBootBridge adds model-specific Raspberry Pi firmware and a five-second UEFI menu to an installer USB. The Go executable runs on macOS, Linux and Windows. The embedded ARM64 UEFI app launches the scanned installer from another partition on the same USB.

## Repository rules

- Keep USB inspection read-only. The normal preparation flow edits the explicitly confirmed USB in place. Validate the existing GPT and installer, preserve installer partition bytes and GUIDs, and stage and verify the new FAT volume before publishing the new partition table. Keep the optional emulator companion output from overwriting an existing file.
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

`devices.go` discovers USB disks. `usb_unix.go` unmounts and opens the selected disk on macOS and Linux, and `linux_mounts.go` validates Linux `lsblk` reports. `media.go` inspects FAT and ARM64 EFI headers. `usb_layout.go` validates and plans GPT changes, `usb_write.go` stages and applies the new partition, and `companion.go` populates the FAT boot volume. `firmware/menu.c` handles boot input and matches the installer by its USB device path, bootloader size and CRC. `.github/workflows/release.yml` publishes the latest successful main build.

## Handoff

The normal USB flow prepares GPT media directly for Pi 4 and Pi 5. The existing `5` ID uses WoR v0.3 for C1 and `5-d0` uses NumberOneGit RPI5-D0v1 for D0. A file-backed 8 GiB USB with the released CiorbaOS 1.0 ARM64 ISO was repartitioned and booted in QEMU as the only USB disk. The PiBootBridge menu appeared first and both choices launched CiorbaOS GRUB from its original EFI partition. The regression test checks that installer bytes and entries survive, the new boot partition is first, the backup GPT moves to the device end, and a second run is refused.

Linux preparation previously failed on every distribution with “the selected USB changed while its partitions were being inspected.” lsblk nests children only under the NAME column, so `--output PATH,…` returns the disk and its partitions as a flat list, and the old one-device check always failed once the USB had partitions. An intermediate fix also panicked on a `*syscall.Stat_t` type assertion. Linux now runs `lsblk --json --list --paths --output PATH,PKNAME,TYPE,MOUNTPOINTS`. The report must contain exactly one whole disk with the selected kernel device number, and every other entry must be a partition whose PKNAME is that disk. LVM, dm-crypt and swap holders are refused with their names. Mounted partitions, or a whole-disk ISO mount, are unmounted with udisksctl and then umount for each mount point. lsblk is queried again until nothing on the disk is mounted, and the disk must then open with `O_EXCL`. Errors show the observed path, type, parent and mount points. Tests use reports captured from Arch's util-linux 2.42.4, which prints `[]` for an unmounted device, and from 2.39.3, which prints `[null]`. The unmount loop was also run end to end with both lsblk binaries against a simulated USB sysfs tree, with one partition mounted twice. A physical Arch USB run still needs confirmation. The user then reported the same error again. The old message no longer exists in the source or the published binary, so the later “changed since inspection” checks in `usb_write.go` now name the drive values, GPT parts or installer fields that differ. Ask for `--version` and the exact error text before the next change.

To reproduce the single-drive test, use the [CiorbaOS 1.0 ARM64 ISO](https://github.com/mateimmo14/CiorbaOS/releases/tag/v1.0.0) flashed raw to GPT media with at least 96 MiB of unused space after the installer. Prepare the USB with `--model 5-d0 --usb <disk-id>`. A file-backed disk can be tested by calling the same layout and write functions on a temporary copy. Boot QEMU's AArch64 `virt` machine with EDK2 and attach the prepared drive as its only USB disk. QEMU runs the embedded menu under its own firmware. Board firmware, HDMI, USB and the installer kernel on the Pi need separate hardware checks. The `--image --output` mode remains available for earlier two-drive emulator checks.

The next task is to confirm the Linux fix on the reporting Arch machine, then verify in-place preparation with a physical USB on each host OS and the Pi 5 installer flow on physical C1 and D0 boards. Use current stable EEPROM, an HDMI display, a USB keyboard, the prepared installer USB and a separate disposable destination drive. Cold-boot from the USB, try both menu choices, then check whether the installer sees the destination and can complete an install and reboot. Record the board stepping, RAM, EEPROM, installer version, media and results here and in the README. Then run the same checks on a Pi 4B before considering other partition schemes.
