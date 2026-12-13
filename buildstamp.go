package main

import (
	"fmt"
	"runtime"
)

var (
	buildVersion    = "devel"
	buildCommit     = "unknown"
	buildDate       = "unknown"
	buildHostKernel = "unknown"
)

func buildStamp() string {
	return fmt.Sprintf(
		"aw5d %s\ncommit: %s\ntarget: %s/%s\ndate: %s\nbuild-host-kernel: %s",
		buildVersion,
		buildCommit,
		runtime.GOOS,
		runtime.GOARCH,
		buildDate,
		buildHostKernel,
	)
}
