# Finish the AW5D Linux telemetry service

## Conclusion

A kernel driver is not needed. The AW5D Levelplay display already works through Linux `hidraw` using HID Feature Report 7. The remaining work is to confirm the last device-specific assumptions, then build and package a resilient userspace daemon.

## 1. Close the protocol-validation gaps

Use the known-good Onyx fixture before changing one variable at a time:

- Confirm temperature digits independently at P0 bytes 3–4, including low-nibble and high-nibble-only tests.
- Confirm load digits independently at P1 bytes 3–4 the same way.
- Sweep the three gauge fields and record their visible limits: P0 b7 (0–12), P1 b6 (0–6), and P3 b6 (0–9).
- Compare 64-byte and 65-byte `HIDIOCSFEATURE` buffers on Onyx. Current HYTE Nexus and RigHelper code uses 64 bytes, while the local proof of concept used 65.
- Determine whether all five pages and the current 10–15 ms spacing are required, or merely safe. Retain the known-good five-page cycle unless testing proves otherwise.
- Record timeout/fallback behavior after writes stop and behavior across cold boot, suspend/resume, USB reset, unplug/replug, and a changed `/dev/hidrawN` assignment.

These tests improve confidence, but they do not need to block a first version if it conservatively uses all five pages, the known cadence, and the currently verified field values.

## 2. Implement the userspace program

Create a small daemon with separately testable components:

- **Discovery:** enumerate `3402:0406`, inspect each matching HID report descriptor, and select the interface with Usage Page `0xFF01`, Usage `0x01`, and Feature Report ID `0x07`; never hardcode `/dev/hidraw3`.
- **Transport:** open the selected hidraw node and send Feature reports with `HIDIOCSFEATURE`; expose useful `errno` diagnostics.
- **Encoder:** build pages 0–4, clamp temperature/load/clock values to display capacity, preserve unresolved constants, and zero-fill every report.
- **Telemetry:** read CPU temperature from `hwmon`, calculate CPU utilization from consecutive `/proc/stat` samples, and obtain a representative CPU frequency from `cpufreq`. Define deterministic behavior when a sensor is absent.
- **Refresh loop:** send the five pages in order with roughly 15 ms spacing and a roughly 1.05 s cycle.
- **Recovery:** close and rediscover after `ENODEV`, `EIO`, USB reset, resume, or device removal; use bounded retry/backoff and avoid a tight failure loop.
- **Shutdown:** stop cleanly. Decide and document whether to let the panel fall back naturally or send a known blank/default state.

Optional GPU telemetry and fan-icon animation should come after the CPU-only path is reliable. The program must not claim or attempt pump/fan control; the decoded protocol only controls display telemetry.

## 3. Add Linux integration

- Add a narrowly scoped udev rule for USB ID `3402:0406` and the intended hidraw interface. Prefer a dedicated group or `uaccess`; do not make all hidraw devices world-writable.
- Add a hardened systemd service with restart-on-failure, ordering suitable for device discovery, and only the permissions needed to read telemetry and open the selected node.
- Provide configuration for source selection, refresh interval, sensor overrides, log level, and an optional one-shot fixture/test mode.
- Add clear logs for discovery, descriptor rejection, permissions, report-write failures, disconnects, and successful reconnection.
- Package installation/uninstallation of the binary, udev rule, and service unit; document how to identify the selected node and troubleshoot permissions.

## 4. Test before calling it finished

- Unit-test digit encoding, clamping, notch scaling, page constants, report length, and report ordering using golden byte arrays.
- Unit-test `/proc/stat` delta calculations and sensor parsing with fixtures.
- Test discovery against captured descriptors for both AW5D interfaces so the keyboard collection is rejected.
- Add mocked transport tests for partial startup, write failures, removal, rediscovery, and shutdown.
- Run an Onyx soak test for several hours while varying CPU load/frequency.
- Verify cold boot, service restart, suspend/resume, USB reset, unplug/replug, missing sensors, permission denial, and changing hidraw numbers.
- Capture one successful Linux USB transaction and confirm the report type, interface, report ID, length, page order, and cadence.

## Definition of done

The work is complete when an installed, unprivileged-as-practical systemd service automatically finds the correct AW5D interface, continuously displays plausible CPU temperature/load/clock values, survives lifecycle events without manual intervention, has deterministic tests for encoding and telemetry calculations, and includes safe udev/package/documentation support.

## Governing references

- [`../protocol.md`](../protocol.md)
- HYTE Nexus `Aw5Protocol.cs` and `LinuxHidDevice.cs`
- RigHelper `Aw5Protocol.cs` and `CoolerScreenService.cs`
