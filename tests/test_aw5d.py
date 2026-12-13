import importlib
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock

aw5d = importlib.import_module("aw5d")


DISPLAY_DESCRIPTOR = bytes.fromhex(
    "06 01 ff"  # Usage Page FF01
    "09 01"  # Usage 01
    "a1 01"  # Application Collection
    "85 07"  # Report ID 07
    "75 08"  # Report Size 8
    "95 3f"  # Report Count 63
    "b1 02"  # Feature
    "c0"
)

KEYBOARD_DESCRIPTOR = bytes.fromhex(
    "05 01"  # Generic Desktop
    "09 06"  # Keyboard
    "a1 01"
    "85 07"
    "75 08"
    "95 3f"
    "b1 02"
    "c0"
)


class DescriptorTests(unittest.TestCase):
    def test_accepts_feature_7_in_vendor_collection(self) -> None:
        self.assertTrue(aw5d.descriptor_matches_aw5d(DISPLAY_DESCRIPTOR))

    def test_rejects_keyboard_collection(self) -> None:
        self.assertFalse(aw5d.descriptor_matches_aw5d(KEYBOARD_DESCRIPTOR))

    def test_rejects_truncated_descriptor(self) -> None:
        self.assertFalse(aw5d.descriptor_matches_aw5d(b"\x06\x01"))

    def test_discovery_selects_only_display_interface(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            sys_class = root / "sys"
            dev_root = root / "dev"
            dev_root.mkdir()
            for name, descriptor in (("hidraw2", KEYBOARD_DESCRIPTOR), ("hidraw3", DISPLAY_DESCRIPTOR)):
                device = sys_class / name / "device"
                device.mkdir(parents=True)
                (device / "uevent").write_text("HID_ID=0003:00003402:00000406\n")
                (device / "report_descriptor").write_bytes(descriptor)
                (dev_root / name).touch()

            self.assertEqual(
                aw5d.discover_device(sys_class=sys_class, dev_root=dev_root),
                dev_root / "hidraw3",
            )
            fake_node = root / "other" / "hidraw3"
            fake_node.parent.mkdir()
            fake_node.touch()
            with self.assertRaises(aw5d.DeviceNotFound):
                aw5d.discover_device(sys_class=sys_class, dev_root=dev_root, requested=fake_node)


class ProtocolTests(unittest.TestCase):
    def test_known_cycle_layout(self) -> None:
        frames = aw5d.build_cycle(46, 46, 2468)
        self.assertEqual(len(frames), 5)
        self.assertTrue(all(len(frame) == 64 for frame in frames))
        self.assertEqual(frames[0][:8], bytes.fromhex("07 00 00 04 06 40 00 04"))
        self.assertEqual(frames[1][:8], bytes.fromhex("07 01 00 04 06 00 03 01"))
        self.assertEqual(frames[2][:8], bytes.fromhex("07 02 00 02 04 00 00 00"))
        self.assertEqual(frames[3][:8], bytes.fromhex("07 03 02 04 06 08 04 00"))
        self.assertEqual(frames[4][:8], bytes.fromhex("07 04 00 09 09 00 01 00"))

    def test_values_are_clamped_to_display_capacity(self) -> None:
        frames = aw5d.build_cycle(123, 100, 12345, report_length=65)
        self.assertEqual(len(frames[0]), 65)
        self.assertEqual(frames[0][3:5], b"\x09\x09")
        self.assertEqual(frames[1][3:5], b"\x09\x09")
        self.assertEqual(frames[3][2:6], b"\x09\x09\x09\x09")
        self.assertEqual(frames[0][7], 12)
        self.assertEqual(frames[1][6], 6)
        self.assertEqual(frames[3][6], 9)

    def test_notch_scaling(self) -> None:
        self.assertEqual(aw5d.notches(0, 20, 90, 12), 0)
        self.assertEqual(aw5d.notches(20, 20, 90, 12), 1)
        self.assertEqual(aw5d.notches(90, 20, 90, 12), 12)
        self.assertEqual(aw5d.notches(200, 20, 90, 12), 12)

    def test_linux_feature_ioctl_numbers(self) -> None:
        self.assertEqual(aw5d._iowr_h(0x06, 64), 0xC0404806)
        self.assertEqual(aw5d._iowr_h(0x06, 65), 0xC0414806)

    def test_write_cycle_sends_pages_in_order(self) -> None:
        transport = Mock()
        frames = aw5d.build_cycle(46, 46, 2468)
        waits: list[float] = []
        self.assertTrue(aw5d.write_cycle(transport, frames, lambda delay: waits.append(delay) or False))
        self.assertEqual([call.args[0][1] for call in transport.set_feature.call_args_list], list(range(5)))
        self.assertEqual(waits, [aw5d.INTER_FRAME_SECONDS] * 4)


class TelemetryTests(unittest.TestCase):
    def test_proc_stat_delta_inputs(self) -> None:
        self.assertEqual(aw5d.parse_proc_stat("cpu  100 20 30 400 10 2 3 4 0 0"), (569, 410))
        self.assertEqual(aw5d.parse_proc_stat("cpu  100 0 0 900 0 0 0 0 100 0"), (1000, 900))

    def test_cpu_telemetry_reads_hwmon_load_and_frequency(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            hwmon = root / "hwmon" / "hwmon0"
            cpufreq = root / "cpu" / "cpu0" / "cpufreq"
            hwmon.mkdir(parents=True)
            cpufreq.mkdir(parents=True)
            (hwmon / "name").write_text("coretemp\n")
            (hwmon / "temp1_input").write_text("46500\n")
            (cpufreq / "scaling_cur_freq").write_text("2468000\n")
            proc_stat = root / "stat"
            proc_stat.write_text("cpu 100 0 50 850 0 0 0 0\n")
            telemetry = aw5d.CpuTelemetry(
                hwmon_root=root / "hwmon",
                cpu_root=root / "cpu",
                proc_stat=proc_stat,
                proc_cpuinfo=root / "missing-cpuinfo",
            )
            self.assertEqual(telemetry.read(), (46, 0, 2468))
            proc_stat.write_text("cpu 120 0 60 920 0 0 0 0\n")
            self.assertEqual(telemetry.read(), (46, 30, 2468))


if __name__ == "__main__":
    unittest.main()
