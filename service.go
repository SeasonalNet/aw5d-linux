package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type overrides struct {
	temperature *int
	load        *int
	clockMHz    *int
	fanRPM      *int
	fanSensor   string
}

type reading struct {
	temperature int
	load        int
	clockMHz    int
	fanRPM      int
	fanRPMErr   error
}

type service struct {
	telemetry       telemetry
	reportLength    int
	cycle           time.Duration
	requested       string
	overrides       overrides
	fanIconState    int
	fanIconProbeMax int
	fanIconFixed    bool
	discover        func(string) (string, error)
	openTransport   func(string, int) (transport, error)
	wait            waitFunc
	logger          *appLogger
	transport       transport
}

func newService(source telemetry, reportLength int, cycle time.Duration, requested string, values overrides, logger *appLogger) *service {
	return &service{
		telemetry:       source,
		reportLength:    reportLength,
		cycle:           cycle,
		requested:       requested,
		overrides:       values,
		fanIconState:    defaultFanIconState,
		fanIconProbeMax: defaultFanIconProbeMax,
		discover:        discoverDefault,
		openTransport:   openHIDFeatureTransport,
		wait:            waitContext,
		logger:          logger,
	}
}

func (service *service) read() (reading, error) {
	var result reading
	var err error
	if service.overrides.temperature != nil {
		result.temperature = *service.overrides.temperature
	} else if result.temperature, err = service.telemetry.Temperature(); err != nil {
		return reading{}, err
	}
	if service.overrides.load != nil {
		result.load = *service.overrides.load
	} else if result.load, err = service.telemetry.Load(); err != nil {
		return reading{}, err
	}
	if service.overrides.clockMHz != nil {
		result.clockMHz = *service.overrides.clockMHz
	} else if result.clockMHz, err = service.telemetry.ClockMHz(); err != nil {
		return reading{}, err
	}
	if !service.fanIconFixed {
		if service.overrides.fanRPM != nil {
			result.fanRPM = *service.overrides.fanRPM
		} else if result.fanRPM, result.fanRPMErr = service.telemetry.FanRPM(service.overrides.fanSensor); result.fanRPMErr != nil {
			result.fanRPM = 0
			service.logger.Warningf("fan telemetry unavailable: %v; using fan-icon-state=0", result.fanRPMErr)
		}
	}
	return result, nil
}

// fanIconStateForCycle returns the Page 4 byte 6 value for a cycle. By
// default it derives the state from the fan RPM reading; with --fan-icon-fixed
// it uses the configured fixed state instead.
func (service *service) fanIconStateForCycle(current reading) int {
	if service.fanIconFixed {
		return service.fanIconState
	}
	return fanIconForRPM(current.fanRPM)
}

func (service *service) connect() error {
	path, err := service.discover(service.requested)
	if err != nil {
		return err
	}
	target, err := service.openTransport(path, service.reportLength)
	if err != nil {
		return err
	}
	service.transport = target
	service.logger.Infof("connected to %s using %d-byte feature reports", path, service.reportLength)
	return nil
}

func (service *service) disconnect() error {
	if service.transport == nil {
		return nil
	}
	err := service.transport.Close()
	service.transport = nil
	return err
}

func (service *service) readForCycle(ctx context.Context) (reading, error) {
	if service.overrides.load == nil {
		if _, err := service.telemetry.Load(); err != nil {
			return reading{}, err
		}
		if err := service.wait(ctx, 250*time.Millisecond); err != nil {
			return reading{}, err
		}
	}
	return service.read()
}

