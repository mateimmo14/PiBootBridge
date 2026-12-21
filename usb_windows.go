package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

const (
	lockVolume     = 0x00090018 // FSCTL_LOCK_VOLUME
	dismountVolume = 0x00090020 // FSCTL_DISMOUNT_VOLUME
)

func lockUSB(d drive) (*os.File, func(), error) {
	number, err := strconv.ParseUint(d.ID, 10, 32)
	if err != nil {
		return nil, nil, err
	}
	name, err := windows.UTF16PtrFromString(fmt.Sprintf(`Global\PiBootBridge-Disk-%d`, number))
	if err != nil {
		return nil, nil, err
	}
	// The lifetime of the named object prevents a second PiBootBridge process
	// from reaching the same disk even when it exposes no mountable volumes.
	lock, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if lock != 0 {
			windows.CloseHandle(lock)
		}
		return nil, nil, fmt.Errorf("cannot reserve the selected USB for preparation: %w", err)
	}
	transferred := false
	defer func() {
		if !transferred {
			windows.CloseHandle(lock)
		}
	}()
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'; $p = @(Get-Partition -DiskNumber %d | ForEach-Object AccessPaths | Where-Object { $_ -and $_.StartsWith('\\?\Volume{') }); ConvertTo-Json -InputObject $p -Compress`, number)
	out, err := command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot enumerate volumes on the selected USB: %w", err)
	}
	var volumes []string
	if err := json.Unmarshal(out, &volumes); err != nil {
		return nil, nil, err
	}
	var handles []windows.Handle
	closeVolumes := func() {
		for _, handle := range handles {
			windows.CloseHandle(handle)
		}
	}
	seen := make(map[string]bool)
	for _, volume := range volumes {
		volume = strings.TrimSuffix(volume, "\\")
		if seen[volume] {
			continue
		}
		seen[volume] = true
		handle, err := openWritableWindowsDevice(volume)
		if err != nil {
			closeVolumes()
			return nil, nil, fmt.Errorf("cannot open a USB volume for locking: %w", err)
		}
		handles = append(handles, handle)
		var returned uint32
		if err := windows.DeviceIoControl(handle, lockVolume, nil, 0, nil, 0, &returned, nil); err != nil {
			closeVolumes()
			return nil, nil, fmt.Errorf("cannot lock a volume on the selected USB; close any apps using it: %w", err)
		}
		if err := windows.DeviceIoControl(handle, dismountVolume, nil, 0, nil, 0, &returned, nil); err != nil {
			closeVolumes()
			return nil, nil, fmt.Errorf("cannot dismount a volume on the selected USB: %w", err)
		}
	}
	handle, err := openWritableWindowsDevice(d.Path)
	if err != nil {
		closeVolumes()
		return nil, nil, fmt.Errorf("cannot open the selected USB for writing; use an administrator terminal: %w", err)
	}
	f := os.NewFile(uintptr(handle), d.Path)
	transferred = true
	return f, func() {
		f.Close()
		closeVolumes()
		windows.CloseHandle(lock)
	}, nil
}

func openWritableWindowsDevice(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
}
