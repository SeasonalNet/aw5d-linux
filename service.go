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
}

type reading struct {
	temperature int
	load        int
	clockMHz    int
}

type service struct {
	telemetry     telemetry
	reportLength  int
	cycle         time.Duration
	requested     string
	overrides     overrides
	discover      func(string) (string, error)
	openTransport func(string, int) (transport, error)
	wait          waitFunc
	logger        *appLogger
	transport     transport
}

func newService(source telemetry, reportLength int, cycle time.Duration, requested string, values overrides, logger *appLogger) *service {
	return &service{
		telemetry:     source,
		reportLength:  reportLength,
		cycle:         cycle,
		requested:     requested,
		overrides:     values,
		discover:      discoverDefault,
		openTransport: openHIDFeatureTransport,
		wait:          waitContext,
		logger:        logger,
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
	return result, nil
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

func (service *service) RunOnce(ctx context.Context) (err error) {
	if service.overrides.load == nil {
		if _, err := service.telemetry.Load(); err != nil {
			return err
		}
		if err := service.wait(ctx, 250*time.Millisecond); err != nil {
			return err
		}
	}
	current, err := service.read()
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
	frames, err := buildCycle(current.temperature, current.load, current.clockMHz, service.reportLength)
	if err != nil {
		return err
	}
	if err := writeCycle(ctx, service.transport, frames, service.wait); err != nil {
		return err
	}
	service.logger.Infof("sent temperature=%dC load=%d%% clock=%dMHz", current.temperature, current.load, current.clockMHz)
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
			frames, buildErr := buildCycle(current.temperature, current.load, current.clockMHz, service.reportLength)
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
				service.logger.Debugf("temperature=%dC load=%d%% clock=%dMHz", current.temperature, current.load, current.clockMHz)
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
