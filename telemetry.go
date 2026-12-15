package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var errTelemetryUnavailable = errors.New("telemetry unavailable")

var cpuHwmonDrivers = map[string]bool{
	"coretemp": true,
	"k10temp":  true,
	"zenpower": true,
}

type telemetry interface {
	Temperature() (int, error)
	Load() (int, error)
	ClockMHz() (int, error)
	FanRPM(string) (int, error)
}

type cpuStat struct {
	total uint64
	idle  uint64
}

type cpuTelemetry struct {
	hwmonRoot   string
	cpuRoot     string
	procStat    string
	procCPUInfo string
	previous    *cpuStat
	fanRoot     string
}

func newCPUTelemetry() *cpuTelemetry {
	return &cpuTelemetry{
		hwmonRoot:   "/sys/class/hwmon",
		cpuRoot:     "/sys/devices/system/cpu",
		procStat:    "/proc/stat",
		procCPUInfo: "/proc/cpuinfo",
		fanRoot:     "/sys/class/hwmon",
	}
}

// FanRPM returns the selected fan tachometer reading. When selector is empty,
// it uses the highest valid fan*_input across hwmon. A selector can be a hwmon
// chip name (for example "it8689") or chip/channel ("it8689:fan2").
func (telemetry *cpuTelemetry) FanRPM(selector string) (int, error) {
	value, _, err := telemetry.fanRPMWithSource(selector)
	return value, err
}

func (telemetry *cpuTelemetry) fanRPMWithSource(selector string) (int, string, error) {
	chipSelector, channelSelector, err := parseFanSelector(selector)
	if err != nil {
		return 0, "", err
	}
	roots := []string{telemetry.hwmonRoot}
	if telemetry.fanRoot != "" && telemetry.fanRoot != telemetry.hwmonRoot {
		roots = append(roots, telemetry.fanRoot)
	}
	highest := 0
	highestSource := ""
	found := false
	seen := map[string]bool{}
	for _, root := range roots {
		hwmons, _ := filepath.Glob(filepath.Join(root, "hwmon*"))
		for _, hwmon := range hwmons {
			if seen[hwmon] {
				continue
			}
			seen[hwmon] = true
			name, nameErr := readTrimmed(filepath.Join(hwmon, "name"))
			if chipSelector != "" && (nameErr != nil || name != chipSelector) {
				continue
			}
			sourceName := name
			if sourceName == "" {
				sourceName = filepath.Base(hwmon)
			}
			inputs, _ := filepath.Glob(filepath.Join(hwmon, "fan*_input"))
			for _, input := range inputs {
				channel := strings.TrimSuffix(filepath.Base(input), "_input")
				if channelSelector != "" && channel != channelSelector {
					continue
				}
				text, err := readTrimmed(input)
				if err != nil {
					continue
				}
				value, err := strconv.Atoi(text)
				if err != nil || value < 0 {
					continue
				}
				if !found || value > highest {
					highest = value
					highestSource = sourceName + ":" + channel
				}
				found = true
			}
		}
	}
	if !found {
		if selector != "" {
			return 0, "", fmt.Errorf("fan tachometer %q not found in hwmon: %w", selector, errTelemetryUnavailable)
		}
		return 0, "", fmt.Errorf("no fan tachometer sensor found in hwmon: %w", errTelemetryUnavailable)
	}
	return highest, highestSource, nil
}

func parseFanSelector(selector string) (string, string, error) {
	if selector == "" {
		return "", "", nil
	}
	parts := strings.Split(selector, ":")
	if len(parts) > 2 || parts[0] == "" {
		return "", "", fmt.Errorf("fan sensor must be CHIP or CHIP:fanN")
	}
	if len(parts) == 2 {
		channel := parts[1]
		if len(channel) < 4 || !strings.HasPrefix(channel, "fan") {
			return "", "", fmt.Errorf("fan sensor must be CHIP or CHIP:fanN")
		}
		if _, err := strconv.Atoi(channel[3:]); err != nil {
			return "", "", fmt.Errorf("fan sensor must be CHIP or CHIP:fanN")
		}
		return parts[0], channel, nil
	}
	return parts[0], "", nil
}

func (telemetry *cpuTelemetry) Temperature() (int, error) {
	value, _, err := telemetry.temperatureWithSource()
	return value, err
}

