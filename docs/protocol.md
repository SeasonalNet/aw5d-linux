# AW5D display protocol notes

**Device:** ShineTek iBUYPOWER Liquid Cooling (AW5D), Levelplay variant, USB `3402:0406`  
**Test system:** Onyx, Fedora Linux. Hardware observations are from the December 2 and December 12, 2026 bench tests.  
**Status:** The original Python userspace implementation activated the display and correctly rendered CPU temperature, load, and clock using 64-byte Linux hidraw Feature reports. The Go port was also validated directly as root on Onyx on December 12 and renders the same values. Packaged udev/service installation and longer lifecycle testing remain pending.

## 1. Find the telemetry interface

The AW5D exposes more than one HID interface under the same USB ID. Onyx's descriptor dump showed:

| USB interface | Observed node | Descriptor | Role |
|---|---|---|---|
| 0 | `/dev/hidraw2` | Generic Desktop / Keyboard | Not the display interface. An early capture showed writes going here without updating the display. |
| 1 | `/dev/hidraw3` | Vendor Usage Page `0xFF01`, Usage `0x01`, Feature Report ID `0x07` | Display telemetry. Switching to this interface woke the panel. |

Discover the node from the USB ID and the HID collection/report descriptor. The `hidraw` number can change. A reply to GET_FEATURE for report 7 alone was not a reliable discriminator in the early tests. The unprivileged helper also failed discovery in one run where the privileged path worked; check node and descriptor permissions before debugging packets.

Relevant descriptor markers from the dump: `06 01 ff 09 01` (vendor page and usage), and `85 07` (Report ID 7). A reusable driver should validate the usage and Feature report together rather than hardcode an instance path.

[Onyx descriptor dump](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=e4c9fb51-b1cc-489b-b455-758c9f7c3b67) · [Interface diagnosis](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=cfc713f9-b5a1-44e7-a488-fc6324d9c78d)

## 2. Framing and refresh

- **Transport:** HID Feature reports, not keyboard output, interrupt output, or a custom kernel driver. On Linux use `HIDIOCSFEATURE` for writes and `HIDIOCGFEATURE` for reads. OEM static analysis found the corresponding Windows HID feature calls.
- **Buffer:** The original Onyx proof of concept submitted a **65-byte userspace buffer**, starting with report ID `07`, followed by the page selector and its fields. HYTE and RigHelper construct **64-byte arrays** that also start with `07`. The December 12 service test confirmed that 64-byte buffers work on Onyx through `/dev/hidraw8`; 64 bytes are now the implementation default, while 65-byte mode remains available for comparison.
- **USB setup:** The captured early write was a HID class/interface SET_REPORT (`bmRequestType=0x21`, `bRequest=0x09`, `wValue=0x0307`). Its `wIndex=0` exposed the wrong-interface bug. The display collection was on interface 1.
- **Refresh cycle:** Send pages `00`, `01`, `02`, `03`, `04`, in order, as five separate Report-7 writes. OEM disassembly shows about 10 ms between pages and about a second after the last one. Public implementations also use a roughly one-second cycle with 15 ms inter-frame spacing. Preserve all five pages for now; the minimum required subset and exact timeout were not isolated on Onyx.
- **Probe:** The proof of concept's Feature-7 read, including after its initialization probe, returned `07 00 10 00 00 00 00 00 07 00 10 00 00 00 00 00 …`. The OEM helper interprets bytes 1–2 as big-endian `0x0010`, likely a revision. The response stayed unchanged across telemetry writes. Don't treat it as a live temperature readback, or assume the probe is required to wake the unit.

**Offset convention:** All byte offsets below are zero-based from the host report buffer. Byte 0 is the report ID; byte 1 is the page. “Low nibble” means bits 3:0 of that byte.

## 3. Page map

