# PiBootBridge

Boot a compatible ARM64 installer USB on a Raspberry Pi with model-specific UEFI firmware and a five-second boot menu.

[Download PiBootBridge](https://github.com/mateimmo14/PiBootBridge/releases/latest)

## Use

1. Flash the OS maker's ARM64 UEFI installer to a USB drive using its recommended tool.
2. Run PiBootBridge in a terminal and select your Pi model and USB disk. The app reads the installer USB and checks for a usable ARM64 EFI loader. Use an administrator terminal on Windows or `sudo` on macOS and Linux if raw-disk permissions prevent reading the USB.
3. Accept the prompt to create a companion image. Flash that image to a **spare microSD or bootable drive** with [Raspberry Pi Imager](https://www.raspberrypi.com/software/) using **Use custom**. Flashing erases the selected companion media.
4. Insert the companion media and the original installer USB in the Pi. If needed, put the companion media first in the Pi boot order. If UEFI boots the installer directly, press **Esc** at the UEFI logo and select the **PIBRIDGE** volume under **Boot Manager**, or use **Boot From File** and select `EFI/BOOT/BOOTAA64.EFI` on that volume.

PiBootBridge boots the scanned installer after five seconds. Press **↑** or **↓** to stop the timer and select **Choose a target disk in the installer**, then press **Enter**. In the installer, choose its storage or partitioning screen, select your installation disk, and review the proposed layout. This option launches the same installer with on-screen guidance. The installer writes its own supported partition layout. Keep the companion available when the installed OS still requires its UEFI firmware, and remove the installer USB when the installer tells you to reboot.

The installer must expose `EFI/BOOT/BOOTAA64.EFI` on a FAT partition visible to UEFI from USB. Some optical ISOs only expose a boot image via El Torito, and some image-writing tools rearrange the media. Follow the distro's USB instructions. x86-only installers, unsupported kernels and missing Raspberry Pi drivers cannot be converted into a working native OS by adding UEFI. For a Pi-specific image such as Raspberry Pi OS or Ubuntu for Raspberry Pi, flash the board-specific image and use the board's native firmware path. The five-second menu applies to the UEFI companion.

| Pi model | UEFI companion |
| --- | --- |
| Pi 3B and 3B+ | [pftf/RPi3](https://github.com/pftf/RPi3). Upstream recommends Device Tree mode for recent Linux installers. |
| Pi 4B, 400 and CM4 | [pftf/RPi4](https://github.com/pftf/RPi4). CM4 eMMC and carrier setups may need different companion media. |
| Pi 5 Model B, BCM2712 C1 | Select `5` for the original [RPi5 UEFI v0.3](https://github.com/worproject/rpi5-uefi/releases/tag/v0.3). |
| Pi 5 Model B, BCM2712 D0 | Select `5-d0` for the [RPI5-D0v1 firmware prerelease](https://github.com/NumberOneGit/rpi5-uefi/releases/tag/v0.1). Use a current Raspberry Pi EEPROM dated June 9, 2025 or later for HDMI output. |
| Other models listed in the app | Native boot checks and model guidance. |

[Official Raspberry Pi USB boot instructions](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#usb-mass-storage-boot) explain EEPROM boot order, OTP requirements and older models. An EFI header check identifies the installer architecture. It cannot verify the installer or installed OS on the selected hardware.

On a Pi 5 running Raspberry Pi OS, run `sudo vclog -m` and look for the loaded `bcm2712d0` overlay to identify D0. The official change notice identifies D0 support starting with the board reported as software model 1.1. PiBootBridge has generated companion images for both revisions. Physical validation of the UEFI installer flow is pending on both. [Raspberry Pi board change notice](https://pip.raspberrypi.com/categories/1129-pcn/documents/RP-006041-PC/PCN-Raspberry-Pi-5B-Rev-4.pdf), [Raspberry Pi forum discussion](https://forums.raspberrypi.com/viewtopic.php?t=388666).

## Command line

```sh
./PiBootBridge-darwin-arm64 --list
sudo ./PiBootBridge-darwin-arm64 --model 4b --usb disk4 --check
sudo ./PiBootBridge-darwin-arm64 --model 4b --usb disk4 --output companion.img
./PiBootBridge-darwin-arm64 --model 4b --image installer.iso --check
./PiBootBridge-darwin-arm64 --model 5-d0 --image installer.iso --output pi5-d0-companion.img
```

Choose the download for your **host computer**, then select the Raspberry Pi inside the app. On macOS or Linux, run `chmod +x` on the downloaded binary first. On Windows, run the `.exe` from PowerShell or Command Prompt.

## Build

Install Go using the version in `go.mod`, plus Clang and LLD. On macOS, Homebrew provides LLD. Then run:

```sh
./firmware/build.sh
go test ./...
go build -o pibootbridge .
```

GitHub Actions rebuilds the standalone Windows, macOS and Linux executables on every push to `main` and replaces the assets on the single **Download** release. The app downloads and verifies the selected board's upstream firmware when creating a companion.
