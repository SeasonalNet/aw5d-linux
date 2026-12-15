package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeDiagnosticTelemetry struct {
	*fakeTelemetry
}

func (source *fakeDiagnosticTelemetry) temperatureWithSource() (int, string, error) {
	value, err := source.Temperature()
	return value, "coretemp:temp2", err
}

func (source *fakeDiagnosticTelemetry) clockMHzWithSource() (int, string, error) {
	value, err := source.ClockMHz()
	return value, "cpufreq/scaling_cur_freq", err
}

func (source *fakeDiagnosticTelemetry) fanRPMWithSource(selector string) (int, string, error) {
	value, err := source.FanRPM(selector)
	return value, "it8689:fan2", err
}

func TestParseDoctorConfig(t *testing.T) {
	configuration, err := parseDoctorConfig([]string{"--device", "/dev/hidraw8", "--fan-sensor", "it8689:fan1"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if configuration.device != "/dev/hidraw8" || configuration.fanSensor != "it8689:fan1" {
		t.Fatalf("unexpected configuration: %+v", configuration)
	}

	for _, arguments := range [][]string{{"--fan-sensor", ":fan1"}, {"--once"}, {"extra"}} {
		if _, err := parseDoctorConfig(arguments, &bytes.Buffer{}); err == nil {
			t.Errorf("parseDoctorConfig(%v) succeeded", arguments)
		}
	}
	if _, err := parseDoctorConfig([]string{"--help"}, &bytes.Buffer{}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseDoctorConfig(--help) error = %v", err)
	}
}

func TestCheckServiceStates(t *testing.T) {
	tests := []struct {
		name     string
		output   string
		err      error
		severity checkSeverity
		detail   string
	}{
		{name: "healthy", output: systemctlProperties("loaded", "enabled", "active", "running", "0"), severity: checkPass, detail: "active/running"},
		{name: "healthy properties with command error", output: systemctlProperties("loaded", "enabled", "active", "running", "0"), err: errors.New("context canceled"), severity: checkWarn, detail: "query-error=context canceled"},
		{name: "inactive", output: systemctlProperties("loaded", "enabled", "inactive", "dead", "0"), severity: checkFail, detail: "inactive/dead"},
		{name: "failed", output: systemctlProperties("loaded", "enabled", "failed", "failed", "1"), severity: checkFail, detail: "failed/failed"},
		{name: "disabled", output: systemctlProperties("loaded", "disabled", "active", "running", "0"), severity: checkWarn, detail: "unit-file=disabled"},
		{name: "missing", output: systemctlProperties("not-found", "", "inactive", "dead", "0"), err: errors.New("exit status 4"), severity: checkWarn, detail: "not installed"},
		{name: "unavailable", output: "Failed to connect to bus: No medium found\n", err: errors.New("exit status 1"), severity: checkWarn, detail: "scope unavailable"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			check := checkService(context.Background(), "user", []string{"--user"}, func(_ context.Context, arguments ...string) ([]byte, error) {
				want := "--user show aw5d.service --property=LoadState --property=UnitFileState --property=ActiveState --property=SubState --property=ExecMainStatus"
				if strings.Join(arguments, " ") != want {
					t.Fatalf("arguments = %v, want %q", arguments, want)
				}
				return []byte(test.output), test.err
			})
			if check.severity != test.severity || !strings.Contains(check.detail, test.detail) {
				t.Fatalf("check = %+v, want severity %s containing %q", check, test.severity, test.detail)
			}
		})
	}

	check := checkService(context.Background(), "system", nil, func(_ context.Context, arguments ...string) ([]byte, error) {
		want := "show aw5d.service --property=LoadState --property=UnitFileState --property=ActiveState --property=SubState --property=ExecMainStatus"
		if strings.Join(arguments, " ") != want {
			t.Fatalf("system arguments = %v, want %q", arguments, want)
		}
		return []byte(systemctlProperties("loaded", "enabled", "active", "running", "0")), nil
	})
	if check.severity != checkPass {
		t.Fatalf("system check = %+v", check)
	}
}

func TestRunDoctorHealthyWithOptionalWarnings(t *testing.T) {
	source := &fakeDiagnosticTelemetry{&fakeTelemetry{temperature: 46, loads: []int{0, 23}, clockMHz: 2468, fanRPM: 1450}}
	var waited time.Duration
	deps := doctorDeps{
		telemetry: source,
		discover: func(requested string) (string, error) {
			if requested != "/dev/hidraw8" {
				t.Fatalf("requested device = %q", requested)
			}
			return "/dev/hidraw8", nil
		},
		open: func(path string) error {
			if path != "/dev/hidraw8" {
				t.Fatalf("opened device = %q", path)
			}
			return nil
		},
		wait: func(_ context.Context, delay time.Duration) error {
			waited = delay
			return nil
		},
		systemctl: healthyUserMissingSystem,
	}
	var output bytes.Buffer
	if code := runDoctor(context.Background(), doctorConfig{device: "/dev/hidraw8"}, &output, deps); code != 0 {
		t.Fatalf("runDoctor() = %d, output:\n%s", code, output.String())
	}
	if waited != 250*time.Millisecond || source.loadCalls != 2 {
		t.Fatalf("load sampling waited %s with %d calls", waited, source.loadCalls)
	}
	wantInOrder := []string{
		"PASS service (user):",
		"WARN service (system):",
		"PASS device:",
		"PASS device access:",
		"PASS temperature:",
		"PASS load:",
		"PASS clock:",
		"PASS fan:",
		"Summary: 7 passed, 1 warnings, 0 failed",
	}
	position := 0
	for _, text := range wantInOrder {
		index := strings.Index(output.String()[position:], text)
		if index < 0 {
			t.Fatalf("output missing %q in order:\n%s", text, output.String())
		}
		position += index + len(text)
	}
	for _, detail := range []string{"46 C from coretemp:temp2", "23% from /proc/stat", "2468 MHz average from cpufreq/scaling_cur_freq", "1450 RPM from it8689:fan2", "no Feature report sent"} {
		if !strings.Contains(output.String(), detail) {
			t.Fatalf("output missing %q:\n%s", detail, output.String())
		}
	}
}

func TestRunDoctorRequiredTelemetryFailures(t *testing.T) {
	tests := []struct {
		name   string
		source *fakeTelemetry
		check  string
	}{
		{name: "temperature", source: &fakeTelemetry{temperatureErr: errors.New("missing temperature"), loads: []int{0, 10}, clockMHz: 2000, fanRPM: 1000}, check: "FAIL temperature:"},
		{name: "load", source: &fakeTelemetry{temperature: 40, loadErr: errors.New("missing stat"), clockMHz: 2000, fanRPM: 1000}, check: "FAIL load:"},
		{name: "clock", source: &fakeTelemetry{temperature: 40, loads: []int{0, 10}, clockErr: errors.New("missing clock"), fanRPM: 1000}, check: "FAIL clock:"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			deps := healthyDoctorDeps(test.source)
			var output bytes.Buffer
			if code := runDoctor(context.Background(), doctorConfig{}, &output, deps); code != 1 {
				t.Fatalf("runDoctor() = %d, output:\n%s", code, output.String())
			}
			if !strings.Contains(output.String(), test.check) {
				t.Fatalf("output missing %q:\n%s", test.check, output.String())
			}
		})
	}
}

