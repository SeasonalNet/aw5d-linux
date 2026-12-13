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
		"--log-level", "debug",
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !configuration.once || configuration.device != "/dev/hidraw8" || configuration.reportLength != 65 || configuration.interval != 2500*time.Millisecond {
		t.Fatalf("unexpected configuration: %+v", configuration)
	}
	if configuration.temperature == nil || *configuration.temperature != 0 || configuration.load == nil || *configuration.load != 0 || configuration.clockMHz == nil || *configuration.clockMHz != 0 {
		t.Fatalf("zero overrides were not preserved: %+v", configuration)
	}
	if configuration.logLevel != levelDebug {
		t.Fatalf("log level = %v, want debug", configuration.logLevel)
	}
}

func TestParseConfigRejectsInvalidArguments(t *testing.T) {
	tests := [][]string{
		{"--report-length", "63"},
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
	if !bytes.Contains(output.Bytes(), []byte("-report-length")) {
		t.Fatalf("help output does not include report-length: %s", output.String())
	}
}
