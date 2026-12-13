package main

import (
	"os"
	"path/filepath"
	"testing"
)

var displayDescriptor = []byte{
	0x06, 0x01, 0xff, // Usage Page FF01
	0x09, 0x01, // Usage 01
	0xa1, 0x01, // Application Collection
	0x85, 0x07, // Report ID 07
	0x75, 0x08, // Report Size 8
	0x95, 0x3f, // Report Count 63
	0xb1, 0x02, // Feature
	0xc0,
}

var keyboardDescriptor = []byte{
	0x05, 0x01, // Generic Desktop
	0x09, 0x06, // Keyboard
	0xa1, 0x01,
	0x85, 0x07,
	0x75, 0x08,
	0x95, 0x3f,
	0xb1, 0x02,
	0xc0,
}

func TestDescriptorMatchesAW5D(t *testing.T) {
	tests := []struct {
		name       string
		descriptor []byte
		want       bool
	}{
		{name: "display feature", descriptor: displayDescriptor, want: true},
		{name: "keyboard collection", descriptor: keyboardDescriptor, want: false},
		{name: "truncated short item", descriptor: []byte{0x06, 0x01}, want: false},
		{name: "truncated long item", descriptor: []byte{0xfe, 0x02, 0x01, 0xff}, want: false},
		{
			name: "push and pop restore display globals",
			descriptor: []byte{
				0x06, 0x01, 0xff, 0x09, 0x01, 0xa1, 0x01,
				0x85, 0x07, 0xa4, // Report 7, Push
				0x05, 0x01, 0x85, 0x02, 0xb4, // Other page/report, Pop
				0xb1, 0x02, 0xc0,
			},
			want: true,
		},
		{
			name: "feature outside display collection",
			descriptor: append(append([]byte{}, displayDescriptor[:7]...),
				0xc0, 0x85, 0x07, 0xb1, 0x02),
			want: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := descriptorMatchesAW5D(test.descriptor); got != test.want {
				t.Fatalf("descriptorMatchesAW5D() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestDiscoverDeviceSelectsDisplayAndValidatesRequestedPath(t *testing.T) {
	root := t.TempDir()
	sysClass := filepath.Join(root, "sys")
	devRoot := filepath.Join(root, "dev")
	if err := os.MkdirAll(devRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	writeHIDFixture(t, sysClass, devRoot, "hidraw2", keyboardDescriptor)
	writeHIDFixture(t, sysClass, devRoot, "hidraw3", displayDescriptor)

	want := filepath.Join(devRoot, "hidraw3")
	got, err := discoverDevice(sysClass, devRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("discoverDevice() = %q, want %q", got, want)
	}

	fakeRoot := filepath.Join(root, "other")
	if err := os.MkdirAll(fakeRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(fakeRoot, "hidraw3")
	if err := os.WriteFile(fake, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := discoverDevice(sysClass, devRoot, fake); err == nil {
		t.Fatal("discoverDevice() accepted a same-named unrelated node")
	}

	linkedRoot := filepath.Join(root, "linked")
	if err := os.MkdirAll(linkedRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(linkedRoot, "hidraw3")
	if err := os.Link(want, linked); err != nil {
		t.Fatal(err)
	}
	got, err = discoverDevice(sysClass, devRoot, linked)
	if err != nil {
		t.Fatal(err)
	}
	if got != linked {
		t.Fatalf("discoverDevice(requested) = %q, want %q", got, linked)
	}
}

func writeHIDFixture(t *testing.T, sysClass, devRoot, name string, descriptor []byte) {
	t.Helper()
	device := filepath.Join(sysClass, name, "device")
	if err := os.MkdirAll(device, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(device, "uevent"), []byte("HID_ID=0003:00003402:00000406\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(device, "report_descriptor"), descriptor, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devRoot, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}