func TestRunDoctorFanFailureSeverity(t *testing.T) {
	for _, test := range []struct {
		name       string
		selector   string
		wantCode   int
		wantPrefix string
	}{
		{name: "default", wantCode: 0, wantPrefix: "WARN fan:"},
		{name: "explicit", selector: "it8689:fan1", wantCode: 1, wantPrefix: "FAIL fan:"},
	} {
		t.Run(test.name, func(t *testing.T) {
			deps := healthyDoctorDeps(&fakeTelemetry{temperature: 40, loads: []int{0, 10}, clockMHz: 2000, fanErr: errors.New("no tachometer")})
			var output bytes.Buffer
			code := runDoctor(context.Background(), doctorConfig{fanSensor: test.selector}, &output, deps)
			if code != test.wantCode || !strings.Contains(output.String(), test.wantPrefix) {
				t.Fatalf("code/output = %d/%q, want %d containing %q", code, output.String(), test.wantCode, test.wantPrefix)
			}
		})
	}
}

func TestRunDoctorDeviceFailures(t *testing.T) {
	for _, test := range []struct {
		name     string
		discover func(string) (string, error)
		open     func(string) error
		want     string
	}{
		{name: "not found", discover: func(string) (string, error) { return "", errDeviceNotFound }, open: func(string) error { t.Fatal("open called"); return nil }, want: "FAIL device:"},
		{name: "permission", discover: func(string) (string, error) { return "/dev/hidraw8", nil }, open: func(string) error { return errors.New("permission denied") }, want: "FAIL device access:"},
	} {
		t.Run(test.name, func(t *testing.T) {
			deps := healthyDoctorDeps(&fakeTelemetry{temperature: 40, loads: []int{0, 10}, clockMHz: 2000, fanRPM: 1000})
			deps.discover = test.discover
			deps.open = test.open
			var output bytes.Buffer
			if code := runDoctor(context.Background(), doctorConfig{}, &output, deps); code != 1 || !strings.Contains(output.String(), test.want) {
				t.Fatalf("code/output = %d/%q", code, output.String())
			}
		})
	}
}

func TestRunDispatchesDoctorUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"doctor", "--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stderr.String(), "Usage: aw5d doctor") {
		t.Fatalf("run(doctor --help) = %d, stdout/stderr = %q/%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run(context.Background(), []string{"doctor", "--once"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "flag provided but not defined") {
		t.Fatalf("run(doctor --once) = %d, stdout/stderr = %q/%q", code, stdout.String(), stderr.String())
	}
}

func healthyDoctorDeps(source telemetry) doctorDeps {
	return doctorDeps{
		telemetry: source,
		discover:  func(string) (string, error) { return "/dev/hidraw8", nil },
		open:      func(string) error { return nil },
		wait:      func(context.Context, time.Duration) error { return nil },
		systemctl: func(context.Context, ...string) ([]byte, error) {
			return []byte(systemctlProperties("loaded", "enabled", "active", "running", "0")), nil
		},
	}
}

func healthyUserMissingSystem(_ context.Context, arguments ...string) ([]byte, error) {
	if len(arguments) != 0 && arguments[0] == "--user" {
		return []byte(systemctlProperties("loaded", "enabled", "active", "running", "0")), nil
	}
	return []byte(systemctlProperties("not-found", "", "inactive", "dead", "0")), errors.New("exit status 4")
}

func systemctlProperties(load, unitFile, active, sub, status string) string {
	return fmt.Sprintf("LoadState=%s\nUnitFileState=%s\nActiveState=%s\nSubState=%s\nExecMainStatus=%s\n", load, unitFile, active, sub, status)
}
