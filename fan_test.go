package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFanSpeed(t *testing.T) {
	for in, want := range map[string]int{"": fanAuto, "auto": fanAuto, " AUTO\n": fanAuto, "0": 0, "60": 60, "60%\n": 60, "100": 100} {
		if got, err := parseFanSpeed(in); err != nil || got != want {
			t.Errorf("parseFanSpeed(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"-1", "101", "fast", "50.5"} {
		if _, err := parseFanSpeed(in); err == nil {
			t.Errorf("parseFanSpeed(%q) was accepted", in)
		}
	}
}

func TestFanConfigSetsEveryLevel(t *testing.T) {
	if fanConfig(fanAuto) != "" {
		t.Fatal("automatic fan must leave config.txt unchanged")
	}
	cfg := fanConfig(60)
	for level := 0; level < 4; level++ {
		want := fmt.Sprintf("dtparam=fan_temp%d=%d,fan_temp%d_speed=153\n", level, 20000+1000*level, level)
		if !strings.Contains(cfg, want) {
			t.Errorf("missing %q in\n%s", want, cfg)
		}
	}
	if !strings.Contains(fanConfig(100), "_speed=255") || !strings.Contains(fanConfig(0), "_speed=0\n") {
		t.Fatal("0% and 100% must map to PWM 0 and 255")
	}
}

func TestFanOnlyForD0(t *testing.T) {
	for _, m := range models {
		if fanSupported(m) != (m.id == "5-d0") {
			t.Errorf("fanSupported(%s) = %v", m.id, fanSupported(m))
		}
	}
	var out bytes.Buffer
	err := run([]string{"--model", "5", "--fan", "50", "--image", "missing.img"}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "5-d0") {
		t.Fatalf("--fan with the C1 profile must be refused, got %v", err)
	}
	if err := run([]string{"--model", "5-d0", "--fan", "fast"}, strings.NewReader(""), &out); err == nil {
		t.Fatal("an invalid --fan value must be refused")
	}
}

func TestFanChoicePrompt(t *testing.T) {
	d0 := models[1]
	var out bytes.Buffer
	extra, err := fanChoice(d0, fanSetting{}, bufio.NewReader(strings.NewReader("loud\n70\n")), &out)
	if err != nil || extra != fanConfig(70) || !strings.Contains(out.String(), "whole percentage") {
		t.Fatalf("prompt: %q, %v\n%s", extra, err, out.String())
	}
	if extra, err := fanChoice(d0, fanSetting{}, bufio.NewReader(strings.NewReader("\n")), &out); err != nil || extra != "" {
		t.Fatalf("Enter must keep the fan automatic: %q, %v", extra, err)
	}
	if extra, err := fanChoice(d0, fanSetting{"40", true}, bufio.NewReader(strings.NewReader("")), &out); err != nil || extra != fanConfig(40) {
		t.Fatalf("--fan must not prompt: %q, %v", extra, err)
	}
	if extra, err := fanChoice(models[0], fanSetting{}, bufio.NewReader(strings.NewReader("")), &out); err != nil || extra != "" {
		t.Fatalf("C1 must not get fan settings: %q, %v", extra, err)
	}
}

// A volume prepared with a fan speed still serves the verified upstream
// firmware for firmware-only mode, and a different speed can be applied.
func TestFanConfigOnVolumeKeepsManifestCheck(t *testing.T) {
	for _, upstream := range []string{"armstub=RPI_EFI.fd\n", "armstub=RPI_EFI.fd"} {
		archive := map[string][]byte{"config.txt": []byte(upstream), "RPI_EFI.fd": []byte("uefi")}
		manifest := map[string]string{}
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for _, name := range []string{"RPI_EFI.fd", "config.txt"} {
			manifest[name] = fmt.Sprintf("%x", sha256.Sum256(archive[name]))
			e, _ := w.Create(name)
			e.Write(archive[name])
		}
		w.Close()
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		fw := *pi5D0
		fw.config = fanConfig(80)
		name := filepath.Join(t.TempDir(), "pibridge.img")
		if err := writeCompanion(name, fw, media{loaderSize: 1, crc: 2}, zr.File); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		v := openFAT(f, extent{bootPartitionOffset, imageSize - bootPartitionOffset})
		entry, ok := v.file("config.txt")
		if !ok {
			t.Fatal("config.txt missing")
		}
		written := v.contents(entry)
		if !bytes.HasPrefix(written, []byte(upstream)) || !bytes.HasSuffix(written, []byte(fanConfig(80))) {
			t.Fatalf("config.txt = %q", written)
		}
		files, ok := filesFromVolume(v, manifest)
		f.Close()
		if !ok {
			t.Fatalf("fan settings broke the manifest check for %q", upstream)
		}
		for _, file := range withConfig(files, fanConfig(30)) {
			if file.name == "config.txt" && string(file.data) != string(appendConfig([]byte(upstream), fanConfig(30))) {
				t.Fatalf("reapplied config.txt = %q", file.data)
			}
		}
		for _, file := range files {
			if file.name == "config.txt" && string(file.data) != upstream {
				t.Fatalf("recovered config.txt = %q", file.data)
			}
		}
	}
}
