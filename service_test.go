package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"testing"
	"time"
)

type fakeTelemetry struct {
	temperature      int
	temperatureErr   error
	loads            []int
	loadErr          error
	clockMHz         int
	clockErr         error
	temperatureCalls int
	loadCalls        int
	clockCalls       int
}

func (source *fakeTelemetry) Temperature() (int, error) {
	source.temperatureCalls++
	return source.temperature, source.temperatureErr
}

func (source *fakeTelemetry) Load() (int, error) {
	source.loadCalls++
	if source.loadErr != nil {
		return 0, source.loadErr
	}
	if len(source.loads) == 0 {
		return 0, nil
	}
	index := min(source.loadCalls-1, len(source.loads)-1)
	return source.loads[index], nil
}

func (source *fakeTelemetry) ClockMHz() (int, error) {
	source.clockCalls++
	return source.clockMHz, source.clockErr
}

func TestServiceRunOncePrimesLoadAndWritesCycle(t *testing.T) {
	source := &fakeTelemetry{temperature: 46, loads: []int{0, 46}, clockMHz: 2468}
	target := &fakeTransport{}
	service := newService(source, 64, defaultCycle, "", overrides{}, newLogger(io.Discard, levelDebug))
	service.discover = func(string) (string, error) { return "/dev/hidraw8", nil }
	service.openTransport = func(string, int) (transport, error) { return target, nil }
	var waits []time.Duration
	service.wait = func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		return nil
	}

	if err := service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if source.loadCalls != 2 {
		t.Fatalf("Load() calls = %d, want 2", source.loadCalls)
	}
	wantWaits := []time.Duration{250 * time.Millisecond, interFrameDelay, interFrameDelay, interFrameDelay, interFrameDelay}
	if !reflect.DeepEqual(waits, wantWaits) {
		t.Fatalf("waits = %v, want %v", waits, wantWaits)
	}
	if len(target.reports) != 5 || target.closeCalls != 1 {
		t.Fatalf("reports/close calls = %d/%d, want 5/1", len(target.reports), target.closeCalls)
	}
	if got := target.reports[0][:8]; !bytes.Equal(got, []byte{0x07, 0, 0, 4, 6, 0x40, 0, 4}) {
		t.Fatalf("first report prefix = %x", got)
	}
}

func TestServiceExplicitZeroOverridesSkipTelemetry(t *testing.T) {
	zero := 0
	source := &fakeTelemetry{temperatureErr: errors.New("unexpected"), loadErr: errors.New("unexpected"), clockErr: errors.New("unexpected")}
	target := &fakeTransport{}
	service := newService(source, 64, defaultCycle, "", overrides{temperature: &zero, load: &zero, clockMHz: &zero}, newLogger(io.Discard, levelDebug))
	service.discover = func(string) (string, error) { return "/dev/hidraw8", nil }
	service.openTransport = func(string, int) (transport, error) { return target, nil }
	service.wait = func(context.Context, time.Duration) error { return nil }

	if err := service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if source.temperatureCalls != 0 || source.loadCalls != 0 || source.clockCalls != 0 {
		t.Fatalf("telemetry calls = %d/%d/%d, want 0/0/0", source.temperatureCalls, source.loadCalls, source.clockCalls)
	}
}

func TestServiceDeviceBackoffIsBoundedAndCancelable(t *testing.T) {
	service := newService(&fakeTelemetry{}, 64, defaultCycle, "", overrides{}, newLogger(io.Discard, levelDebug))
	service.discover = func(string) (string, error) { return "", errors.New("not found") }
	ctx, cancel := context.WithCancel(context.Background())
	var waits []time.Duration
	service.wait = func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		if len(waits) == 7 {
			cancel()
			return context.Canceled
		}
		return nil
	}

	if err := service.Run(ctx); err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	if !reflect.DeepEqual(waits, want) {
		t.Fatalf("backoff = %v, want %v", waits, want)
	}
}

func TestServiceWriteFailureClosesAndRediscoversDevice(t *testing.T) {
	source := &fakeTelemetry{temperature: 46, loads: []int{46}, clockMHz: 2468}
	first := &fakeTransport{failAt: 2}
	second := &fakeTransport{}
	service := newService(source, 64, defaultCycle, "", overrides{}, newLogger(io.Discard, levelDebug))
	discoverCalls := 0
	service.discover = func(string) (string, error) {
		discoverCalls++
		return "/dev/hidraw8", nil
	}
	openCalls := 0
	service.openTransport = func(string, int) (transport, error) {
		openCalls++
		if openCalls == 1 {
			return first, nil
		}
		return second, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	service.wait = func(_ context.Context, delay time.Duration) error {
		if delay > time.Second {
			cancel()
			return context.Canceled
		}
		return nil
	}

	if err := service.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if discoverCalls != 2 || openCalls != 2 {
		t.Fatalf("discover/open calls = %d/%d, want 2/2", discoverCalls, openCalls)
	}
	if first.closeCalls != 1 || len(first.reports) != 1 {
		t.Fatalf("first transport close/writes = %d/%d, want 1/1", first.closeCalls, len(first.reports))
	}
	if second.closeCalls != 1 || len(second.reports) != 5 {
		t.Fatalf("second transport close/writes = %d/%d, want 1/5", second.closeCalls, len(second.reports))
	}
}

func TestServiceTelemetryFailureKeepsTransportUntilShutdown(t *testing.T) {
	source := &fakeTelemetry{temperatureErr: errors.New("missing sensor")}
	target := &fakeTransport{}
	service := newService(source, 64, defaultCycle, "", overrides{}, newLogger(io.Discard, levelDebug))
	service.discover = func(string) (string, error) { return "/dev/hidraw8", nil }
	service.openTransport = func(string, int) (transport, error) { return target, nil }
	ctx, cancel := context.WithCancel(context.Background())
	service.wait = func(_ context.Context, _ time.Duration) error {
		cancel()
		return context.Canceled
	}

	if err := service.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(target.reports) != 0 {
		t.Fatalf("writes = %d, want 0", len(target.reports))
	}
	if target.closeCalls != 1 {
		t.Fatalf("Close() calls = %d, want one shutdown close", target.closeCalls)
	}
}
