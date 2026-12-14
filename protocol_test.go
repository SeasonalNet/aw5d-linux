package main

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type fakeTransport struct {
	reports    [][]byte
	failAt     int
	closeCalls int
}

func (target *fakeTransport) SetFeature(report []byte) error {
	if target.failAt > 0 && len(target.reports)+1 == target.failAt {
		return errors.New("write failed")
	}
	target.reports = append(target.reports, bytes.Clone(report))
	return nil
}

func (target *fakeTransport) Close() error {
	target.closeCalls++
	return nil
}

func TestBuildCycleKnownLayout(t *testing.T) {
	wantPrefixes := [][]byte{
		{0x07, 0x00, 0x00, 0x04, 0x06, 0x40, 0x00, 0x04},
		{0x07, 0x01, 0x00, 0x04, 0x06, 0x00, 0x03, 0x01},
		{0x07, 0x02, 0x00, 0x02, 0x04, 0x00, 0x00, 0x00},
		{0x07, 0x03, 0x02, 0x04, 0x06, 0x08, 0x04, 0x00},
		{0x07, 0x04, 0x00, 0x09, 0x09, 0x00, 0x01, 0x00},
	}
	for _, reportLength := range []int{64, 65} {
		frames, err := buildCycle(46, 46, 2468, reportLength)
		if err != nil {
			t.Fatal(err)
		}
		if len(frames) != 5 {
			t.Fatalf("len(frames) = %d, want 5", len(frames))
		}
		for index, frame := range frames {
			if len(frame) != reportLength {
				t.Fatalf("len(frames[%d]) = %d, want %d", index, len(frame), reportLength)
			}
			want := make([]byte, reportLength)
			copy(want, wantPrefixes[index])
			if !bytes.Equal(frame, want) {
				t.Fatalf("%d-byte frame %d = %x, want %x", reportLength, index, frame, want)
			}
		}
	}
}

func TestBuildCycleFanIconState(t *testing.T) {
	defaultFrames, err := buildCycle(46, 46, 2468, 64)
	if err != nil {
		t.Fatal(err)
	}
	for state := 0; state <= maxFanIconValue; state++ {
		frames, err := buildCycleWithFanIconState(46, 46, 2468, 64, state)
		if err != nil {
			t.Fatal(err)
		}
		for page := range frames[:4] {
			if !bytes.Equal(frames[page], defaultFrames[page]) {
				t.Fatalf("fan icon state %d changed page %d", state, page)
			}
		}
		if frames[4][6] != byte(state) {
			t.Fatalf("fan icon state %d encoded as %d", state, frames[4][6])
		}
		for index, report := range frames[4] {
			if index != 6 && report != defaultFrames[4][index] {
				t.Fatalf("fan icon state %d changed page 4 byte %d", state, index)
			}
		}
	}
	if _, err := buildCycleWithFanIconState(46, 46, 2468, 64, -1); err == nil {
		t.Fatal("negative fan icon state was accepted")
	}
	if _, err := buildCycleWithFanIconState(46, 46, 2468, 64, maxFanIconValue+1); err == nil {
		t.Fatal("fan icon state above maximum was accepted")
	}
}

func TestBuildCycleClampsValuesAndSupports65Bytes(t *testing.T) {
	frames, err := buildCycle(123, 100, 12345, 65)
	if err != nil {
		t.Fatal(err)
	}
	if got := frames[0][3:5]; !bytes.Equal(got, []byte{9, 9}) {
		t.Fatalf("temperature digits = %v, want [9 9]", got)
	}
	if got := frames[1][3:5]; !bytes.Equal(got, []byte{9, 9}) {
		t.Fatalf("load digits = %v, want [9 9]", got)
	}
	if got := frames[3][2:6]; !bytes.Equal(got, []byte{9, 9, 9, 9}) {
		t.Fatalf("clock digits = %v, want [9 9 9 9]", got)
	}
	if frames[0][7] != 12 || frames[1][6] != 6 || frames[3][6] != 9 {
		t.Fatalf("gauge values = %d/%d/%d, want 12/6/9", frames[0][7], frames[1][6], frames[3][6])
	}
	for index, frame := range frames {
		if len(frame) != 65 || frame[64] != 0 {
			t.Fatalf("frame %d does not have one zero-filled trailing byte", index)
		}
	}
}

