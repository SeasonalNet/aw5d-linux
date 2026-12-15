package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseProcStat(t *testing.T) {
	tests := []struct {
		line string
		want cpuStat
	}{
		{line: "cpu  100 20 30 400 10 2 3 4 0 0", want: cpuStat{total: 569, idle: 410}},
		{line: "cpu  100 0 0 900 0 0 0 0 100 0", want: cpuStat{total: 1000, idle: 900}},
	}
	for _, test := range tests {
		got, err := parseProcStat(test.line)
		if err != nil {
			t.Fatal(err)
		}
		if got != test.want {
			t.Fatalf("parseProcStat(%q) = %+v, want %+v", test.line, got, test.want)
		}
	}
	if _, err := parseProcStat("cpu nope 0 0 0"); err == nil {
		t.Fatal("parseProcStat() accepted a non-numeric field")
	}
	if _, err := parseProcStat("cpu0 1 2 3 4"); err == nil {
		t.Fatal("parseProcStat() accepted a per-CPU line")
	}
}

func TestCPUTelemetryReadsHwmonLoadAndFrequency(t *testing.T) {
	root := t.TempDir()
	hwmon := filepath.Join(root, "hwmon", "hwmon0")
	cpufreq0 := filepath.Join(root, "cpu", "cpu0", "cpufreq")
	cpufreq1 := filepath.Join(root, "cpu", "cpu1", "cpufreq")
	for _, directory := range []string{hwmon, cpufreq0, cpufreq1} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(hwmon, "name"), "coretemp\n")
	writeFile(t, filepath.Join(hwmon, "temp1_input"), "46500\n")
	writeFile(t, filepath.Join(hwmon, "temp2_input"), "47500\n")
	writeFile(t, filepath.Join(cpufreq0, "scaling_cur_freq"), "2467000\n")
	writeFile(t, filepath.Join(cpufreq1, "scaling_cur_freq"), "2468000\n")
	procStat := filepath.Join(root, "stat")
	writeFile(t, procStat, "cpu 100 0 50 850 0 0 0 0\n")

	telemetry := &cpuTelemetry{
		hwmonRoot:   filepath.Join(root, "hwmon"),
		cpuRoot:     filepath.Join(root, "cpu"),
		procStat:    procStat,
		procCPUInfo: filepath.Join(root, "missing-cpuinfo"),
	}
	temperature, temperatureSource, err := telemetry.temperatureWithSource()
	if err != nil {
		t.Fatal(err)
	}
	if temperature != 48 || temperatureSource != "coretemp:temp2" {
		t.Fatalf("temperatureWithSource() = %d, %q, want round-to-even 48 from coretemp:temp2", temperature, temperatureSource)
	}
	load, err := telemetry.Load()
	if err != nil {
		t.Fatal(err)
	}
	if load != 0 {
		t.Fatalf("first Load() = %d, want 0", load)
	}
	writeFile(t, procStat, "cpu 120 0 60 920 0 0 0 0\n")
	load, err = telemetry.Load()
	if err != nil {
		t.Fatal(err)
	}
	if load != 30 {
		t.Fatalf("second Load() = %d, want 30", load)
	}
	clock, clockSource, err := telemetry.clockMHzWithSource()
	if err != nil {
		t.Fatal(err)
	}
	if clock != 2468 || clockSource != "cpufreq/scaling_cur_freq" {
		t.Fatalf("clockMHzWithSource() = %d, %q, want round-to-even 2468 from cpufreq", clock, clockSource)
	}
}

func TestCPUTelemetryFanRPM(t *testing.T) {
	root := t.TempDir()
	withFan := filepath.Join(root, "hwmon", "hwmon0")
	withoutFan := filepath.Join(root, "hwmon", "hwmon1")
	zeroFan := filepath.Join(root, "hwmon", "hwmon2")
	for _, directory := range []string{withFan, withoutFan, zeroFan} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(withFan, "name"), "it8689\n")
	writeFile(t, filepath.Join(withFan, "fan1_input"), "1200\n")
	writeFile(t, filepath.Join(withFan, "fan2_input"), "1450\n")
	writeFile(t, filepath.Join(withFan, "fan3_input"), "n/a\n")
	writeFile(t, filepath.Join(withoutFan, "name"), "k10temp\n")
	writeFile(t, filepath.Join(zeroFan, "name"), "nct6798\n")
	writeFile(t, filepath.Join(zeroFan, "fan1_input"), "0\n")

	telemetry := &cpuTelemetry{hwmonRoot: filepath.Join(root, "hwmon")}
	rpm, source, err := telemetry.fanRPMWithSource("")
	if err != nil {
		t.Fatal(err)
	}
	if rpm != 1450 || source != "it8689:fan2" {
		t.Fatalf("fanRPMWithSource(\"\") = %d, %q, want highest valid reading 1450 from it8689:fan2", rpm, source)
	}
	if rpm, err = telemetry.FanRPM("it8689:fan1"); err != nil || rpm != 1200 {
		t.Fatalf("FanRPM(it8689:fan1) = %d, %v, want 1200, nil", rpm, err)
	}
	if rpm, err = telemetry.FanRPM("nct6798"); err != nil || rpm != 0 {
		t.Fatalf("FanRPM(nct6798) = %d, %v, want 0, nil", rpm, err)
	}
	if _, err := telemetry.FanRPM("it8689:fan9"); !errors.Is(err, errTelemetryUnavailable) {
		t.Fatalf("FanRPM(it8689:fan9) error = %v, want errTelemetryUnavailable", err)
	}

	telemetry.hwmonRoot = filepath.Join(root, "missing")
	if _, err := telemetry.FanRPM(""); !errors.Is(err, errTelemetryUnavailable) {
		t.Fatalf("FanRPM(\"\") error = %v, want errTelemetryUnavailable", err)
	}
}

func TestCPUTelemetryFallbacksAndUnavailableSources(t *testing.T) {
	root := t.TempDir()
	unsupported := filepath.Join(root, "hwmon", "hwmon0")
	if err := os.MkdirAll(unsupported, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(unsupported, "name"), "acpitz\n")
	writeFile(t, filepath.Join(unsupported, "temp1_input"), "42000\n")
	cpuInfo := filepath.Join(root, "cpuinfo")
	writeFile(t, cpuInfo, "processor : 0\ncpu MHz : 1500.5\nprocessor : 1\ncpu MHz : 1501.5\n")

	telemetry := &cpuTelemetry{
		hwmonRoot:   filepath.Join(root, "hwmon"),
		cpuRoot:     filepath.Join(root, "missing-cpu"),
		procStat:    filepath.Join(root, "missing-stat"),
		procCPUInfo: cpuInfo,
	}
	if _, err := telemetry.Temperature(); err == nil {
		t.Fatal("Temperature() accepted an unsupported hwmon driver")
	}
	clock, source, err := telemetry.clockMHzWithSource()
	if err != nil {
		t.Fatal(err)
	}
	if clock != 1501 || source != "/proc/cpuinfo" {
		t.Fatalf("clockMHzWithSource() = %d, %q, want 1501 from /proc/cpuinfo", clock, source)
	}
	writeFile(t, cpuInfo, "processor : 0\n")
	if _, err := telemetry.ClockMHz(); err == nil {
		t.Fatal("ClockMHz() succeeded without a frequency source")
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}
