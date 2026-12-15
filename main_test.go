package main

import (
	"bytes"
	"context"
	"flag"
	"testing"
	"time"
)

func TestParseConfigPreservesOptionsAndZeroOverrides(t *testing.T) {
	configuration, err := parseConfig([]string{
		"--once",
		"--device", "/dev/hidraw8",
		"--report-length", "65",
		"--interval", "2.5",
		"--temperature", "0",
		"--load", "0",
		"--clock-mhz", "0",
		"--fan-icon-state", "3",
		"--fan-icon-probe-max", "15",
		"--fan-icon-fixed",
		"--fan-sensor", "it8689:fan2",
		"--log-level", "debug",
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !configuration.once || configuration.device != "/dev/hidraw8" || configuration.reportLength != 65 || configuration.interval != 2500*time.Millisecond || configuration.fanIconState != 3 || configuration.fanIconProbeMax != 15 || !configuration.fanIconFixed || configuration.fanSensor != "it8689:fan2" {
		t.Fatalf("unexpected configuration: %+v", configuration)
	}
	if configuration.temperature == nil || *configuration.temperature != 0 || configuration.load == nil || *configuration.load != 0 || configuration.clockMHz == nil || *configuration.clockMHz != 0 || configuration.fanRPM != nil {
		t.Fatalf("zero overrides were not preserved: %+v", configuration)
	}
	if configuration.logLevel != levelDebug {
		t.Fatalf("log level = %v, want debug", configuration.logLevel)
	}
}

func TestParseConfigRejectsInvalidArguments(t *testing.T) {
	tests := [][]string{
		{"--report-length", "63"},
		{"--fan-icon-state", "256"},
		{"--fan-icon-state", "-1"},
		{"--fan-icon-probe-max", "256"},
		{"--fan-icon-probe-max", "-1"},
		{"--once", "--fan-icon-probe"},
		{"--fan-icon-probe", "--fan-rpm", "1500"},
		{"--fan-rpm", "1500", "--fan-sensor", "it8689:fan2"},
		{"--fan-sensor", ":fan2"},
		{"--fan-sensor", "it8689:pump1"},
		{"--interval", "0.01"},
		{"--interval", "NaN"},
		{"--interval", "+Inf"},
		{"--interval", "9223372036.8547764"},
		{"--log-level", "verbose"},
		{"unexpected"},
	}
	for _, arguments := range tests {
		if _, err := parseConfig(arguments, &bytes.Buffer{}); err == nil {
			t.Errorf("parseConfig(%v) succeeded", arguments)
		}
	}
}

func TestRunVersionPrintsBuildStampWithoutHardware(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"--version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(--version) = %d, stderr = %q", code, stderr.String())
	}
	if !bytes.Contains(stdout.Bytes(), []byte("target: ")) || stderr.Len() != 0 {
		t.Fatalf("stdout/stderr = %q/%q", stdout.String(), stderr.String())
	}
}

func TestParseConfigHelp(t *testing.T) {
	var output bytes.Buffer
	_, err := parseConfig([]string{"--help"}, &output)
	if err != flag.ErrHelp {
		t.Fatalf("parseConfig(--help) error = %v, want flag.ErrHelp", err)
	}
	if !bytes.Contains(output.Bytes(), []byte("aw5d doctor")) || !bytes.Contains(output.Bytes(), []byte("-report-length")) || !bytes.Contains(output.Bytes(), []byte("-fan-icon-probe")) || !bytes.Contains(output.Bytes(), []byte("-fan-icon-probe-max")) || !bytes.Contains(output.Bytes(), []byte("-fan-icon-fixed")) || !bytes.Contains(output.Bytes(), []byte("-fan-rpm")) || !bytes.Contains(output.Bytes(), []byte("-fan-sensor")) {
		t.Fatalf("help output does not include doctor and fan icon options: %s", output.String())
	}
}
