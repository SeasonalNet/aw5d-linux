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

On December 14, 2026, the installed rootless user service was observed on Onyx for almost ten hours from user-manager startup without an issue. `aw5d.service` remained enabled and active, continued to log a connection to `/dev/hidraw8` using 64-byte Feature reports, and the AW5D remained responsive while drawing the desired live output. This validates the normal non-root udev/systemd-user path for the released `v0.4.0` build (`bedbd1a72c8a67c5b373f48419c977de55cef9ab`); it is not a claim that every suspend, reset, or unplug/replug lifecycle has been tested.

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

### Fan icon probe

Probe the display-only fan icon states with fixed telemetry values:

```sh
./aw5d --fan-icon-probe --temperature 46 --load 46 --clock-mhz 2468 --log-level info
```

The probe sends complete five-page cycles with Page 4 byte 6 set from `0` through `4`, waiting one normal cycle between states. Use `--fan-icon-probe-max 15` to extend the scan through state `15` (or any value through `255`), and `--report-length 65` when comparing the alternate report length. To repeat one state manually:

```sh
./aw5d --once --fan-icon-state 3 --temperature 46 --load 46 --clock-mhz 2468
```

Onyx testing established six effective Page 4 byte-6 states: `0` is static but lit, `1`–`4` progressively increase glyph animation speed, and `5` is static with all glyph blades lit. Higher raw values wrap through those same six renderings and do not produce higher speeds. These options characterize the display animation only. They do not read or control fan/pump hardware.

### Fan icon telemetry

Normal daemon cycles derive the fan icon state from host fan RPM telemetry. By default, each cycle reads the highest `fan*_input` tachometer value across all hwmon sensors and applies this display map:

| RPM | State | Rendering |
|---:|---:|---|
| `≤ 0` | 0 | Static, lit stopped/unknown indication |
| `1–599` | 1 | Slowest animation |
| `600–1199` | 2 | Slow animation |
| `1200–1799` | 3 | Medium animation |
| `1800–2399` | 4 | Fastest animation |
| `≥ 2400` | 5 | Static, all blades lit; saturated maximum-speed indication |

This is an intentionally simple, evenly spaced host-side visualization across all six hardware states. It is not an OEM fan curve and does not imply that state 5 physically controls or stops a fan. If no valid tachometer sensor is available, the daemon warns and still sends the cycle with state `0` as the static, lit unknown/stopped fallback.

On systems with multiple tachometers, select the intended one with its hwmon chip name and optional channel. On Onyx, the `it8689` chip currently reports `fan1`, `fan2`, and `fan3`, but RPM alone does not identify which header belongs to the AIO; correlate a channel with firmware/header labels or observe it under a known workload before configuring it. For example, `--fan-sensor it8689:fan2` selects that specific channel, while `--fan-sensor it8689` selects the highest valid channel on the chip. Obtain the stable chip name and channel from `/sys/class/hwmon/hwmon*/name` and the corresponding `fanN_input`; do not use the changing `hwmonN` directory number.

Use `--fan-rpm N` to test the mapping with a fixed RPM value, or `--fan-icon-fixed --fan-icon-state N` to disable RPM telemetry and hold a raw icon state. `--fan-rpm` cannot be combined with `--fan-sensor` or `--fan-icon-probe`. This remains display-only: it reads host sensors and drives the display glyph, and never controls fan or pump hardware.

## Build provenance

Release binaries expose their SemVer, source commit, target OS and architecture, UTC build date, and build-host kernel:

```sh
./aw5d --version
```

Local builds report `devel` and `unknown` for values that are supplied only by the release build.

## Diagnose an installation

Run the read-only doctor command as the same user that runs the service. For a rootless installation, this is normally the logged-in user:

```sh
aw5d doctor
```

For a system installation, run it as the locked `aw5d` service account so the device-access result exercises the daemon's actual permissions:

```sh
sudo -u aw5d /usr/local/bin/aw5d doctor
```

`doctor` checks both the user and system service scopes regardless of which installation mode is present. A specific descriptor-validated node or fan tachometer can be required when troubleshooting:

