//go:build !linux

package main

import "fmt"

func writeInstalledFirmware(drive, installedESP, []firmwareFile, []firmwareFile) error {
	return fmt.Errorf("adding Pi firmware to an installed system currently needs Linux. Use a Linux computer with an SD card reader, or the live system on the PiBootBridge USB")
}
