# Port `aw5d-linux` to Go

## Goal

Replace the Python implementation with a dependency-free-at-runtime Go binary while preserving the currently verified AW5D Levelplay behavior:

- discover USB `3402:0406` through `/sys/class/hidraw`;
- accept only Usage Page `0xFF01`, Usage `0x01`, Feature Report ID `0x07`;
- retain 64-byte reports as the default and 65-byte reports as an option;
- send pages 0–4 in order with 15 ms spacing and a 1.05 s cycle;
- collect the same CPU temperature, load, and average clock telemetry;
- reconnect with bounded backoff after device/write failures;
- preserve the existing CLI, systemd service contract, udev permissions, and display-only scope.

The port should replace Python rather than maintain two implementations. Do not add GPU telemetry, fan/pump control, protocol changes, or a third-party HID library.

## Implementation approach

### 1. Establish a small Linux-only Go layout

Add `go.mod` and keep one `package main`, split only by existing responsibilities:

- `main.go`: flags, validation, logging setup, signals, and exit status;
- `descriptor.go`: HID item parsing and descriptor matching;
- `discovery.go`: sysfs/uevent discovery and requested-device validation;
- `protocol.go`: clamping, round-to-even notch scaling, digit packing, five-page encoding, and cycle writes;
- `telemetry.go`: hwmon temperature, `/proc/stat` deltas, cpufreq and `/proc/cpuinfo` fallback;
- `hid_linux.go`: Linux hidraw open/close and `HIDIOCSFEATURE` ioctl;
- `service.go`: one-shot mode, refresh loop, shutdown, disconnect, and 1–30 second reconnect backoff.

Use only the Go standard library. Keep the ioctl implementation explicitly Linux-specific and compute the same `0xC0404806`/`0xC0414806` request values. Preserve Python's banker's-rounding behavior with `math.RoundToEven`, rather than Go's different `math.Round` behavior.

### 2. Preserve command-line and runtime behavior

Implement the existing options unchanged:

- `--once`
- `--device PATH`
- `--report-length 64|65`
- `--interval SECONDS` with the existing 0.1-second minimum
- `--temperature N`, `--load N`, and `--clock-mhz N`, including explicit zero overrides
- `--log-level debug|info|warning|error`

Use a cancelable context driven by `SIGINT`/`SIGTERM` so inter-frame waits, cycle waits, and retry waits stop promptly. Preserve the one-shot 250 ms load-sampling delay when load is not overridden. Keep telemetry failures non-fatal in daemon mode and device or argument failures fatal in one-shot/startup command execution, matching current behavior.

### 3. Port and expand the tests before removing Python

Create Go tests alongside each concern, using `t.TempDir` and small fakes instead of real hardware:

- descriptor acceptance, keyboard rejection, malformed descriptors, global push/pop handling, and requested-node validation;
- golden bytes for the `46 °C`, `46%`, `2468 MHz` cycle at 64 bytes and report-size coverage at 65 bytes;
- clamping, digit packing, notch boundaries, round-to-even cases, page order, inter-frame waits, and ioctl numbers;
- `/proc/stat` parsing/deltas, supported hwmon filtering, invalid sensor rejection, cpufreq averaging, and `/proc/cpuinfo` fallback;
- service one-shot behavior, telemetry failure handling, write-failure disconnect, reconnect/backoff bounds, and cancellation during waits.

Run the Go tests while the Python implementation is still present and compare representative golden output. Then remove `aw5d.py`, `tests/test_aw5d.py`, and `pyproject.toml` only after parity tests pass.

### 4. Update installation and repository metadata

Update `install.sh` to build the binary into a temporary directory with `go build` and install that artifact as `/usr/local/bin/aw5d`; do not check a compiled binary into Git. Keep the service unit's `ExecStart`, user/group, udev rule, sysconfig format, and uninstall behavior unchanged.

Update:

- `.gitignore` for local Go build/test artifacts;
- `README.md` from Python commands and test instructions to Go build/run/test instructions, while preserving the user's current uncommitted project-name, variant-warning, and GPLv3 changes;
- `docs/protocol.md` only where it describes the implementation language or test mechanism;
- `AGENTS.md` validation instructions from Python tests to Go tests and builds.

Retain the existing historical implementation plan as history; do not rewrite it as if it originally specified Go.

## Validation

Run, with Go telemetry disabled if required by the sandbox/environment:

```sh
GOTELEMETRY=off gofmt -w *.go
GOTELEMETRY=off go vet ./...
GOTELEMETRY=off go test ./...
GOTELEMETRY=off go test -race ./...
GOTELEMETRY=off go build -trimpath -o /tmp/aw5d ./
sh -n install.sh uninstall.sh
shellcheck install.sh uninstall.sh
udevadm verify --resolve-names=never packaging/60-aw5d.rules
```

Also verify:

- `/tmp/aw5d --help` exposes the preserved options;
- invalid report lengths, intervals, and log levels exit non-zero;
- a fixture-backed one-shot test generates the exact known five reports without touching hardware;
- `git diff --check` passes and no compiled binary is tracked.

Hardware validation on Onyx must record the exact command, report length, displayed values, and access path. At minimum, repeat the known 64-byte bench command with the Go binary and confirm **46 °C**, **46%**, **2468 MHz**, gauges **3/4/4**, then test the installed unprivileged systemd/udev path. Keep 65-byte mode available even if only 64-byte mode is re-tested.

## Acceptance criteria

- The repository builds a Linux Go executable with no runtime or third-party Go dependencies.
- Automated tests preserve discovery, encoding, telemetry, service recovery, CLI, and ioctl behavior.
- Installation produces `/usr/local/bin/aw5d` and existing packaging interfaces remain compatible.
- The Python implementation and Python-only metadata are removed after parity is established.
- Documentation accurately describes Go operation without changing confirmed protocol claims.
- Onyx confirms the Go binary drives the display through the physically verified 64-byte path; any unperformed lifecycle or 65-byte hardware checks remain explicitly documented.
