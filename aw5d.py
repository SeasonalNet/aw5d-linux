#!/usr/bin/env python3
"""Userspace telemetry service for the AW5D Levelplay display (3402:0406)."""

from __future__ import annotations

import argparse
import fcntl
import logging
import os
import signal
import statistics
import threading
import time
from collections.abc import Callable, Iterator, Sequence
from pathlib import Path

VID = 0x3402
PID = 0x0406
USAGE_PAGE = 0xFF01
USAGE = 0x01
REPORT_ID = 0x07
DEFAULT_REPORT_LENGTH = 64
DEFAULT_CYCLE_SECONDS = 1.05
INTER_FRAME_SECONDS = 0.015
CPU_HWMON_DRIVERS = {"coretemp", "k10temp", "zenpower"}

LOG = logging.getLogger("aw5d")


class Aw5dError(RuntimeError):
    pass


class DeviceNotFound(Aw5dError):
    pass


class TelemetryUnavailable(Aw5dError):
    pass


def _hid_items(descriptor: bytes) -> Iterator[tuple[int, int, bytes]]:
    """Yield (type, tag, payload) for short and long HID descriptor items."""
    offset = 0
    while offset < len(descriptor):
        prefix = descriptor[offset]
        offset += 1
        if prefix == 0xFE:
            if offset + 2 > len(descriptor):
                raise ValueError("truncated HID long item")
            size = descriptor[offset]
            tag = descriptor[offset + 1]
            offset += 2
            if offset + size > len(descriptor):
                raise ValueError("truncated HID long item payload")
            yield 3, tag, descriptor[offset : offset + size]
            offset += size
            continue

        size_code = prefix & 0x03
        size = 4 if size_code == 3 else size_code
        item_type = (prefix >> 2) & 0x03
        tag = (prefix >> 4) & 0x0F
        if offset + size > len(descriptor):
            raise ValueError("truncated HID short item")
        yield item_type, tag, descriptor[offset : offset + size]
        offset += size


def _item_value(payload: bytes) -> int:
    return int.from_bytes(payload, "little", signed=False)


def descriptor_matches_aw5d(descriptor: bytes) -> bool:
    """Return whether a descriptor contains Feature 7 in the FF01/01 collection."""
    usage_page = 0
    report_id = 0
    local_usages: list[int] = []
    collections: list[tuple[int, int | None]] = []
    globals_stack: list[tuple[int, int]] = []

    try:
        for item_type, tag, payload in _hid_items(descriptor):
            value = _item_value(payload)
            if item_type == 1:  # Global
                if tag == 0:  # Usage Page
                    usage_page = value
                elif tag == 8:  # Report ID
                    report_id = value
                elif tag == 10:  # Push
                    globals_stack.append((usage_page, report_id))
                elif tag == 11 and globals_stack:  # Pop
                    usage_page, report_id = globals_stack.pop()
            elif item_type == 2:  # Local
                if tag == 0:  # Usage
                    local_usages.append(value)
            elif item_type == 0:  # Main
                if tag == 10:  # Collection
                    collections.append((usage_page, local_usages[-1] if local_usages else None))
                elif tag == 12:  # End Collection
                    if collections:
                        collections.pop()
                elif tag == 11:  # Feature
                    in_display_collection = any(page == USAGE_PAGE and usage == USAGE for page, usage in collections)
                    if in_display_collection and report_id == REPORT_ID:
                        return True
                local_usages.clear()
    except ValueError:
        return False
    return False


def _parse_uevent(path: Path) -> dict[str, str]:
    result: dict[str, str] = {}
    for line in path.read_text(encoding="ascii", errors="replace").splitlines():
        key, separator, value = line.partition("=")
        if separator:
            result[key] = value
    return result


def _matches_usb_id(uevent: dict[str, str]) -> bool:
    fields = uevent.get("HID_ID", "").split(":")
    if len(fields) != 3:
        return False
    try:
        return int(fields[1], 16) == VID and int(fields[2], 16) == PID
    except ValueError:
        return False