| Page / bytes | Function | Confidence |
|---|---|---|
| P0 numeric field; candidate b3–b4 low nibbles | Large central temperature in °C; tens then ones in HYTE's encoder | Onyx confirmed the field and visible °C. Exact byte-by-byte isolation on Onyx is still pending. |
| P0 b5 high nibble | Copy of load tens per HYTE; not the primary visible load digits | Reference implementation only. |
| P0 b6 high / low nibbles | OEM `device_type` / `tempe_type` flags | OEM packing found in static analysis; neither tested toggle changed the targeted presentation on Onyx. |
| P0 b7 low nibble | Blue rim arc; 0–12 notch range | Onyx located the control. HYTE maps temperature to the arc. |
| P1 numeric field; candidate b3–b4 low nibbles | Lower-left load percentage; tens then ones in HYTE's encoder | Onyx confirmed the field. Exact byte-by-byte isolation on Onyx is still pending. HYTE clamps the two-digit value to 99. |
| P1 b6 low nibble | Green track; 0–6 notches | Onyx located the control. HYTE maps load to the track. |
| P1 b7 | `01` in the captured/example stream and reference encoder | Meaning unresolved. |
| P2 | Part of the five-page stream; HYTE emits b3=`02`, b4=`04` | No isolated Onyx display effect established; retain the page. |
| P3 b2–b5 low nibbles | Four decimal **MHz** digits, most significant first | Confirmed on Onyx. The rendered clock is not fan RPM. |
| P3 b6 low nibble | Orange track; 0–9 notches | Onyx located the control. HYTE maps clock to the track. |
| P4 b6 | Fan icon animation | Onyx observed `0` stopped and `1` through `4` increasingly fast. Animation is not fan or pump control. |
| P4 other bytes | Kept in the refresh cycle; HYTE emits b3=`09`, b4=`09`, with b6 fixed at `01` | Other fields and any commit role are unverified on Onyx. Do not interpret these bytes as the visible clock. |

The notch counts are wire values, not percentages. The public mapping selects them on the host from temperature, load and clock; matching every OEM threshold was not verified on Onyx. OEM static analysis also found candidate fan animation bucket thresholds at 1350, 1900 and 2450 RPM (positive values step through 1–4; zero maps to 0). Onyx verified the resulting animation states, not the RPM-to-bucket thresholds themselves.

## 4. Bench fixture and observed results

The following is the **first eight bytes of each report** from the nonzero fixture in the test notes, not the full reports. Pad the rest of each host buffer with zeros as in the proof of concept.

```text
P0  07 00 12 34 56 78 01 23
P1  07 01 12 34 56 00 03 01
P2  07 02 12 34 56 00 00 00
P3  07 03 12 34 56 78 03 00
P4  07 04 01 02 03 04 03 00
```

Onyx rendered **46 °C, 46%, and 2468 MHz**. The `46` values are consistent with HYTE's b3–b4 low-nibble map, but shared patterns across pages make this fixture insufficient to prove those offsets by itself.

The clock lane was isolated with distinct high and low nibbles:

| P3 b2–b5 | High-nibble stream | Low-nibble stream | Observed MHz |
|---|---|---|---|
| `12 34 56 78` | 1357 | 2468 | 2468 |
| `19 38 57 76` | 1357 | 9876 | 9876 |
| `91 82 73 64` | 9876 | 1234 | 1234 |

The panel reads one decimal digit from each low nibble, not two visible digits from each byte. The high lane carried alternate data in the OEM layout, but its purpose was not verified on the panel.

The selector tests used the `91 82 73 64` clock pattern:

| P0 b6 A/B test | Result |
|---|---|
| `01 → 11 → 01` (change only `device_type`) | Clock displayed `1234 MHz` in all runs; no switch to the high lane. |
| `00 → 01` (change only `tempe_type`) | The °C glyph stayed lit. The test did not change the numeric temperature payload. |

This rules out those specific selector effects on the tested unit. It does not rule out other firmware variants or host-side GPU readings. RigHelper implements CPU/GPU/Hottest selection by choosing the sensor tuple on the host and feeding the same temperature, load, and clock fields. That is a useful reference for a Linux GPU option; it is not evidence of a distinct GPU glyph or layout working on Onyx. Keep Celsius until a different unit glyph is verified.