func (telemetry *cpuTelemetry) temperatureWithSource() (int, string, error) {
	hwmons, _ := filepath.Glob(filepath.Join(telemetry.hwmonRoot, "hwmon*"))
	var highestMilli int64
	highestSource := ""
	found := false
	for _, hwmon := range hwmons {
		name, err := readTrimmed(filepath.Join(hwmon, "name"))
		if err != nil || !cpuHwmonDrivers[name] {
			continue
		}
		inputs, _ := filepath.Glob(filepath.Join(hwmon, "temp*_input"))
		for _, input := range inputs {
			text, err := readTrimmed(input)
			if err != nil {
				continue
			}
			value, err := strconv.ParseInt(text, 10, 64)
			if err != nil || value <= 0 || value >= 150000 {
				continue
			}
			if !found || value > highestMilli {
				highestMilli = value
				highestSource = name + ":" + strings.TrimSuffix(filepath.Base(input), "_input")
				found = true
			}
		}
	}
	if !found {
		return 0, "", fmt.Errorf("no supported CPU temperature sensor found in hwmon: %w", errTelemetryUnavailable)
	}
	return int(math.RoundToEven(float64(highestMilli) / 1000)), highestSource, nil
}

func parseProcStat(line string) (cpuStat, error) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuStat{}, errors.New("invalid aggregate /proc/stat CPU line")
	}
	values := make([]uint64, 0, len(fields)-1)
	for _, field := range fields[1:] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return cpuStat{}, errors.New("non-numeric aggregate /proc/stat CPU field")
		}
		values = append(values, value)
	}
	idle := values[3]
	if len(values) > 4 {
		idle += values[4]
	}
	var total uint64
	for _, value := range values[:min(8, len(values))] {
		total += value
	}
	return cpuStat{total: total, idle: idle}, nil
}

func (telemetry *cpuTelemetry) Load() (int, error) {
	contents, err := os.ReadFile(telemetry.procStat)
	if err != nil {
		return 0, err
	}
	firstLine, _, _ := strings.Cut(string(contents), "\n")
	current, err := parseProcStat(firstLine)
	if err != nil {
		return 0, err
	}
	previous := telemetry.previous
	telemetry.previous = &current
	if previous == nil || current.total <= previous.total {
		return 0, nil
	}
	totalDelta := current.total - previous.total
	idleDelta := uint64(0)
	if current.idle > previous.idle {
		idleDelta = current.idle - previous.idle
	}
	if idleDelta > totalDelta {
		idleDelta = totalDelta
	}
	load := math.RoundToEven(float64(totalDelta-idleDelta) * 100 / float64(totalDelta))
	return max(0, min(100, int(load))), nil
}

func (telemetry *cpuTelemetry) ClockMHz() (int, error) {
	value, _, err := telemetry.clockMHzWithSource()
	return value, err
}

func (telemetry *cpuTelemetry) clockMHzWithSource() (int, string, error) {
	paths, _ := filepath.Glob(filepath.Join(telemetry.cpuRoot, "cpu[0-9]*", "cpufreq", "scaling_cur_freq"))
	values := make([]float64, 0, len(paths))
	for _, path := range paths {
		text, err := readTrimmed(path)
		if err != nil {
			continue
		}
		value, err := strconv.ParseFloat(text, 64)
		if err == nil && value > 0 {
			values = append(values, value/1000)
		}
	}
	source := "cpufreq/scaling_cur_freq"
	if len(values) == 0 {
		source = "/proc/cpuinfo"
		contents, err := os.ReadFile(telemetry.procCPUInfo)
		if err == nil {
			for _, line := range strings.Split(string(contents), "\n") {
				if !strings.HasPrefix(strings.ToLower(line), "cpu mhz") {
					continue
				}
				_, valueText, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				value, err := strconv.ParseFloat(strings.TrimSpace(valueText), 64)
				if err == nil && value > 0 {
					values = append(values, value)
				}
			}
		}
	}
	if len(values) == 0 {
		return 0, "", fmt.Errorf("no CPU frequency source found: %w", errTelemetryUnavailable)
	}
	var total float64
	for _, value := range values {
		total += value
	}
	return int(math.RoundToEven(total / float64(len(values)))), source, nil
}

func readTrimmed(path string) (string, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(contents)), nil
}