func TestNotchesUsesRoundToEvenAndMinimumPositiveNotch(t *testing.T) {
	tests := []struct {
		value, minimum, maximum, count, want int
	}{
		{value: 0, minimum: 20, maximum: 90, count: 12, want: 0},
		{value: 1, minimum: 20, maximum: 90, count: 12, want: 1},
		{value: 20, minimum: 20, maximum: 90, count: 12, want: 1},
		{value: 25, minimum: 0, maximum: 100, count: 6, want: 2},
		{value: 75, minimum: 0, maximum: 100, count: 6, want: 4},
		{value: 1500, minimum: 800, maximum: 5000, count: 9, want: 2},
		{value: 2900, minimum: 800, maximum: 5000, count: 9, want: 4},
		{value: 90, minimum: 20, maximum: 90, count: 12, want: 12},
		{value: 200, minimum: 20, maximum: 90, count: 12, want: 12},
	}
	for _, test := range tests {
		if got := notches(test.value, test.minimum, test.maximum, test.count); got != test.want {
			t.Errorf("notches(%d, %d, %d, %d) = %d, want %d", test.value, test.minimum, test.maximum, test.count, got, test.want)
		}
	}
}

func TestWriteCycleSendsPagesInOrder(t *testing.T) {
	frames, err := buildCycle(46, 46, 2468, 64)
	if err != nil {
		t.Fatal(err)
	}
	target := &fakeTransport{}
	var waits []time.Duration
	err = writeCycle(context.Background(), target, frames, func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var pages []byte
	for _, report := range target.reports {
		pages = append(pages, report[1])
	}
	if !reflect.DeepEqual(pages, []byte{0, 1, 2, 3, 4}) {
		t.Fatalf("pages = %v, want [0 1 2 3 4]", pages)
	}
	if !reflect.DeepEqual(waits, []time.Duration{interFrameDelay, interFrameDelay, interFrameDelay, interFrameDelay}) {
		t.Fatalf("waits = %v, want four %s waits", waits, interFrameDelay)
	}
}

func TestWriteCycleStopsOnCancellation(t *testing.T) {
	frames, err := buildCycle(46, 46, 2468, 64)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	target := &fakeTransport{}
	err = writeCycle(ctx, target, frames, func(context.Context, time.Duration) error {
		cancel()
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("writeCycle() error = %v, want context.Canceled", err)
	}
	if len(target.reports) != 1 {
		t.Fatalf("writes = %d, want 1", len(target.reports))
	}
}

func TestFanIconForRPMBuckets(t *testing.T) {
	tests := []struct {
		rpm  int
		want int
	}{
		{rpm: -100, want: 0},
		{rpm: 0, want: 0},
		{rpm: 1, want: 1},
		{rpm: 599, want: 1},
		{rpm: 600, want: 2},
		{rpm: 1199, want: 2},
		{rpm: 1200, want: 3},
		{rpm: 1799, want: 3},
		{rpm: 1800, want: 4},
		{rpm: 2399, want: 4},
		{rpm: 2400, want: 5},
		{rpm: 100000, want: 5},
	}
	for _, test := range tests {
		if got := fanIconForRPM(test.rpm); got != test.want {
			t.Errorf("fanIconForRPM(%d) = %d, want %d", test.rpm, got, test.want)
		}
	}
}

func TestLinuxFeatureIOCTLNumbers(t *testing.T) {
	if got := hidIOWR(0x06, 64); got != 0xc0404806 {
		t.Fatalf("64-byte ioctl = %#x, want %#x", got, uintptr(0xc0404806))
	}
	if got := hidIOWR(0x06, 65); got != 0xc0414806 {
		t.Fatalf("65-byte ioctl = %#x, want %#x", got, uintptr(0xc0414806))
	}
}