```sh
aw5d doctor --device /dev/hidraw8 --fan-sensor it8689:fan1
```

The report includes build provenance, the installed/enabled/running state of both `aw5d.service` scopes, descriptor-based AW5D discovery, read/write permission on the matching hidraw node, and live temperature, CPU load, average clock, and fan RPM readings. The load check takes two `/proc/stat` samples 250 ms apart. Missing default fan telemetry is a warning because normal service operation falls back to fan-icon state `0`; a missing explicitly selected fan sensor is a failure.

`doctor` is diagnostic only: it does not start or restart a service, change configuration or permissions, issue a HID ioctl, or send a Feature report to the display. It exits `0` when there are no failures, `1` when a diagnostic check fails, and `2` for invalid command usage. A missing service unit is a warning because direct checkout use is supported.

## Install on Fedora

`install.sh` is self-contained: it embeds the udev rule and unit files, so it
can be piped straight from a forge without a source checkout. The release
download prefers `curl` and falls back to `wget` automatically.

From GitHub (latest release, as root):

```sh
curl -fsSL https://raw.githubusercontent.com/SeasonalNet/aw5d-linux/main/install.sh | sudo sh
```

From the SeasonalNet Forgejo instance:

```sh
curl -fsSL https://git.seasonalnet.org/SeasonalNet/aw5d-linux/raw/branch/main/install.sh | sudo sh
```

Or, from a local checkout, review the files in `packaging/` and run:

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

### Updating

Updating an installation is a plain re-run of the install command you used
to install it (for example `sudo sh install.sh`, or the `curl … | sudo sh`
form). The installer re-downloads the selected release (latest by default),
verifies it against `SHA256SUMS`, replaces the binary, preserves existing
configuration (`/etc/sysconfig/aw5d` or `~/.config/aw5d/aw5d.conf`), and
restarts the service so the new build is running; it prints the running
binary's provenance (`aw5d --version`) at the end so you can confirm the
update took effect.

To check without changing anything, use `--check` (or `--print-version`):

```sh
sh install.sh --check          # system install; auto-detects user installs
sudo sh install.sh --check     # system install, explicit
sh install.sh --check --user   # user install, explicit
```

`--check` exits 0 when the installed build matches the latest release, 1
when an update is available (printing the install command to run), and 2 on
error. It is safe to run as an ordinary user for either install mode and
makes no changes. It compares against the `VERSION` asset published with
each release, falling back to the forge's latest-release API.

Edit `/etc/sysconfig/aw5d` to add options, then restart the service:

```sh
sudo systemctl restart aw5d.service
sudo journalctl -u aw5d.service -f
```

### Rootless (user) install

The udev rule grants the active console user access to the device (`TAG+="uaccess"`), so the program can also run as an ordinary user under a systemd user service. Install the user-level copy with:

```sh
sh install.sh --user
```

This installs `~/.local/bin/aw5d` and `~/.config/systemd/user/aw5d.service`, seeds `~/.config/aw5d/aw5d.conf` from the embedded sysconfig if absent, and enables/restarts `systemctl --user aw5d.service`. The udev rule needs root to install: if it is not already present, the installer first tries to write it directly when the rules directory is writable, and otherwise offers to install it with `sudo` (prompting on the terminal, so it also works when piped from `curl`/`wget`). It prints the rule path at the end of the install. Declining prints the manual steps and stops.

The installer also provisions the access the rule relies on: it creates the
`aw5d` group if missing and adds the calling user to it (via `sudo` when
needed), so the rule's `GROUP="aw5d"` and the `TAG+="uaccess"` ACL both grant
access. If the group membership changed, the installer prints a note; log out
and back in if access still fails.

To run the user service without an active login session, enable lingering:

```sh
sudo loginctl enable-linger "$USER"
```

Edit `~/.config/aw5d/aw5d.conf` to add options, then restart:

```sh
systemctl --user restart aw5d.service
journalctl --user -u aw5d.service -f
```

### Uninstall

Remove the system-wide program, rule, and unit with:

```sh
sudo sh uninstall.sh
```

