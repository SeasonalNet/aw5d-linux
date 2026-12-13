package main

import (
	"runtime"
	"strings"
	"testing"
)

func TestBuildStampIncludesProvenance(t *testing.T) {
	oldVersion, oldCommit := buildVersion, buildCommit
	oldDate, oldKernel := buildDate, buildHostKernel
	oldToolchain, oldHost := buildToolchain, buildHost
	buildVersion = "v1.2.3"
	buildCommit = "0123456789abcdef"
	buildDate = "2026-12-13T03:15:00Z"
	buildHostKernel = "Linux 6.12.0"
	buildToolchain = "go1.24.4 linux/amd64"
	buildHost = "onyx"
	t.Cleanup(func() {
		buildVersion, buildCommit = oldVersion, oldCommit
		buildDate, buildHostKernel = oldDate, oldKernel
		buildToolchain, buildHost = oldToolchain, oldHost
	})

	stamp := buildStamp()
	for _, want := range []string{
		"aw5d v1.2.3",
		"commit: 0123456789abcdef",
		"target: " + runtime.GOOS + "/" + runtime.GOARCH,
		"date: 2026-12-13T03:15:00Z",
		"build-host-kernel: Linux 6.12.0",
		"toolchain: go1.24.4 linux/amd64",
		"build-host: onyx",
	} {
		if !strings.Contains(stamp, want) {
			t.Errorf("buildStamp() = %q, want line %q", stamp, want)
		}
	}
}