def discover_device(
    sys_class: Path = Path("/sys/class/hidraw"),
    dev_root: Path = Path("/dev"),
    requested: Path | None = None,
) -> Path:
    """Find the AW5D vendor collection and reject its keyboard collection."""
    requested_name = requested.name if requested is not None else None
    for entry in sorted(sys_class.glob("hidraw*")):
        if requested_name is not None and entry.name != requested_name:
            continue
        device = entry / "device"
        try:
            uevent = _parse_uevent(device / "uevent")
            descriptor = (device / "report_descriptor").read_bytes()
        except (FileNotFoundError, PermissionError, OSError):
            continue
        if _matches_usb_id(uevent) and descriptor_matches_aw5d(descriptor):
            node = dev_root / entry.name
            if not node.exists():
                continue
            if requested is None:
                return node
            try:
                if requested.exists() and requested.samefile(node):
                    return requested
            except OSError:
                continue
    if requested is not None:
        raise DeviceNotFound(f"{requested} is not the AW5D telemetry interface")
    raise DeviceNotFound("AW5D telemetry interface 3402:0406 FF01/01 Feature-7 not found")


def notches(value: int, minimum: int, maximum: int, count: int) -> int:
    if value <= 0 or maximum <= minimum:
        return 0
    scaled = (value - minimum) / (maximum - minimum) * count
    # C# Math.Round uses banker's rounding, as does Python round().
    return max(1, min(count, round(scaled)))


def _write_digits(frame: bytearray, start: int, value: int, digits: int) -> None:
    value = max(0, min((10**digits) - 1, value))
    for index in range(start + digits - 1, start - 1, -1):
        frame[index] = value % 10
        value //= 10


def build_cycle(temp_c: int, load_pct: int, clock_mhz: int, report_length: int = DEFAULT_REPORT_LENGTH) -> list[bytes]:
    if report_length not in (64, 65):
        raise ValueError("report length must be 64 or 65 bytes")
    frames = [bytearray(report_length) for _ in range(5)]
    for page, frame in enumerate(frames):
        frame[0] = REPORT_ID
        frame[1] = page

    _write_digits(frames[0], 3, temp_c, 2)
    frames[0][5] = (max(0, min(99, load_pct)) // 10) << 4
    frames[0][7] = notches(temp_c, 20, 90, 12)

    _write_digits(frames[1], 3, load_pct, 2)
    frames[1][6] = notches(load_pct, 0, 100, 6)
    frames[1][7] = 0x01

    frames[2][3] = 0x02
    frames[2][4] = 0x04

    _write_digits(frames[3], 2, clock_mhz, 4)
    frames[3][6] = notches(clock_mhz, 800, 5000, 9)

    frames[4][3] = 0x09
    frames[4][4] = 0x09
    frames[4][6] = 0x01
    return [bytes(frame) for frame in frames]


def _iowr_h(number: int, length: int) -> int:
    return 0xC0000000 | ((length & 0x3FFF) << 16) | (0x48 << 8) | number


class HidFeatureTransport:
    def __init__(self, path: Path, report_length: int) -> None:
        self.path = path
        self.report_length = report_length
        self.fd = os.open(path, os.O_RDWR | os.O_CLOEXEC)

    def set_feature(self, report: bytes) -> None:
        if len(report) != self.report_length or report[0] != REPORT_ID:
            raise ValueError("invalid AW5D feature report")
        fcntl.ioctl(self.fd, _iowr_h(0x06, len(report)), bytearray(report), True)

    def close(self) -> None:
        if self.fd >= 0:
            os.close(self.fd)
            self.fd = -1

    def __enter__(self) -> HidFeatureTransport:
        return self

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc_value: BaseException | None,
        traceback: object | None,
    ) -> None:
        self.close()


def write_cycle(
    transport: HidFeatureTransport,
    frames: Sequence[bytes],
    wait: Callable[[float], bool] | None = None,
) -> bool:
    """Write all five pages; return False if an interruptible wait was stopped."""
    if len(frames) != 5:
        raise ValueError("an AW5D cycle must contain five pages")
    for index, frame in enumerate(frames):
        transport.set_feature(frame)
        if index != len(frames) - 1:
            if wait is None:
                time.sleep(INTER_FRAME_SECONDS)
            elif wait(INTER_FRAME_SECONDS):
                return False
    return True


