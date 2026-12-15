package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

type doctorConfig struct {
	device    string
	fanSensor string
}

type checkSeverity string

const (
	checkPass checkSeverity = "PASS"
	checkWarn checkSeverity = "WARN"
	checkFail checkSeverity = "FAIL"
)

type doctorCheck struct {
	severity checkSeverity
	name     string
	detail   string
}

type doctorDeps struct {
	telemetry telemetry
	discover  func(string) (string, error)
	open      func(string) error
	wait      waitFunc
	systemctl func(context.Context, ...string) ([]byte, error)
}

type diagnosticTelemetry interface {
	telemetry
	temperatureWithSource() (int, string, error)
	clockMHzWithSource() (int, string, error)
	fanRPMWithSource(string) (int, string, error)
}

func parseDoctorConfig(arguments []string, output io.Writer) (doctorConfig, error) {
	flags := flag.NewFlagSet("aw5d doctor", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.Usage = func() {
		fmt.Fprintln(output, "Usage: aw5d doctor [--device PATH] [--fan-sensor CHIP[:fanN]]")
		fmt.Fprintln(output, "Diagnose the AW5D service, device access, and Linux telemetry without changing anything.")
		flags.PrintDefaults()
	}

	var result doctorConfig
	flags.StringVar(&result.device, "device", "", "specific hidraw node; its descriptor is still validated")
	flags.StringVar(&result.fanSensor, "fan-sensor", "", "fan tachometer source as CHIP or CHIP:fanN (default: highest available)")
	if err := flags.Parse(arguments); err != nil {
		return doctorConfig{}, err
	}
	if flags.NArg() != 0 {
		return doctorConfig{}, fmt.Errorf("unexpected positional arguments: %v", flags.Args())
	}
	if _, _, err := parseFanSelector(result.fanSensor); err != nil {
		return doctorConfig{}, fmt.Errorf("--fan-sensor: %w", err)
	}
	return result, nil
}

func defaultDoctorDeps() doctorDeps {
	return doctorDeps{
		telemetry: newCPUTelemetry(),
		discover:  discoverDefault,
		open:      checkHIDAccess,
		wait:      waitContext,
		systemctl: func(ctx context.Context, arguments ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "systemctl", arguments...).CombinedOutput()
		},
	}
}

func runDoctorCommand(ctx context.Context, arguments []string, stdout, stderr io.Writer) int {
	configuration, err := parseDoctorConfig(arguments, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "ERROR: %v\n", err)
		return 2
	}
	return runDoctor(ctx, configuration, stdout, defaultDoctorDeps())
}

