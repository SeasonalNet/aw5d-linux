package main

import (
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
	temperature, err := telemetry.Temperature()
	if err != nil {
		t.Fatal(err)
	}
	if temperature != 48 {
		t.Fatalf("Temperature() = %d, want round-to-even 48", temperature)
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
	clock, err := telemetry.ClockMHz()
	if err != nil {
		t.Fatal(err)
	}
	if clock != 2468 {
		t.Fatalf("ClockMHz() = %d, want round-to-even 2468", clock)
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
	clock, err := telemetry.ClockMHz()
	if err != nil {
		t.Fatal(err)
	}
	if clock != 1501 {
		t.Fatalf("ClockMHz() = %d, want 1501", clock)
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