def parse_proc_stat(line: str) -> tuple[int, int]:
    fields = line.split()
    if not fields or fields[0] != "cpu" or len(fields) < 5:
        raise ValueError("invalid aggregate /proc/stat CPU line")
    try:
        values = [int(value) for value in fields[1:]]
    except ValueError as error:
        raise ValueError("non-numeric aggregate /proc/stat CPU field") from error
    idle = values[3] + (values[4] if len(values) > 4 else 0)
    # guest and guest_nice are already included in user and nice by the kernel.
    return sum(values[:8]), idle


class CpuTelemetry:
    def __init__(
        self,
        hwmon_root: Path = Path("/sys/class/hwmon"),
        cpu_root: Path = Path("/sys/devices/system/cpu"),
        proc_stat: Path = Path("/proc/stat"),
        proc_cpuinfo: Path = Path("/proc/cpuinfo"),
    ) -> None:
        self.hwmon_root = hwmon_root
        self.cpu_root = cpu_root
        self.proc_stat = proc_stat
        self.proc_cpuinfo = proc_cpuinfo
        self._previous_cpu: tuple[int, int] | None = None

    def _temperature(self) -> int:
        readings: list[float] = []
        for hwmon in self.hwmon_root.glob("hwmon*"):
            try:
                driver = (hwmon / "name").read_text().strip()
            except (FileNotFoundError, PermissionError, OSError):
                continue
            if driver not in CPU_HWMON_DRIVERS:
                continue
            for input_path in hwmon.glob("temp*_input"):
                try:
                    value = int(input_path.read_text().strip()) / 1000
                except (ValueError, FileNotFoundError, PermissionError, OSError):
                    continue
                if 0 < value < 150:
                    readings.append(value)
        if not readings:
            raise TelemetryUnavailable("no supported CPU temperature sensor found in hwmon")
        return round(max(readings))

    def _load(self) -> int:
        first_line = self.proc_stat.read_text().splitlines()[0]
        current = parse_proc_stat(first_line)
        previous, self._previous_cpu = self._previous_cpu, current
        if previous is None:
            return 0
        total_delta = current[0] - previous[0]
        idle_delta = current[1] - previous[1]
        if total_delta <= 0:
            return 0
        return max(0, min(100, round((total_delta - idle_delta) * 100 / total_delta)))

    def _clock_mhz(self) -> int:
        values: list[float] = []
        for path in self.cpu_root.glob("cpu[0-9]*/cpufreq/scaling_cur_freq"):
            try:
                value = int(path.read_text().strip()) / 1000
            except (ValueError, FileNotFoundError, PermissionError, OSError):
                continue
            if value > 0:
                values.append(value)
        if not values:
            try:
                for line in self.proc_cpuinfo.read_text().splitlines():
                    if line.lower().startswith("cpu mhz"):
                        values.append(float(line.split(":", 1)[1].strip()))
            except (ValueError, FileNotFoundError, PermissionError, OSError):
                pass
        if not values:
            raise TelemetryUnavailable("no CPU frequency source found")
        return round(statistics.fmean(values))

    def read(self) -> tuple[int, int, int]:
        return self._temperature(), self._load(), self._clock_mhz()


