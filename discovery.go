package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var errDeviceNotFound = errors.New("AW5D telemetry interface not found")

func parseUevent(path string) (map[string]string, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string)
	for _, line := range strings.Split(string(contents), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			result[key] = value
		}
	}
	return result, nil
}

func matchesUSBID(uevent map[string]string) bool {
	fields := strings.Split(uevent["HID_ID"], ":")
	if len(fields) != 3 {
		return false
	}
	vid, err := strconv.ParseUint(fields[1], 16, 16)
	if err != nil {
		return false
	}
	pid, err := strconv.ParseUint(fields[2], 16, 16)
	return err == nil && vid == vendorID && pid == productID
}

func discoverDevice(sysClass, devRoot, requested string) (string, error) {
	entries, err := os.ReadDir(sysClass)
	if err != nil {
		return "", fmt.Errorf("scan %s: %w", sysClass, err)
	}

	requestedName := ""
	if requested != "" {
		requestedName = filepath.Base(requested)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "hidraw") || (requestedName != "" && entry.Name() != requestedName) {
			continue
		}
		device := filepath.Join(sysClass, entry.Name(), "device")
		uevent, err := parseUevent(filepath.Join(device, "uevent"))
		if err != nil {
			continue
		}
		descriptor, err := os.ReadFile(filepath.Join(device, "report_descriptor"))
		if err != nil || !matchesUSBID(uevent) || !descriptorMatchesAW5D(descriptor) {
			continue
		}

		node := filepath.Join(devRoot, entry.Name())
		nodeInfo, err := os.Stat(node)
		if err != nil {
			continue
		}
		if requested == "" {
			return node, nil
		}
		requestedInfo, err := os.Stat(requested)
		if err == nil && os.SameFile(requestedInfo, nodeInfo) {
			return requested, nil
		}
	}

	if requested != "" {
		return "", fmt.Errorf("%s is not the AW5D telemetry interface: %w", requested, errDeviceNotFound)
	}
	return "", fmt.Errorf("AW5D telemetry interface 3402:0406 FF01/01 Feature-7 not found: %w", errDeviceNotFound)
}

func discoverDefault(requested string) (string, error) {
	return discoverDevice("/sys/class/hidraw", "/dev", requested)
}
