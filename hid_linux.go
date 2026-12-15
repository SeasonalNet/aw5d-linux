//go:build linux

package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

type hidFeatureTransport struct {
	path         string
	reportLength int
	fd           int
}

func checkHIDAccess(path string) error {
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	return syscall.Close(fd)
}

func openHIDFeatureTransport(path string, reportLength int) (transport, error) {
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return &hidFeatureTransport{path: path, reportLength: reportLength, fd: fd}, nil
}

func (target *hidFeatureTransport) SetFeature(report []byte) error {
	if len(report) != target.reportLength || len(report) == 0 || report[0] != reportID {
		return errors.New("invalid AW5D feature report")
	}
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		uintptr(target.fd),
		hidIOWR(0x06, len(report)),
		uintptr(unsafe.Pointer(&report[0])),
	)
	runtime.KeepAlive(report)
	if errno != 0 {
		return fmt.Errorf("HIDIOCSFEATURE on %s: %w", target.path, errno)
	}
	return nil
}

func (target *hidFeatureTransport) Close() error {
	if target.fd < 0 {
		return nil
	}
	err := syscall.Close(target.fd)
	target.fd = -1
	return err
}
