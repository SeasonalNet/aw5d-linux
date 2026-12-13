# aw5d-linux

A self-contained Go userspace service for the ShineTek/iBUYPOWER AW5D **Levelplay** display (`3402:0406`). It shows CPU temperature, CPU load, and average current CPU clock through HID Feature Report 7.

This is display telemetry only. It does not control the pump, fans, or cooling system, and it does not require a kernel driver.

> [!IMPORTANT]
> Not to be confused with the other **`aw5d-linux`** project written by Clay Gorman/claygorman on GitHub.

> [!WARNING]
> This software is tested with and written to interface with the **"Levelplay"** variant of the AW5D AIO cooler displays, as such, it will not work on the "CoolerMaster" variant, or other variants of the AW5D cooler.

## Device support

The program scans `/sys/class/hidraw`, matches USB ID `3402:0406`, parses each HID report descriptor, and accepts only the vendor collection with Usage Page `0xFF01`, Usage `0x01`, and Feature Report ID `0x07`. It therefore rejects the AW5D keyboard collection and does not depend on a fixed `/dev/hidrawN` number.

Every refresh sends pages 0–4 as separate Feature reports, 15 ms apart. Onyx hardware testing confirmed that the default 64-byte reports work through Linux hidraw. `--report-length 65` remains available for comparison with the original proof of concept. The direct ioctl encoding targets Onyx's x86_64 Linux ABI (and other architectures using the asm-generic ioctl layout).

## Verified hardware behavior

On December 12, 2026, both the original Python implementation and the Go port were tested on Onyx against USB device `3402:0406` at `/dev/hidraw8`. The Go binary was run directly as root with its default 64-byte reports:

```sh
sudo ./aw5d --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug
```

It activated the panel and displayed **46 °C**, **46%**, and **2468 MHz** correctly. The arcs/bars and numbers aligned as expected. Running the same Go binary as an ordinary user before installation correctly returned `ERROR: permission denied`; installing the udev rule is the intended non-root access path.

## Quick bench test

Build with Go 1.22 or newer, then run the binary as a user that can open the AW5D hidraw node:

```sh
CGO_ENABLED=0 go build -trimpath -o ./aw5d .
./aw5d --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug
```

If the device currently requires the original Onyx buffer length:

```sh
./aw5d --once --report-length 65 --temperature 46 --load 46 --clock-mhz 2468
```

The program still validates a path supplied with `--device`:

```sh
./aw5d --once --device /dev/hidraw3 --temperature 46 --load 46 --clock-mhz 2468
```

## Build provenance

Release binaries expose their SemVer, source commit, target OS and architecture, UTC build date, and build-host kernel:

```sh
./aw5d --version
```

Local builds report `devel` and `unknown` for values that are supplied only by the release build.

## Install on Fedora

Review the files in `packaging/`, then install the latest GitHub release as root:

```sh
sudo sh install.sh
```

The installer:

1. selects the `linux/amd64` or `linux/arm64` release binary for the host;
2. verifies it against the release `SHA256SUMS`;
3. creates a locked `aw5d` system user and group;
4. installs `/usr/local/bin/aw5d`;
5. installs a udev rule limited to `3402:0406`, USB interface `01`;
6. installs and restarts `aw5d.service`.

Set `AW5D_VERSION=v1.2.3` to install a specific release. `AW5D_RELEASE_BASE_URL` can point at a compatible Forgejo release endpoint instead of the default GitHub releases URL.

Edit `/etc/sysconfig/aw5d` to add options, then restart the service:

```sh
sudo systemctl restart aw5d.service
sudo journalctl -u aw5d.service -f
```

Uninstall the executable, rule, and unit with:

```sh
sudo sh uninstall.sh
```

The uninstaller deliberately preserves the service account and `/etc/sysconfig/aw5d`.

## Options

```text
--once                 Send one five-page cycle and exit
--version              Print build provenance and exit
--device PATH          Require a particular descriptor-validated hidraw node
--report-length 64|65  HID feature buffer length (default: 64)
--interval SECONDS     Refresh period (default: 1.05)
--temperature N        Override measured CPU temperature
--load N               Override measured CPU load
--clock-mhz N          Override measured CPU frequency
--log-level LEVEL      debug, info, warning, or error
```

Without overrides, temperature comes from `coretemp`, `k10temp`, or `zenpower` hwmon entries; load comes from `/proc/stat` deltas; and clock comes from `cpufreq/scaling_cur_freq`, falling back to `/proc/cpuinfo`. If required telemetry is absent, the daemon logs the condition and leaves the display's previous/fallback state alone.

The service closes and rediscovers the device after write failures, USB reset, removal, or a changed hidraw number. Retry delay is bounded at 30 seconds.

## Tests

```sh
GOTELEMETRY=off go test ./...
```

The tests cover descriptor selection, discovery, complete golden reports, clamping, round-to-even gauge scaling, page order, `/proc/stat` parsing, fixture-backed telemetry reads, command-line validation, cancellation, write failure recovery, and bounded reconnect backoff.

## Remaining hardware validation

The primary 64-byte write path and visible readouts are confirmed. Remaining validation is operational and protocol characterization:

- install the packaged udev rule and confirm non-root service access;
- independently isolate P0/P1 temperature and load digit nibbles;
- sweep each gauge and record visible bounds and wire-value-to-bar behavior;
- verify cold boot, suspend/resume, USB reset, unplug/replug, and fallback after writes stop;
- run a multi-hour live-telemetry soak test.

Keep all five pages and the current cadence unless those tests establish a smaller safe sequence.

## Documentation

- [`docs/protocol.md`](docs/protocol.md) contains the protocol research and hardware observations.
- [`docs/plans/2026-12-13-finish-aw5d-linux-service.md`](docs/plans/2026-12-13-finish-aw5d-linux-service.md) records the original service implementation plan.
- [`plan/2026-12-13_port-aw5d-linux-to-go.md`](plan/2026-12-13_port-aw5d-linux-to-go.md) records the Go port plan.

## Origin

The field map follows the research in [`docs/protocol.md`](docs/protocol.md) and compatible layouts published by HYTE Nexus and RigHelper. Those external projects retain their own licenses. This implementation is licensed under GPLv3.

## License

`aw5d-linux` is licensed under the GNU GPLv3 license. See [LICENSE](./LICENSE).
