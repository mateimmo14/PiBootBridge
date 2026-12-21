package main

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// The Pi 5 fan header is driven by the OS kernel, not by the boot firmware:
// newer EEPROMs spin the fan briefly to detect it and then leave it off until
// the kernel's fan driver starts. The kernel reads its thermal levels from
// the device tree, and config.txt can change them with the fan_temp*
// parameters of the Raspberry Pi device tree. Giving all four levels the same
// speed and low thresholds makes the speed constant once the OS is running.
//
// Only the D0 profile's device trees, built in 2025, have those parameters.
// The C1 profile ships a March 2024 device tree without them.

const fanAuto = -1

// fanMarker starts the block PiBootBridge appends to config.txt, so a
// verified copy of the upstream file can be recovered from a prepared volume.
const fanMarker = "# PiBootBridge constant fan speed"

func fanSupported(m model) bool {
	return m.firmware == pi5D0
}

// parseFanSpeed accepts "auto" or a whole percentage from 0 to 100.
func parseFanSpeed(s string) (int, error) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" || strings.EqualFold(s, "auto") {
		return fanAuto, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 100 {
		return 0, fmt.Errorf("fan speed must be auto or a whole percentage from 0 to 100, not %q", s)
	}
	return n, nil
}

// fanConfig returns the config.txt lines for a constant fan speed.
func fanConfig(percent int) string {
	if percent == fanAuto {
		return ""
	}
	pwm := (percent*255 + 50) / 100
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s: %d%%\n", fanMarker, percent)
	b.WriteString("# The OS applies this. It needs UEFI in Device Tree mode and a kernel with the Raspberry Pi fan driver.\n")
	b.WriteString("dtparam=cooling_fan=on\n")
	// Thresholds are in millidegrees and must rise from level to level.
	for level := 0; level < 4; level++ {
		fmt.Fprintf(&b, "dtparam=fan_temp%d=%d,fan_temp%d_speed=%d\n", level, 20000+1000*level, level, pwm)
	}
	return b.String()
}

// withConfig returns files with extra lines appended to config.txt.
func withConfig(files []firmwareFile, extra string) []firmwareFile {
	if extra == "" {
		return files
	}
	out := make([]firmwareFile, len(files))
	copy(out, files)
	for i, f := range out {
		if f.name == "config.txt" {
			out[i].data = appendConfig(f.data, extra)
		}
	}
	return out
}

func appendConfig(data []byte, extra string) []byte {
	out := append([]byte(nil), data...)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return append(out, extra...)
}

// configCandidates returns the possible upstream contents of a config.txt
// that PiBootBridge may have extended: the file itself, and the file without
// the appended fan block, with and without the newline before it.
func configCandidates(data []byte) [][]byte {
	i := bytes.Index(data, []byte("\n\n"+fanMarker))
	if i < 0 {
		return [][]byte{data}
	}
	return [][]byte{data, data[:i+1], data[:i]}
}