func (service *service) RunOnce(ctx context.Context) (err error) {
	current, err := service.readForCycle(ctx)
	if err != nil {
		return err
	}
	if err := service.connect(); err != nil {
		return err
	}
	defer func() {
		if closeErr := service.disconnect(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	state := service.fanIconStateForCycle(current)
	frames, err := buildCycleWithFanIconState(current.temperature, current.load, current.clockMHz, service.reportLength, state)
	if err != nil {
		return err
	}
	if err := writeCycle(ctx, service.transport, frames, service.wait); err != nil {
		return err
	}
	if service.fanIconFixed {
		service.logger.Infof("sent temperature=%dC load=%d%% clock=%dMHz fan-icon-state=%d", current.temperature, current.load, current.clockMHz, state)
	} else if current.fanRPMErr != nil {
		service.logger.Infof("sent temperature=%dC load=%d%% clock=%dMHz fan=unknown fan-icon-state=%d", current.temperature, current.load, current.clockMHz, state)
	} else {
		service.logger.Infof("sent temperature=%dC load=%d%% clock=%dMHz fan=%drpm fan-icon-state=%d", current.temperature, current.load, current.clockMHz, current.fanRPM, state)
	}
	return nil
}

func (service *service) ProbeFanIcon(ctx context.Context) (err error) {
	current, err := service.readForCycle(ctx)
	if err != nil {
		return err
	}
	if err := service.connect(); err != nil {
		return err
	}
	defer func() {
		if closeErr := service.disconnect(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()

	for state := 0; state <= service.fanIconProbeMax; state++ {
		frames, err := buildCycleWithFanIconState(current.temperature, current.load, current.clockMHz, service.reportLength, state)
		if err != nil {
			return err
		}
		if err := writeCycle(ctx, service.transport, frames, service.wait); err != nil {
			return err
		}
		service.logger.Infof("fan icon probe state=%d/%d temperature=%dC load=%d%% clock=%dMHz", state, service.fanIconProbeMax, current.temperature, current.load, current.clockMHz)
		if state != service.fanIconProbeMax {
			if err := service.wait(ctx, service.cycle); err != nil {
				return err
			}
		}
	}
	return nil
}

func (service *service) Run(ctx context.Context) error {
	defer service.disconnect()
	retry := time.Second
	for {
		if ctx.Err() != nil {
			return nil
		}
		cycleStarted := time.Now()
		if service.transport == nil {
			if err := service.connect(); err != nil {
				service.logger.Warningf("device unavailable: %v; retrying in %s", err, retry)
				if err := service.wait(ctx, retry); err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return nil
					}
					return err
				}
				retry = min(30*time.Second, retry*2)
				continue
			}
		}

		current, err := service.read()
		if err != nil {
			service.logger.Warningf("telemetry unavailable: %v", err)
		} else {
			state := service.fanIconStateForCycle(current)
			frames, buildErr := buildCycleWithFanIconState(current.temperature, current.load, current.clockMHz, service.reportLength, state)
			if buildErr != nil {
				service.logger.Warningf("telemetry unavailable: %v", buildErr)
			} else if writeErr := writeCycle(ctx, service.transport, frames, service.wait); writeErr != nil {
				if errors.Is(writeErr, context.Canceled) || errors.Is(writeErr, context.DeadlineExceeded) {
					return nil
				}
				service.logger.Warningf("AW5D write failed: %v", writeErr)
				if closeErr := service.disconnect(); closeErr != nil {
					service.logger.Warningf("AW5D close failed: %v", closeErr)
				}
				if err := service.wait(ctx, retry); err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return nil
					}
					return err
				}
				retry = min(30*time.Second, retry*2)
				continue
			} else {
				retry = time.Second
				if service.fanIconFixed {
					service.logger.Debugf("temperature=%dC load=%d%% clock=%dMHz", current.temperature, current.load, current.clockMHz)
				} else if current.fanRPMErr != nil {
					service.logger.Debugf("temperature=%dC load=%d%% clock=%dMHz fan=unknown fan-icon-state=%d", current.temperature, current.load, current.clockMHz, state)
				} else {
					service.logger.Debugf("temperature=%dC load=%d%% clock=%dMHz fan=%drpm fan-icon-state=%d", current.temperature, current.load, current.clockMHz, current.fanRPM, state)
				}
			}
		}

		remaining := service.cycle - time.Since(cycleStarted)
		if remaining > 0 {
			if err := service.wait(ctx, remaining); err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return nil
				}
				return fmt.Errorf("wait for next cycle: %w", err)
			}
		}
	}
}