The default uninstaller deliberately preserves the service account and `/etc/sysconfig/aw5d`.

Remove a rootless user installation with:

```sh
sh uninstall.sh --user
```

For a complete removal — system and user installations, configuration, the udev rule, and the `aw5d` account and group — use:

```sh
sudo sh uninstall.sh --full
```

## Options

```text
doctor [options]       Diagnose service, device access, and Linux telemetry
--once                 Send one five-page cycle and exit
--version              Print build provenance and exit
--fan-icon-probe       Send fan icon states 0 through the probe maximum and exit
--fan-icon-state N     Page 4 fan icon state for normal cycles (0 through 255)
--fan-icon-probe-max N Highest Page 4 fan icon state to probe (0 through 255; default: 4)
--fan-icon-fixed       Use --fan-icon-state instead of deriving the state from fan RPM
--fan-rpm N            Override the fan RPM reading used for the fan icon state
--fan-sensor SOURCE    Select CHIP or CHIP:fanN (default: highest available)
--device PATH          Require a particular descriptor-validated hidraw node
--report-length 64|65  HID feature buffer length (default: 64)
--interval SECONDS     Refresh period (default: 1.05)
--temperature N        Override measured CPU temperature
--load N               Override measured CPU load
--clock-mhz N          Override measured CPU frequency
--log-level LEVEL      debug, info, warning, or error
```

Without overrides, temperature comes from `coretemp`, `k10temp`, or `zenpower` hwmon entries; load comes from `/proc/stat` deltas; clock comes from `cpufreq/scaling_cur_freq`, falling back to `/proc/cpuinfo`; and the fan icon uses the highest valid `fan*_input` hwmon reading unless `--fan-sensor` selects a source. Missing temperature, load, or clock telemetry skips the cycle. Missing fan telemetry instead logs a warning and renders fan-icon state `0` while sending the other telemetry normally.

The service closes and rediscovers the device after write failures, USB reset, removal, or a changed hidraw number. Retry delay is bounded at 30 seconds.

## Tests

```sh
GOTELEMETRY=off go test ./...
```

The tests cover descriptor selection, discovery, complete golden reports, clamping, round-to-even gauge scaling, fan-icon state encoding and probing, RPM-to-icon bucket boundaries, page order, `/proc/stat` parsing, fixture-backed telemetry reads including fan tachometer selection, doctor service/device/telemetry outcomes and exit codes, command-line validation, cancellation, write failure recovery, and bounded reconnect backoff.

## Remaining hardware validation

The primary 64-byte write path, visible readouts, packaged non-root access path, and an almost-ten-hour rootless live-service burn-in are confirmed. Remaining validation is operational and protocol characterization:

- repeat the verified six-state fan-icon probe after reconnect and optionally compare 65-byte reports;
- validate the local RPM visualization around 0, 600, 1200, 1800, and 2400 RPM on a machine with accessible tachometer telemetry; do not control fans through this project;
- independently isolate P0/P1 temperature and load digit nibbles;
- sweep each gauge and record visible bounds and wire-value-to-bar behavior;
- verify cold boot, suspend/resume, USB reset, unplug/replug, and fallback after writes stop;
- run longer or repeated live-telemetry soak tests if additional confidence is needed.

Keep all five pages and the current cadence unless those tests establish a smaller safe sequence.

## Documentation

- [`docs/protocol.md`](docs/protocol.md) contains the protocol research and hardware observations.
- [`docs/plans/2026-12-13-finish-aw5d-linux-service.md`](docs/plans/2026-12-13-finish-aw5d-linux-service.md) records the original service implementation plan.
- [`plan/2026-12-13_port-aw5d-linux-to-go.md`](plan/2026-12-13_port-aw5d-linux-to-go.md) records the Go port plan.

## Origin

The field map follows the research in [`docs/protocol.md`](docs/protocol.md) and compatible layouts published by HYTE Nexus and RigHelper. Those external projects retain their own licenses. This implementation is licensed under GPLv3.

## License

`aw5d-linux` is licensed under the GNU GPLv3 license. See [LICENSE](./LICENSE).