class Aw5dService:
    def __init__(
        self,
        telemetry: CpuTelemetry,
        report_length: int,
        cycle_seconds: float,
        requested_device: Path | None,
        overrides: tuple[int | None, int | None, int | None],
    ) -> None:
        self.telemetry = telemetry
        self.report_length = report_length
        self.cycle_seconds = cycle_seconds
        self.requested_device = requested_device
        self.overrides = overrides
        self.stop = threading.Event()
        self.transport: HidFeatureTransport | None = None

    def _reading(self) -> tuple[int, int, int]:
        temp_override, load_override, clock_override = self.overrides
        temperature = temp_override if temp_override is not None else self.telemetry._temperature()
        load = load_override if load_override is not None else self.telemetry._load()
        clock = clock_override if clock_override is not None else self.telemetry._clock_mhz()
        return temperature, load, clock

    def _connect(self) -> None:
        path = discover_device(requested=self.requested_device)
        self.transport = HidFeatureTransport(path, self.report_length)
        LOG.info("connected to %s using %d-byte feature reports", path, self.report_length)

    def _disconnect(self) -> None:
        if self.transport is not None:
            self.transport.close()
            self.transport = None

    def run_once(self) -> None:
        if self.overrides[1] is None:
            self.telemetry._load()
            self.stop.wait(0.25)
        reading = self._reading()
        self._connect()
        if self.transport is None:
            raise DeviceNotFound("AW5D connection closed during startup")
        try:
            write_cycle(self.transport, build_cycle(*reading, self.report_length))
            LOG.info("sent temperature=%dC load=%d%% clock=%dMHz", *reading)
        finally:
            self._disconnect()

    def run(self) -> None:
        retry_at = 0.0
        retry_seconds = 1.0
        while not self.stop.is_set():
            cycle_started = time.monotonic()
            if self.transport is None and cycle_started >= retry_at:
                try:
                    self._connect()
                except (DeviceNotFound, PermissionError, OSError) as error:
                    LOG.warning("device unavailable: %s; retrying in %.0fs", error, retry_seconds)
                    retry_at = cycle_started + retry_seconds
                    retry_seconds = min(30.0, retry_seconds * 2)

            if self.transport is not None:
                try:
                    reading = self._reading()
                    frames = build_cycle(*reading, self.report_length)
                except (TelemetryUnavailable, OSError, ValueError) as error:
                    LOG.warning("telemetry unavailable: %s", error)
                else:
                    try:
                        if not write_cycle(self.transport, frames, self.stop.wait):
                            break
                        retry_seconds = 1.0
                        LOG.debug("temperature=%dC load=%d%% clock=%dMHz", *reading)
                    except OSError as error:
                        LOG.warning("AW5D write failed: %s", error)
                        self._disconnect()
                        retry_at = time.monotonic() + retry_seconds
                        retry_seconds = min(30.0, retry_seconds * 2)

            remaining = self.cycle_seconds - (time.monotonic() - cycle_started)
            if remaining > 0:
                self.stop.wait(remaining)
        self._disconnect()


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--once", action="store_true", help="send one five-page cycle and exit")
    parser.add_argument("--device", type=Path, help="specific hidraw node; its descriptor is still validated")
    parser.add_argument("--report-length", type=int, choices=(64, 65), default=64)
    parser.add_argument("--interval", type=float, default=DEFAULT_CYCLE_SECONDS, help="cycle period in seconds")
    parser.add_argument("--temperature", type=int, help="override CPU temperature (useful for bench tests)")
    parser.add_argument("--load", type=int, help="override CPU load percentage")
    parser.add_argument("--clock-mhz", type=int, help="override CPU clock")
    parser.add_argument("--log-level", choices=("debug", "info", "warning", "error"), default="info")
    return parser


def main(argv: Sequence[str] | None = None) -> int:
    args = _parser().parse_args(argv)
    if args.interval < 0.1:
        raise SystemExit("--interval must be at least 0.1 seconds")
    logging.basicConfig(level=getattr(logging, args.log_level.upper()), format="%(levelname)s: %(message)s")
    service = Aw5dService(
        CpuTelemetry(),
        args.report_length,
        args.interval,
        args.device,
        (args.temperature, args.load, args.clock_mhz),
    )

    def stop_service(_signum: int, _frame: object) -> None:
        service.stop.set()

    signal.signal(signal.SIGTERM, stop_service)
    signal.signal(signal.SIGINT, stop_service)
    try:
        if args.once:
            service.run_once()
        else:
            service.run()
    except (Aw5dError, PermissionError, OSError, ValueError) as error:
        LOG.error("%s", error)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