func runDoctor(ctx context.Context, configuration doctorConfig, output io.Writer, deps doctorDeps) int {
	fmt.Fprintln(output, "AW5D doctor")
	fmt.Fprintln(output, buildStamp())
	fmt.Fprintln(output)

	checks := []doctorCheck{
		checkService(ctx, "user", []string{"--user"}, deps.systemctl),
		checkService(ctx, "system", nil, deps.systemctl),
	}

	path, err := deps.discover(configuration.device)
	if err != nil {
		checks = append(checks,
			doctorCheck{checkFail, "device", oneLine(err.Error())},
			doctorCheck{checkFail, "device access", "not checked because device discovery failed"},
		)
	} else {
		checks = append(checks, doctorCheck{checkPass, "device", path + " matches 3402:0406 FF01/01 Feature-7"})
		if err := deps.open(path); err != nil {
			checks = append(checks, doctorCheck{checkFail, "device access", oneLine(err.Error())})
		} else {
			checks = append(checks, doctorCheck{checkPass, "device access", "read/write open succeeded; no Feature report sent"})
		}
	}

	sourceTelemetry, reportsSources := deps.telemetry.(diagnosticTelemetry)
	if reportsSources {
		value, source, err := sourceTelemetry.temperatureWithSource()
		if err != nil {
			checks = append(checks, doctorCheck{checkFail, "temperature", oneLine(err.Error())})
		} else {
			checks = append(checks, doctorCheck{checkPass, "temperature", fmt.Sprintf("%d C from %s", value, source)})
		}
	} else if value, err := deps.telemetry.Temperature(); err != nil {
		checks = append(checks, doctorCheck{checkFail, "temperature", oneLine(err.Error())})
	} else {
		checks = append(checks, doctorCheck{checkPass, "temperature", fmt.Sprintf("%d C from hwmon", value)})
	}

	load, loadErr := deps.telemetry.Load()
	if loadErr == nil {
		if err := deps.wait(ctx, 250*time.Millisecond); err != nil {
			loadErr = err
		} else {
			load, loadErr = deps.telemetry.Load()
		}
	}
	if loadErr != nil {
		checks = append(checks, doctorCheck{checkFail, "load", oneLine(loadErr.Error())})
	} else {
		checks = append(checks, doctorCheck{checkPass, "load", fmt.Sprintf("%d%% from /proc/stat", load)})
	}

	if reportsSources {
		value, source, err := sourceTelemetry.clockMHzWithSource()
		if err != nil {
			checks = append(checks, doctorCheck{checkFail, "clock", oneLine(err.Error())})
		} else {
			checks = append(checks, doctorCheck{checkPass, "clock", fmt.Sprintf("%d MHz average from %s", value, source)})
		}
	} else if value, err := deps.telemetry.ClockMHz(); err != nil {
		checks = append(checks, doctorCheck{checkFail, "clock", oneLine(err.Error())})
	} else {
		checks = append(checks, doctorCheck{checkPass, "clock", fmt.Sprintf("%d MHz average", value)})
	}

	fanRPM := 0
	fanSource := ""
	var fanErr error
	if reportsSources {
		fanRPM, fanSource, fanErr = sourceTelemetry.fanRPMWithSource(configuration.fanSensor)
	} else {
		fanRPM, fanErr = deps.telemetry.FanRPM(configuration.fanSensor)
	}
	if fanErr != nil {
		severity := checkWarn
		if configuration.fanSensor != "" {
			severity = checkFail
		}
		checks = append(checks, doctorCheck{severity, "fan", oneLine(fanErr.Error())})
	} else {
		detail := fmt.Sprintf("%d RPM", fanRPM)
		if fanSource != "" {
			detail += " from " + fanSource
		} else if configuration.fanSensor != "" {
			detail += " from " + configuration.fanSensor
		} else {
			detail += " (highest available hwmon tachometer)"
		}
		checks = append(checks, doctorCheck{checkPass, "fan", detail})
	}

	counts := map[checkSeverity]int{}
	for _, check := range checks {
		counts[check.severity]++
		fmt.Fprintf(output, "%-4s %-14s %s\n", check.severity, check.name+":", check.detail)
	}
	fmt.Fprintf(output, "\nSummary: %d passed, %d warnings, %d failed\n", counts[checkPass], counts[checkWarn], counts[checkFail])
	if counts[checkFail] != 0 {
		return 1
	}
	return 0
}

func checkService(ctx context.Context, scope string, prefix []string, run func(context.Context, ...string) ([]byte, error)) doctorCheck {
	arguments := append(append([]string{}, prefix...), "show", "aw5d.service",
		"--property=LoadState", "--property=UnitFileState", "--property=ActiveState",
		"--property=SubState", "--property=ExecMainStatus")
	output, commandErr := run(ctx, arguments...)
	properties := parseSystemctlProperties(string(output))
	name := "service (" + scope + ")"

	if properties["LoadState"] == "not-found" {
		return doctorCheck{checkWarn, name, "unit not installed"}
	}
	if properties["LoadState"] == "" {
		detail := "systemctl scope unavailable"
		if len(output) != 0 {
			detail += ": " + oneLine(string(output))
		} else if commandErr != nil {
			detail += ": " + oneLine(commandErr.Error())
		}
		return doctorCheck{checkWarn, name, detail}
	}

	detail := fmt.Sprintf("load=%s unit-file=%s active=%s/%s exec-status=%s",
		properties["LoadState"], properties["UnitFileState"], properties["ActiveState"],
		properties["SubState"], properties["ExecMainStatus"])
	if commandErr != nil {
		return doctorCheck{checkWarn, name, detail + " query-error=" + oneLine(commandErr.Error())}
	}
	if properties["LoadState"] != "loaded" || properties["ActiveState"] != "active" || properties["SubState"] != "running" || properties["ExecMainStatus"] != "0" {
		return doctorCheck{checkFail, name, detail}
	}
	if properties["UnitFileState"] != "enabled" {
		return doctorCheck{checkWarn, name, detail}
	}
	return doctorCheck{checkPass, name, detail}
}

func parseSystemctlProperties(output string) map[string]string {
	properties := make(map[string]string)
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			properties[key] = value
		}
	}
	return properties
}

func oneLine(text string) string {
	fields := strings.Fields(text)
	return strings.Join(fields, " ")
}
