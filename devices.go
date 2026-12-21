package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

type drive struct {
	ID, Path, Name string
	Size, Sector   int64
}

func (d drive) String() string {
	return fmt.Sprintf("%s (%s, %.1f GiB)", d.ID, d.Name, float64(d.Size)/(1<<30))
}

func command(name string, args ...string) ([]byte, error) {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}

func drives() ([]drive, error) {
	switch runtime.GOOS {
	case "linux":
		return linuxDrives()
	case "darwin":
		return macDrives()
	case "windows":
		return windowsDrives()
	default:
		return nil, fmt.Errorf("USB discovery is unavailable on %s", runtime.GOOS)
	}
}

func linuxDrives() ([]drive, error) {
	out, err := command("lsblk", "--json", "--bytes", "--nodeps", "--output", "PATH,TYPE,TRAN,MODEL,SIZE,LOG-SEC")
	if err != nil {
		return nil, err
	}
	var report struct {
		Devices []struct {
			Path, Type, Tran, Model string
			Size                    int64
			Sector                  int64 `json:"log-sec"`
		} `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return nil, err
	}
	var found []drive
	for _, d := range report.Devices {
		if d.Type == "disk" && d.Tran == "usb" && d.Size > 0 {
			found = append(found, drive{d.Path, d.Path, strings.TrimSpace(d.Model), d.Size, d.Sector})
		}
	}
	return found, nil
}

func diskutilJSON(dest any, args ...string) error {
	plist, err := command("diskutil", args...)
	if err != nil {
		return err
	}
	c := exec.Command("plutil", "-convert", "json", "-o", "-", "-")
	c.Stdin = strings.NewReader(string(plist))
	out, err := c.Output()
	if err != nil {
		return fmt.Errorf("plutil: %w", err)
	}
	return json.Unmarshal(out, dest)
}

func macDrives() ([]drive, error) {
	var list struct{ WholeDisks []string }
	if err := diskutilJSON(&list, "list", "-plist", "external", "physical"); err != nil {
		return nil, err
	}
	var found []drive
	for _, id := range list.WholeDisks {
		var d struct {
			BusProtocol, MediaName string
			Size, DeviceBlockSize  int64
		}
		if err := diskutilJSON(&d, "info", "-plist", id); err != nil {
			return nil, err
		}
		if strings.EqualFold(d.BusProtocol, "USB") && d.Size > 0 {
			found = append(found, drive{id, "/dev/r" + id, d.MediaName, d.Size, d.DeviceBlockSize})
		}
	}
	return found, nil
}

func windowsDrives() ([]drive, error) {
	script := `$ErrorActionPreference = 'Stop'; [Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $disks = @(Get-Disk | Where-Object { $_.BusType -eq 'USB' -and $_.Size -gt 0 -and -not $_.IsOffline } | Select-Object Number,FriendlyName,Size,LogicalSectorSize); ConvertTo-Json -InputObject $disks -Compress`
	out, err := command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return nil, err
	}
	var disks []struct {
		Number                  int
		FriendlyName            string
		Size, LogicalSectorSize int64
	}
	if err := json.Unmarshal(out, &disks); err != nil {
		return nil, err
	}
	var found []drive
	for _, d := range disks {
		id := strconv.Itoa(d.Number)
		found = append(found, drive{id, `\\.\PhysicalDrive` + id, d.FriendlyName, d.Size, d.LogicalSectorSize})
	}
	return found, nil
}
