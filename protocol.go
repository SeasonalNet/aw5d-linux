package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	defaultReportLength = 64
	defaultCycle        = 1050 * time.Millisecond
	interFrameDelay     = 15 * time.Millisecond

	defaultFanIconState    = 1
	defaultFanIconProbeMax = 4
	maxFanIconValue        = 255
)

type transport interface {
	SetFeature([]byte) error
	Close() error
}

type waitFunc func(context.Context, time.Duration) error

func waitContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func notches(value, minimum, maximum, count int) int {
	if value <= 0 || maximum <= minimum {
		return 0
	}
	scaled := float64(value-minimum) / float64(maximum-minimum) * float64(count)
	rounded := int(math.RoundToEven(scaled))
	return max(1, min(count, rounded))
}

func writeDigits(frame []byte, start, value, digits int) {
	value = max(0, min(intPow10(digits)-1, value))
	for index := start + digits - 1; index >= start; index-- {
		frame[index] = byte(value % 10)
		value /= 10
	}
}

func intPow10(power int) int {
	result := 1
	for range power {
		result *= 10
	}
	return result
}

// fanIconForRPM maps fan RPM to the display's six effective glyph states.
// State 0 means stopped, states 1-4 animate progressively faster, and state 5
// is the saturated maximum-speed indication. The evenly spaced 600 RPM bands
// are our display mapping, not an OEM control curve.
func fanIconForRPM(rpm int) int {
	switch {
	case rpm <= 0:
		return 0
	case rpm < 600:
		return 1
	case rpm < 1200:
		return 2
	case rpm < 1800:
		return 3
	case rpm < 2400:
		return 4
	default:
		return 5
	}
}

func validateFanIconState(state int) error {
	if state < 0 || state > maxFanIconValue {
		return fmt.Errorf("fan icon state must be between 0 and %d", maxFanIconValue)
	}
	return nil
}

func validateFanIconProbeMax(maxState int) error {
	if maxState < 0 || maxState > maxFanIconValue {
		return fmt.Errorf("fan icon probe maximum must be between 0 and %d", maxFanIconValue)
	}
	return nil
}

func buildCycle(tempC, loadPct, clockMHz, reportLength int) ([][]byte, error) {
	return buildCycleWithFanIconState(tempC, loadPct, clockMHz, reportLength, defaultFanIconState)
}

func buildCycleWithFanIconState(tempC, loadPct, clockMHz, reportLength, fanIconState int) ([][]byte, error) {
	if reportLength != 64 && reportLength != 65 {
		return nil, errors.New("report length must be 64 or 65 bytes")
	}
	if err := validateFanIconState(fanIconState); err != nil {
		return nil, err
	}
	frames := make([][]byte, 5)
	for page := range frames {
		frames[page] = make([]byte, reportLength)
		frames[page][0] = reportID
		frames[page][1] = byte(page)
	}

	writeDigits(frames[0], 3, tempC, 2)
	frames[0][5] = byte(max(0, min(99, loadPct))/10) << 4
	frames[0][7] = byte(notches(tempC, 20, 90, 12))

	writeDigits(frames[1], 3, loadPct, 2)
	frames[1][6] = byte(notches(loadPct, 0, 100, 6))
	frames[1][7] = 0x01

	frames[2][3] = 0x02
	frames[2][4] = 0x04

	writeDigits(frames[3], 2, clockMHz, 4)
	frames[3][6] = byte(notches(clockMHz, 800, 5000, 9))

	frames[4][3] = 0x09
	frames[4][4] = 0x09
	frames[4][6] = byte(fanIconState)
	return frames, nil
}

func hidIOWR(number, length int) uintptr {
	return uintptr(0xc0000000 | ((length & 0x3fff) << 16) | (0x48 << 8) | number)
}

func writeCycle(ctx context.Context, target transport, frames [][]byte, wait waitFunc) error {
	if len(frames) != 5 {
		return errors.New("an AW5D cycle must contain five pages")
	}
	if wait == nil {
		wait = waitContext
	}
	for index, frame := range frames {
		if err := target.SetFeature(frame); err != nil {
			return fmt.Errorf("write page %d: %w", index, err)
		}
		if index != len(frames)-1 {
			if err := wait(ctx, interFrameDelay); err != nil {
				return err
			}
		}
	}
	return nil
}