[Nonzero fixture and observation](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=7d1aea1d-4795-456b-af23-f35b75fc0258) · [CPU/GPU selector run](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=256be738-b9c0-459c-9874-de7aef916f91) · [Celsius/Fahrenheit selector run](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=8888db44-d1a0-48af-af7d-2e7f1ff9efcb)

## 5. December 12 service validation

The original Python implementation was exercised directly on Onyx with:

```sh
sudo python3 aw5d.py --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug
```

It discovered the display at `/dev/hidraw8`, connected using 64-byte Feature reports, activated the screen, and rendered **46 °C**, **46%**, and **2468 MHz** correctly. The visible green, orange, and blue gauges showed 3, 4, and 4 bars respectively. The fan icon animated at an apparent speed of 1–2.

Running the same command as an ordinary user before installing the udev rule failed with `Permission denied: '/dev/hidraw8'`, as expected. The packaged permission path still needs an installed-service test.

The Go port was validated the same way on December 12: `sudo ./aw5d --once --temperature 46 --load 46 --clock-mhz 2468 --log-level debug` discovered the display, logged the connection, and rendered **46 °C**, **46%**, and **2468 MHz** with matching gauges. As an ordinary user it failed with `ERROR: permission denied`, as expected.

## 6. Next validation pass

1. **Pin down temperature and load.** Hold the other four pages fixed; independently change one low nibble at a time at P0 b3/b4 and P1 b3/b4. Record temperature and percentage after each change. Repeat with high-nibble-only changes.
2. **Confirm the reference gauge mapping.** Sweep each track independently with the digits fixed. Record the visible track and bounds; verify host scaling separately from the count on the wire. The December 12 observations provide one confirmed point: 46 °C/load and 2468 MHz rendered 3/4/4 visible bars.
3. **Check installed and unattended behavior.** Confirm non-root access through the packaged udev rule, then record behavior after writes stop and across cold boot, suspend/resume, USB reset, and unplug/replug. Verify rediscovery if the `hidraw` number changes.
4. **Soak test live telemetry.** Run the service for several hours and compare displayed temperature, load, and clock with their source readings.

A first Fedora userspace service can use a narrowly scoped udev permission, validate the descriptor at runtime, and reconnect after USB removal/reset. Use `hwmon` for temperature, a `/proc/stat` delta for CPU load, and `cpufreq` for clock. Leave unverified fields at known fixture/reference values until tested; optional fan RPM would only be used to drive the icon. This protocol was exercised as **display telemetry only**. It does not establish pump, cooling, or fan speed control.

## 7. Linux implementation

This repository contains a self-contained Go service, descriptor-based hidraw discovery, Feature-report transport, CPU telemetry collection, udev/systemd packaging, tests, and bench overrides. It defaults to the physically confirmed 64-byte report path and retains a `--report-length 65` comparison option.

The automated tests validate discovery, complete packet bytes, clamping, round-to-even gauge scaling, page order, ioctl values, telemetry calculations, cancellation, and recovery behavior. The December 12 manual tests confirm the protocol and report path through both the predecessor implementation and the Go binary run directly as root; the installation, lifecycle, and soak tests in section 6 remain outstanding.

## References

- [Original Onyx protocol summary](https://chatgpt.com/c/6b0cb650-0360-83ea-87e2-c0dccaef8626?messageId=a764e1f9-2bd6-4d64-a64a-caa789cafa86)
- [HYTE Nexus: Levelplay page encoder](https://github.com/hello-nexus/nexus-service/blob/main/src/Peripherals/Aw5/Aw5Protocol.cs)
- [HYTE Nexus: Linux hidraw backend](https://github.com/hello-nexus/nexus-service/blob/main/src/Peripherals/Hid/LinuxHidDevice.cs)
- [RigHelper: exact-variant encoder](https://github.com/armando-andre/righelper/blob/main/src/RigHelper.Devices/Protocols/Aw5Protocol.cs) and [host-side sensor selection](https://github.com/armando-andre/righelper/blob/main/src/RigHelper.Devices/Lighting/CoolerScreenService.cs). RigHelper credits HYTE for the layout, so these are not two independent field maps.
