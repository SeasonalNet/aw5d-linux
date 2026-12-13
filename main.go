package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

type optionalInt struct {
	value int
	set   bool
}

func (value *optionalInt) String() string {
	if value == nil || !value.set {
		return ""
	}
	return strconv.Itoa(value.value)
}

func (value *optionalInt) Set(text string) error {
	parsed, err := strconv.Atoi(text)
	if err != nil {
		return err
	}
	value.value = parsed
	value.set = true
	return nil
}

func (value *optionalInt) pointer() *int {
	if !value.set {
		return nil
	}
	result := value.value
	return &result
}

type config struct {
	once         bool
	version      bool
	device       string
	reportLength int
	interval     time.Duration
	temperature  *int
	load         *int
	clockMHz     *int
	logLevel     logLevel
}

func parseConfig(arguments []string, output io.Writer) (config, error) {
	flags := flag.NewFlagSet("aw5d", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.Usage = func() {
		fmt.Fprintln(output, "Usage: aw5d [options]")
		fmt.Fprintln(output, "Linux userspace telemetry service for the AW5D Levelplay display (3402:0406).")
		flags.PrintDefaults()
	}

	var result config
	var intervalSeconds float64
	var temperature optionalInt
	var load optionalInt
	var clockMHz optionalInt
	var levelText string
	flags.BoolVar(&result.once, "once", false, "send one five-page cycle and exit")
	flags.BoolVar(&result.version, "version", false, "print build provenance and exit")
	flags.StringVar(&result.device, "device", "", "specific hidraw node; its descriptor is still validated")
	flags.IntVar(&result.reportLength, "report-length", defaultReportLength, "HID feature buffer length (64 or 65)")
	flags.Float64Var(&intervalSeconds, "interval", defaultCycle.Seconds(), "cycle period in seconds")
	flags.Var(&temperature, "temperature", "override CPU temperature")
	flags.Var(&load, "load", "override CPU load percentage")
	flags.Var(&clockMHz, "clock-mhz", "override CPU clock")
	flags.StringVar(&levelText, "log-level", "info", "debug, info, warning, or error")

	if err := flags.Parse(arguments); err != nil {
		return config{}, err
	}
	if flags.NArg() != 0 {
		return config{}, fmt.Errorf("unexpected positional arguments: %v", flags.Args())
	}
	if result.reportLength != 64 && result.reportLength != 65 {
		return config{}, errors.New("--report-length must be 64 or 65")
	}
	maxSeconds := float64(math.MaxInt64) / float64(time.Second)
	if math.IsNaN(intervalSeconds) || math.IsInf(intervalSeconds, 0) || intervalSeconds < 0.1 || intervalSeconds >= maxSeconds {
		return config{}, errors.New("--interval must be finite, at least 0.1 seconds, and fit in a duration")
	}
	interval := time.Duration(intervalSeconds * float64(time.Second))
	if interval <= 0 {
		return config{}, errors.New("--interval must be finite, at least 0.1 seconds, and fit in a duration")
	}
	level, err := parseLogLevel(levelText)
	if err != nil {
		return config{}, err
	}
	result.interval = interval
	result.temperature = temperature.pointer()
	result.load = load.pointer()
	result.clockMHz = clockMHz.pointer()
	result.logLevel = level
	return result, nil
}

func run(ctx context.Context, arguments []string, stdout, stderr io.Writer) int {
	configuration, err := parseConfig(arguments, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "ERROR: %v\n", err)
		return 2
	}
	if configuration.version {
		fmt.Fprintln(stdout, buildStamp())
		return 0
	}
	logger := newLogger(stderr, configuration.logLevel)
	service := newService(
		newCPUTelemetry(),
		configuration.reportLength,
		configuration.interval,
		configuration.device,
		overrides{
			temperature: configuration.temperature,
			load:        configuration.load,
			clockMHz:    configuration.clockMHz,
		},
		logger,
	)
	if configuration.once {
		err = service.RunOnce(ctx)
	} else {
		err = service.Run(ctx)
	}
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		logger.Errorf("%v", err)
		return 1
	}
	return 0
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
