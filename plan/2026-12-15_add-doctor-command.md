# Add an `aw5d doctor` diagnostic command

## Goal

Add a read-only `aw5d doctor` subcommand that gives an operator a concise PASS/WARN/FAIL report for the installed daemon, the descriptor-validated AW5D device, current device permissions, and each Linux telemetry source used by normal service cycles.

The command must remain display-telemetry-only: it must not send HID reports, change service state, alter permissions, or modify configuration.

## Command contract

Use `aw5d doctor [--device PATH] [--fan-sensor CHIP[:fanN]]`.

- Preserve the existing `aw5d [options]` interface unchanged for daemon and bench operation.
- Print one stable, human-readable result per check, followed by a summary.
- Exit `0` when there are no failures, `1` when one or more diagnostic checks fail, and `2` for invalid command usage.
- Treat the required service telemetry sources—temperature, CPU load, and clock—as failures when unavailable.
- Treat missing default fan telemetry as a warning because the daemon already falls back to fan-icon state `0`; treat an explicitly requested `--fan-sensor` that cannot be read as a failure.
- Report an absent service installation as a warning, not a failure, because running directly from a checkout is supported.

## Implementation

1. **Dispatch the subcommand without disturbing legacy flags**
   - Update `main.go` so a leading `doctor` selects a dedicated parser and runner while all existing option-only invocations retain their current behavior and validation.
   - Give `aw5d doctor --help` its own focused usage text and reject daemon-only flags under the subcommand.

2. **Add a testable diagnostic engine**
   - Add `doctor.go` with small injected seams for filesystem/device discovery, opening the hidraw node, telemetry reads, waiting between CPU-load samples, and invoking `systemctl`.
   - Represent checks with explicit PASS/WARN/FAIL severity and deterministic formatting so tests do not depend on logs or host hardware.
   - Include build provenance in the report for support context.

3. **Diagnose systemd service state safely**
   - Query both `systemctl --user show aw5d.service` and system `systemctl show aw5d.service` using machine-readable properties such as `LoadState`, `UnitFileState`, `ActiveState`, `SubState`, and `ExecMainStatus` rather than parsing localized `status` output.
   - Report which scope is installed, enabled, active, and running; report failed/inactive installed units as failures.
   - Distinguish “unit not installed” from “scope unavailable” (for example, no user manager), and never start, stop, enable, or restart a unit.

4. **Diagnose the AW5D and access path without writing**
   - Reuse `discoverDefault` so the check still requires USB `3402:0406`, Usage Page `0xFF01`, Usage `0x01`, and Feature Report ID `0x07`, including validation of `--device` when supplied.
   - After discovery, open the hidraw node read/write with close-on-exec and immediately close it. This verifies the access needed by `HIDIOCSFEATURE` without issuing an ioctl or changing the display.
   - Report device-not-found separately from permission/open failures and include the resolved hidraw path on success.

5. **Diagnose live Linux telemetry using production readers**
   - Reuse `cpuTelemetry` for temperature, fan RPM, and average clock.
   - Sample `/proc/stat` twice with the same short interval used by one-shot operation so the load result is meaningful rather than only the first-sample baseline.
   - Print the observed value and source outcome for temperature, load, clock, and fan RPM; preserve the existing fan selector semantics.

6. **Document operator usage**
   - Update `README.md` with example system and rootless invocations, exit-code meaning, checks performed, and the explicit guarantee that `doctor` sends no Feature reports and makes no changes.
   - Add the command to the options/usage documentation and test-coverage summary.

## Files

- Modify `main.go` and `main_test.go` for subcommand dispatch, parsing, and exit behavior.
- Add `doctor.go` and `doctor_test.go` for checks, severity, formatting, service-state parsing, and injected failure cases.
- Reuse `discovery.go`, `hid_linux.go`, and `telemetry.go`; only make narrowly scoped refactors there if needed to expose a non-writing access check or source details cleanly.
- Update `README.md`.
- Do not change the systemd units, udev rule, installer, protocol encoding, report lengths, or daemon recovery behavior.

## Validation

Automated:

```sh
GOTELEMETRY=off gofmt -w *.go
GOTELEMETRY=off go vet ./...
GOTELEMETRY=off go test ./...
GOTELEMETRY=off go test -race ./...
CGO_ENABLED=0 GOTELEMETRY=off go build -trimpath -o /tmp/aw5d ./
sh -n install.sh uninstall.sh
shellcheck install.sh uninstall.sh
udevadm verify --resolve-names=never packaging/60-aw5d.rules
```

Test fixtures should cover: healthy user and system units, inactive/failed units, missing units, unavailable user manager, matching and absent AW5D devices, permission denial, each required telemetry failure, optional/default fan failure, explicit fan-selector failure, output ordering, and exit codes.

Manual hardware validation on Onyx:

```sh
aw5d doctor
aw5d doctor --fan-sensor it8689:fan1
```

Record the installed mode, service state reported, resolved hidraw path, displayed telemetry values, exit status, and confirmation that the AW5D display did not change during diagnosis. Also run once as a user lacking hidraw access if practical to confirm the permission-specific failure.