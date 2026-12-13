# AW5D Linux telemetry service

A dependency-free Python userspace service for the ShineTek/iBUYPOWER AW5D **Levelplay** display (`3402:0406`). It shows CPU temperature, CPU load, and average current CPU clock through HID Feature Report 7.

This is display telemetry only. It does not control the pump, fans, or cooling system, and it does not require a kernel driver.

## Device support

The program scans `/sys/class/hidraw`, matches USB ID `3402:0406`, parses each HID report descriptor, and accepts only the vendor collection with Usage Page `0xFF01`, Usage `0x01`, and Feature Report ID `0x07`. It therefore rejects the AW5D keyboard collection and does not depend on a fixed `/dev/hidrawN` number.

Every refresh sends pages 0–4 as separate Feature reports, 15 ms apart. Onyx hardware testing confirmed that the default 64-byte reports work through Linux hidraw. `--report-length 65` remains available for comparison with the original proof of concept. The direct ioctl encoding targets Onyx's x86_64 Linux ABI (and other architectures using the asm-generic ioctl layout).

## Verified hardware behavior

On December 12, 2026, the program was tested on Onyx against USB device `3402:0406` at `/dev/hidraw8`. This command activated the panel and displayed the requested values correctly:

```sh
sudo python3 aw5d.py --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug
```

Observed output was **46 °C**, **46%**, and **2468 MHz**. The green, orange, and blue gauges visibly showed 3, 4, and 4 bars respectively, and the fan icon animation ran at an apparent speed of 1–2. Running before installation as an ordinary user correctly failed with `Permission denied`; installing the udev rule is the intended non-root access path.

## Quick bench test

Run this from the project directory as a user that can open the AW5D hidraw node:

```sh
python3 aw5d.py --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug
```

If the device currently requires the original Onyx buffer length:

```sh
python3 aw5d.py --once --report-length 65 --temperature 46 --load 46 --clock-mhz 2468
```

The program still validates a path supplied with `--device`:

```sh
python3 aw5d.py --once --device /dev/hidraw3 --temperature 46 --load 46 --clock-mhz 2468
```

## Install on Fedora

Review the files in `packaging/`, then install as root:

```sh
sudo sh install.sh
```

The installer:

1. creates a locked `aw5d` system user and group;
2. installs `/usr/local/bin/aw5d`;
3. installs a udev rule limited to `3402:0406`, USB interface `01`;
4. installs and starts `aw5d.service`.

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
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s tests -v
```

The tests cover descriptor selection, discovery, golden report bytes, clamping, gauge scaling, page order, `/proc/stat` parsing, and fixture-backed telemetry reads.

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
- [`docs/plans/2026-12-13-finish-aw5d-linux-service.md`](docs/plans/2026-12-13-finish-aw5d-linux-service.md) records the implementation plan.

## Origin

The field map follows the research in [`docs/protocol.md`](docs/protocol.md) and compatible layouts published by HYTE Nexus and RigHelper. Those external projects retain their own licenses. No license has been assigned to this implementation.
