# PiBootBridge

Add a Raspberry Pi boot partition directly to a compatible ARM64 installer USB. The Pi starts PiBootBridge from that USB, then launches the installer on the same drive.

[Download PiBootBridge](https://github.com/mateimmo14/PiBootBridge/releases/latest)

## Use

1. Flash the OS maker's ARM64 UEFI installer to a USB drive using its recommended raw image writer.
2. Run PiBootBridge as administrator on Windows or with `sudo` on macOS or Linux. Select the Pi model and flashed USB. If Linux reports that the device is busy, unmount the USB volumes and retry.
3. Confirm by typing the displayed USB ID. PiBootBridge creates a FAT32 boot partition in unallocated space on that USB, checks the written contents and puts the new partition first in the GPT. The existing partition data stays in place. Partition numbers may change.
4. Safely remove the USB, plug it into the Pi and boot from USB. Enable USB in the Pi's EEPROM boot order if needed. If UEFI goes straight to the installer, its **Boot Manager** can start `EFI/BOOT/BOOTAA64.EFI` on the **PIBRIDGE** volume.

Any storage device can be the installer or the target: USB drives, SD cards in a reader or the Pi's slot, and other external or internal disks. The disk the computer is running from is never listed.

### Boot the installed system without the USB

After the installer has written the system to another disk, such as the Pi's SD card, that disk still lacks the Pi firmware the Raspberry Pi bootloader looks for. Run PiBootBridge again, select the same Pi model and the installed disk, and confirm. It adds the model's firmware files (`config.txt`, `RPI_EFI.fd`, device trees and overlays) to the installed system's existing EFI partition. It never adds or moves a partition, never replaces an existing file, and reads every file back from the raw disk afterwards. The Pi then starts UEFI from that disk, and UEFI starts the installed system's `EFI/BOOT/BOOTAA64.EFI`. This mode starts by itself when the disk has no free space and holds an installed ARM64 system. `--firmware-only` selects it directly. It needs Linux, for example a Linux PC with a card reader, or the live system on the Pi itself. Without a network, PiBootBridge takes the firmware from a connected PiBootBridge USB and checks each file against the checksums of the pinned firmware download.

PiBootBridge boots the installer after five seconds. Press **↑** or **↓** to stop the timer and select **Choose a target disk in the installer**, then press **Enter**. In the installer, choose a separate installation disk and review its partition layout. PiBootBridge stays on the source USB. The OS installer manages the destination's partitions and its own bootloader. If the installed OS still needs the Raspberry Pi UEFI firmware on the USB, keep it attached and select the installed system in the UEFI Boot Manager.

In-place preparation requires a valid GPT USB with 512-byte logical sectors, roughly 96 MiB of unallocated space after the installer, and `EFI/BOOT/BOOTAA64.EFI` on a FAT partition. The tool rejects MBR-only, optical-only and overlapping layouts. Hybrid ISOs often carry a 248-entry GPT, which the Raspberry Pi bootloader skips, so PiBootBridge rewrites it as a standard 128-entry GPT without moving or changing any partition. The installer still needs an ARM64 kernel and drivers for the selected board. Use the OS maker's native boot instructions for Pi-specific images such as Raspberry Pi OS.

| Pi model | In-place USB firmware |
| --- | --- |
| Pi 3B and 3B+ | Native boot checks. In-place GPT preparation is available for Pi 4 and Pi 5. |
| Pi 4B, 400 and CM4 | [pftf/RPi4](https://github.com/pftf/RPi4). CM4 eMMC and carrier setups may need different companion media. |
| Pi 5 Model B, BCM2712 C1 | Select `5` for the original [RPi5 UEFI v0.3](https://github.com/worproject/rpi5-uefi/releases/tag/v0.3). |
| Pi 5 Model B, BCM2712 D0 | Select `5-d0` for the [RPI5-D0v1 firmware prerelease](https://github.com/NumberOneGit/rpi5-uefi/releases/tag/v0.1). Use a current Raspberry Pi EEPROM dated June 9, 2025 or later for HDMI output. On a physical 4 GB D0 board, a prepared CiorbaOS 1.0 USB went through the menu and started booting CiorbaOS. |
| Other models listed in the app | Native boot checks and model guidance. |

[Official Raspberry Pi USB boot instructions](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#usb-mass-storage-boot) explain EEPROM boot order, OTP requirements and older models. An EFI header check identifies the installer architecture. It cannot verify the installer or installed OS on the selected hardware.

On a Pi 5 running Raspberry Pi OS, run `sudo vclog -m` and look for the loaded `bcm2712d0` overlay to identify D0. The official change notice identifies D0 support starting with the board reported as software model 1.1. Picking `5` on a D0 board makes the bootloader reject the boot partition, because the C1 firmware has no D0 device tree. [Raspberry Pi board change notice](https://pip.raspberrypi.com/categories/1129-pcn/documents/RP-006041-PC/PCN-Raspberry-Pi-5B-Rev-4.pdf), [Raspberry Pi forum discussion](https://forums.raspberrypi.com/viewtopic.php?t=388666).

### Pi 5 fan speed

With `5-d0`, PiBootBridge asks for a constant fan speed before it writes, or takes it from `--fan` (a percentage from 0 to 100, or `auto`). Press Enter to keep the normal temperature-based fan curve. A constant speed adds `dtparam=cooling_fan=on` and the four `fan_temp…` levels, all set to the same speed, at the end of `config.txt`. Raspberry Pi's `dtmerge` applies them to the D0 device tree as `cooling-levels = <0 153 153 153 153>` for 60%. The boot firmware doesn't run the fan itself. It spins it briefly to detect it, then the OS kernel's fan driver takes over. So the setting only works once the OS runs with UEFI's **System Table Mode** set to Device Tree, under a kernel that has the Raspberry Pi fan and RP1 PWM drivers, such as Raspberry Pi OS or Ubuntu's `linux-raspi`. The UEFI firmware lists RP1 PWM as not working, and generic distribution kernels, including CiorbaOS 1.0's 6.8 kernel, don't drive the Pi 5 fan. The C1 profile's March 2024 device tree has no `fan_temp…` settings, so `--fan` is refused with `5`. To change the speed later, rewrite the USB, or run firmware-only mode with a fresh EFI partition, because existing files are never replaced. This hasn't been tested on a physical board yet.

## Command line

```sh
./PiBootBridge-darwin-arm64 --list
sudo ./PiBootBridge-darwin-arm64 --model 4b --usb disk4 --check
sudo ./PiBootBridge-darwin-arm64 --model 4b --usb disk4
sudo ./PiBootBridge-linux-arm64 --model 5-d0 --disk /dev/mmcblk0 --firmware-only
sudo ./PiBootBridge-linux-arm64 --model 5-d0 --disk /dev/sda --fan 60
./PiBootBridge-darwin-arm64 --model 4b --image installer.iso --check
```

Choose the download for your **host computer**, then select the Raspberry Pi inside the app. On macOS or Linux, run `chmod +x` on the downloaded binary first. On Windows, run the `.exe` from PowerShell or Command Prompt.

## Build

Install Go using the version in `go.mod`, plus Clang and LLD. On macOS, Homebrew provides LLD. Then run:

```sh
./firmware/build.sh
go test ./...
go build -o pibootbridge .
```

GitHub Actions rebuilds the standalone Windows, macOS and Linux executables on every push to `main` and replaces the assets on the single **Download** release. The app downloads and verifies the selected board's upstream firmware before preparing a USB.
