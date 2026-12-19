# P-touch discovery, status and printing

The Go CLI validates Classic addresses and decodes Brother status frames. The macOS
bridge uses cgo and Objective-C on the main thread for the native run loop.
The CLI handles one operation per invocation. The MCP server accepts repeated
calls. `discover` checks paired devices and runs a Classic inquiry.
Use `discover --ble` to include BLE diagnostics. A BLE identifier cannot address an
RFCOMM channel. A Brother company identifier alone cannot identify the model.

## Build identity

The CLI and MCP initialization share one version. An explicit linker value
(`-ldflags "-X main.version=0.1.0"` for a future v0.1.0 build) takes precedence
over the Go module version without its leading v. Unversioned builds report
`0.1.0-dev`. The CLI and MCP interfaces may change before release.

`version --json` and MCP `list_printers.build` describe compiled transports.
The model table describes driver support independently of the libusb tag.
Neither source guarantees that a printer is connected or ready.

## Model profiles

PT-P910BT is the offline default and the only model tested on hardware.
Other profiles are experimental. Use `--model` or MCP `model` to constrain automatic selection. A model name accepts
either case and an optional `PT-` prefix. Use `ptoucher models` for the
local catalog. A zero maximum interval means the printer has no supported
native interval command. Ordinary full cuts remain available.

### Printer connection support

`ptoucher models` and MCP `list_printers` use the same five values.
They describe each link between ptoucher and the printer, independently
of connected devices, USB build tags, and the client's MCP transport.

| Model | USB | Bluetooth | Network | Standard dpi | Max tape | Half cut | Native interval |
| --- | --- | --- | --- | ---: | ---: | --- | --- |
| PT-P910BT | verified | verified | unsupported | 360 | 36 mm | Yes | 1–255 |
| PT-P900 | experimental | unsupported | unsupported | 360 | 36 mm | Yes | 1–255 |
| PT-P900W | experimental | unsupported | experimental | 360 | 36 mm | Yes | 1–255 |
| PT-P950NW | experimental | experimental | experimental | 360 | 36 mm | Yes | 1–255 |
| PT-P710BT | experimental | unimplemented | unsupported | 180 | 24 mm | No | None |
| PT-P750W | offline_only | unsupported | experimental | 180 | 24 mm | Yes | 1–99 |
| PT-E550W | offline_only | unsupported | experimental | 180 | 24 mm | Yes | 1–99 |
| PT-P700 | experimental | unsupported | unsupported | 180 | 24 mm | No | None |
| PT-H500 | experimental | unsupported | unsupported | 180 | 24 mm | No | None |
| PT-E500 | experimental | unsupported | unsupported | 180 | 24 mm | No | None |

- `verified` means status and printing have worked on physical hardware.
- `experimental` means live access is implemented and awaits hardware tests.
- `offline_only` allows preview and planning without live status or printing.
- `unimplemented` means the printer has the interface but ptoucher lacks a driver for it.
- `unsupported` means the printer lacks that interface.

Network covers direct Ethernet or Wi-Fi printing. Streamable HTTP connects
a client to the MCP server. The printer link is independent of the MCP transport. The [PT-P900W](https://support.brother.com/g/b/spec.aspx?c=us&lang=en&prod=p900weus),
[PT-P750W](https://www.brother.co.jp/product/labelprinter/ptp750w/index.aspx)
and [PT-E550W](https://support.brother.com/g/b/spec.aspx?c=gb&lang=en&prod=e550weuk)
have Wi-Fi. The [PT-P950NW](https://support.brother.com/g/b/spec.aspx?c=us&lang=en&prod=p950nweus)
also has Ethernet. Its Bluetooth profile requires the optional adapter and
a paired or explicit address. The [PT-P710BT](https://www.brother.co.jp/product/labelwriter/ptp710bt/spec/index.aspx)
offers Bluetooth for mobile devices. Its ptoucher profile uses USB only.

### Selecting a profile

```sh
./ptoucher models
./ptoucher preview --model PT-P710BT --width 12 Cable > preview.png
./ptoucher print --model PT-P900W --dry-run --half-cut --copies 2 A :: B
./ptoucher print --model PT-P710BT --dry-run --copies 2 A B
```

Use `./ptoucher status --model PT-P710BT --usb` only with an idle printer.
For MCP use the same model for `get_status`, `preview_label` and `plan_print`.
For example, plan with `{"model":"PT-P710BT","widthMm":12,"labels":[{"text":"Cable"}]}`.
The plan binds the selected profile to the encoded bytes. Offline-only
links return an empty plan ID and cannot open a device. Unsupported
widths, half cuts, intervals and transports produce an error.

The three references below define the TZe geometry in section 2, command
lists in section 3, status and command fields in section 4 and USB IDs in
Appendix A. Profiles target standard resolution and continuous TZe tape.
The 180 dpi profiles use laminated or non-laminated media only. There is
no heat-shrink tube, die-cut or high-resolution mode.

## Upstream constraints & workarounds

- [PT-P900 series](https://download.brother.com/welcome/docp100407/cv_ptp900_eng_raster_102.pdf#page=28)
  uses 70-byte rows and a dedicated last-page marker. The PT-P900W table
  lists both the character `o` and the inconsistent hex value `69h`.
  Accept either only for PID 2085 and require a consistent session header.
  [PT-P950NW Bluetooth](https://www.brother.co.jp/product/labelprinter/ptp950nw/spec/index.aspx)
  requires the optional adapter, a matching name and a cached SPP service.
- [PT-P710BT, PT-P750W and PT-E550W](https://download.brother.com/welcome/docp100064/cv_pte550wp750wp710bt_eng_raster_102.pdf#page=26)
  use 16-byte `G` rows. The command list excludes `ESC i S` on PT-P750W
  and PT-E550W, so keep their USB links offline to preserve media checks. It excludes
  `ESC i A` on PT-P710BT. The status table omits the PT-P710BT model code.
  Require USB PID 20af and a printable code distinct from all other known
  profiles, then pin it for the connection. Verify the byte on hardware
  before tightening this rule. Bluetooth is disabled for this profile.
- [PT-P700, PT-H500 and PT-E500](https://download.brother.com/welcome/docp000771/cv_pth500p700e500_eng_raster_111.pdf#page=26)
  require lowercase `g` rows and omit both `ESC i !` and `ESC i A`.
  Both 180 dpi families use 100 invalidation bytes and page flags 0/1.
  Raster mode selection can persist until power-off on multimode printers.

- [IOBluetoothDeviceInquiry](https://developer.apple.com/documentation/iobluetooth/iobluetoothdeviceinquiry)
  can yield partial results before completion. On macOS 27.2.1 an inquiry
  returned a matching unpaired printer even when the completion deadline
  expired. Print partial results and signal incomplete scans with exit code 1.
- [Brother Raster Command Reference, section 4](https://download.brother.com/welcome/docp100407/cv_ptp900_eng_raster_102.pdf#page=27)
  disallows status requests while printing. Query only an idle printer.
  Send ESC i S on the Serial Port service and check the 32-byte response,
  including the model byte (0x78 on PT-P910BT). The status command never prints.

- [IOBluetoothDevice](https://developer.apple.com/documentation/iobluetooth/iobluetoothdevice)
  exposed a cached Serial Port service record. Read its channel number
  and use synchronous RFCOMM open. On macOS 27.2.1 a live SDP refresh
  timed out, the asynchronous prototype crashed after timeout and the tty
  returned no data. The synchronous path returned 32 bytes on channel 2
  after pairing. Immediate reopen sometimes failed with 0xe00002bc even
  between two Bluetooth status requests. Retry an RFCOMM open failure
  once after one second, only before any bytes have been written. Unpaired status access remains unverified.
  Repeated RFCOMM status calls in a single MCP process also triggered a
  native run loop crash. The server starts a fresh copy of itself for each
  Bluetooth operation. That worker holds one connection from the status
  check through all print groups. The server never replays a failed operation.

## Media and rendering

After any optional candidate queries, live USB and Bluetooth CLI printing opens one connection and sends one status request before
rendering. On those links MCP prepares a plan and checks the media before sending the plan.
Keep the cassette in place until all groups finish. An explicit
`--width` must match the cassette. Offline preview and dry runs default to 9 mm
and report that assumption on stderr. Pin the width to ensure the same
layout during live printing. Both `--length 0` and `lengthMm: 0` select
automatic length. Fixed lengths up to 1000 mm round to the nearest dot.
The 360 dpi raster uses the following dimensions from the
[Brother raster reference](https://download.brother.com/welcome/docp100407/cv_ptp900_eng_raster_102.pdf#page=24).

| Tape in mm | Printable dots | First pin |
| --- | --- | --- |
| 3.5 | 48 | 264 |
| 6 | 64 | 256 |
| 9 | 106 | 235 |
| 12 | 150 | 213 |
| 18 | 234 | 171 |
| 24 | 320 | 128 |
| 36 | 454 | 61 |

One PT-P910BT USB print on 36 mm black-on-white laminated tape returned
one completion and the receive phase. The 300 by 454 dot calibration image
combined a border, a 30 mm scale, a 10 mm square and text. Nominal length
was 25.12 mm including margins. Physical dimensions and centering await inspection.

At 180 dpi the head has 128 pins. For 3.5, 6, 9, 12, 18 and 24 mm tape,
printable heights are 24, 32, 50, 70, 112 and 128 dots respectively.
The corresponding starting pins are 52, 48, 39, 29, 8 and 0.

Laminated, non-laminated and flexible ID tapes use normal cut settings.
As a precaution, fabric and satin require `--special-tape`, which disables
cutting and rejects cut groups. The printer must be idle for status queries.

`preview [options] TEXT` emits one monochrome PNG of the printable area.
Use the same rendering options with `print`. Feed margins are outside the PNG.
The default font is UDEV Gothic Bold from ~/Library/Fonts or /Library/Fonts.
On 9 mm tape at 360 dpi a single line uses 48 and 96 dot cells. The default size scales
with tape width and line count. Use `--font FILE` for a TTF or OTF and
`--font-size DOTS` for an explicit size. Text is NFC normalized.
Supply an actual newline in a single argument for multiple lines.
Vertical mode stacks upright characters in columns from right to left.
Turn the strip clockwise to read. Vertical punctuation shaping is limited.

- `--rotate 90|180|270` rotates clockwise. Automatic text sizing can shrink
  rotated text to fit. An explicit size must fit.
- `--margin 1.5mm` sets each end (default 43 dots at 360 dpi, 21 at 180 dpi).
  `--length 50mm` specifies the nominal length including both margins.
  The CLI centers content, rejects overflow and limits each page to 1 m.
- `--frame`, `--invert` and `--dither` apply a border, inversion and
  Floyd-Steinberg dithering. `--mirror` uses the printer mirror flag
  and is simulated in preview.
- `--image` treats operands as PNG, JPEG or SVG paths. SVG needs
  `rsvg-convert` on PATH. Images scale proportionally to tape height.
- `--qr` uses medium error correction and four quiet modules per side.
  `--barcode` uses Code 128 with three dots per module. Verify the final
  printed code with a reader, especially on narrow tape.
- `--serial-count 5 --serial-start 10 --serial-step 2 'A-{n}'` expands
  one template. Start and step default to 1. Alternatively,
  `--csv data.csv '{name} {id}'` substitutes named columns from the header.
  Use `--csv -` to read CSV from stdin. Expanded values are literal data.

## Printing and cuts

`print [options] [TEXT ...]` accepts one label per argument or, without
text arguments, one per line of standard input. Options precede labels.
Only flags select a destination. A positional `usb` or MAC address is label
data. Use `--` before literal labels such as `-dry-run` and `::`. Option-like
arguments after the first label are rejected unless literal mode is active.
Standard input carries data and optional `::` separators, never options.
Invalid labels fail the entire batch before any print data is sent.

- `status`, `print` and `preview` share [printer selection](#printer-selection).
  Only `print` and `preview` take tape constraints.
- `--copies 2 A B` prints A, A, B, B. Limit the expanded job to 99 pages.
- Full cuts are the default. `--half-cut` requests half cuts between pages.
  `--no-final-cut` independently suppresses the final feed and cut.

- A standalone `::` argument or input line ends a group with a full cut.
  Use `--` before the labels to print it literally. Leading, adjacent and
  trailing separators are rejected.
- `--cut-between-labels` also ends a group when consecutive input strings
  differ. Copies stay together. Only the last group honors `--no-final-cut`.
- `print --offline --dry-run --half-cut A B :: C D` validates and renders all labels
  and lists the requested cuts without opening a printer connection.

- `--cut-every N` sets the model-specific native full-cut interval within
  each group. Add `--half-cut` for intermediate half cuts. The dry run
  shows requested cuts. Physical behavior still needs checking.
- USB and network default to raw raster data. Bluetooth defaults to TIFF PackBits
  with Z blank rows, including when the printer is selected automatically.
  Use `--compress` or `--compress=false` to override the default. Dry runs
  report the selected transport, compression mode, byte counts and preparation time.

USB and Bluetooth diagnostics on stderr show per-page and aggregate durations.
`transfer` measures synchronous writes. `completion_wait` runs from the end
of those writes to the completion notification. `ready_wait` measures the
remaining wait for the receive phase. Bluetooth skips this wait only on
the final page of the entire batch. `send+wait` covers sending all groups
and processing notifications. Connection setup, the initial media query,
rendering and teardown are outside that timer. Raw USB printing can overlap
transfer as described in [Brother section 5](https://download.brother.com/welcome/docp100407/cv_ptp900_eng_raster_102.pdf#page=46).
The measurements reflect host waits and do not isolate mechanical print time.

USB and Bluetooth use explicit byte offsets for variable-width pages.
On profiles supporting native intervals, equally spaced full cuts from `::` or
`--cut-between-labels` use one job with the equivalent native interval.
For example, `--half-cut --copies 2 A :: B` produces the same bytes as
`--half-cut --copies 2 --cut-every 2 A B`. The last group can be shorter
with either final cut setting. For example, `--half-cut A B :: C` uses
one job with interval 2 and requests half, full and full cuts. Irregular full cuts retain separate jobs.
Dry runs report the job count and interval (zero disables periodic cuts).
Prepare all jobs before sending. USB and Bluetooth stop on the first unconfirmed job.

Use `print --bluetooth ADDRESS --half-cut --no-final-cut --copies N TEXT`
to request half cuts between copies and leave the last label attached.

The first physical sample appeared high, so the raster offset changed
from 219 to 235 dots. Verify alignment on the physical tape.

Keep the USB interface or RFCOMM channel open from live status through all groups.
Between jobs, check the previous job's completion frame for a change
in tape width, type or explicitly required colors. This cannot detect a swap during rendering.
For intermediate pages, including the last page before a group boundary,
wait for completion and then the receive phase before sending the next
page, as specified in section 5.4 of the Brother reference. Never retry a write
automatically. Completion does not verify physical alignment or cutting.

## Tape estimates

`print --dry-run` reports estimates on stderr alongside the job count.
`plan_print` exposes the same values as numbers in structured content.

| CLI | MCP | Calculation |
| --- | --- | --- |
| nominal | nominalMm | Sum of page lengths including margins, converted from dots at the profile DPI |
| estimated-lead | estimatedLeadMm | 25 mm per encoded job |
| estimated-tape | estimatedTapeMm | Nominal length plus estimated lead |
| efficiency | efficiencyPercent | 100 times nominal length divided by estimated tape use |

[Brother's PT-P910BT FAQ](https://support.brother.com/g/b/faqend.aspx?c=us&faqid=faqp00001472_003&lang=en&pfs=1&prod=p910bteus)
estimates about 25 mm of initial feed for the first label in a continuous run.
Count one fresh start per job after cut optimization. Four 25.4 mm labels
in one job use an estimated 126.6 mm at 80.3% efficiency. Irregular groups
may require several jobs. Suppressing the final cut leaves the initial
estimate unchanged. A previous chain print can reduce the actual feed.
The estimate is a planning heuristic for other profiles and special media.
It does not measure remaining tape or account for manual feeds.

## Why USB defaults to raw and Bluetooth to PackBits

On 2026-12-19 we printed the same four labels on one PT-P910BT through a
local Streamable HTTP MCP server. Each run used 9 mm tape and two distinct
two-character Japanese labels in the order A, A, B, B. The printer received
one job with a full cut every two pages and half cuts in between. All four
runs returned four completion notifications. The input text is omitted for
privacy. Raster size and compression depend on the glyphs.

| Transport | Encoding | Bytes | Write (ms) | Completion wait (s) | Ready wait (ms) | Send + wait (s) | Print request (s) | Total (s) |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| USB | Raw | 58,766 | 373.630 | 16.325409 | 0.661 | 16.699884 | 16.728700 | 16.885656 |
| USB | PackBits | 11,898 | 132.774 | 17.730821 | 0.595 | 17.864270 | 17.892404 | 18.415499 |
| Bluetooth Classic | Raw | 58,766 | 113.135 | 19.290787 | 34.019 | 19.586484 | 21.306884 | 21.415543 |
| Bluetooth Classic | PackBits | 11,898 | 0.164 | 18.151473 | 21.145 | 18.283589 | 19.617936 | 19.807904 |

Write and wait columns sum the four page timings. Write measures time in
host write calls, so it cannot establish over-the-air throughput. The client
timed the complete `print_labels` round trip, including connection setup
and media verification. Total starts before launching a fresh server and
includes MCP initialization, tool and printer listing, planning and printing.
Both client timers stop at the print response, before session teardown.

PackBits reduced the payload by 79.8% on both transports. On USB it saved
241 ms in writes, but completion waits grew by 1.405 s. Raw finished
1.164 s sooner for the print request and 1.530 s sooner overall. On
Bluetooth, PackBits finished 1.689 s sooner for the print request and
1.608 s sooner overall. These results support keeping the existing defaults
for short text batches. The ranking within each transport also holds for
send + wait alone.

We ran each combination once. Connection latency, buffering and printer
state can vary. These timings cannot identify the cause of the wait
differences or predict results for wider tape and dense images. To compare
another workload, keep the labels and cuts fixed and set MCP `compress`
to `true` and `false` for each transport. Repeat runs before changing defaults.

## Experimental direct network printing

Use a fixed printer IP on a trusted LAN. RAW printing and SNMPv1 send
data in clear text, even when the client reaches MCP over HTTPS.
Replace the example address and check that the printer is idle.

```sh
./ptoucher status --model PT-P900W --network 192.0.2.10
./ptoucher print --dry-run --model PT-P900W --network 192.0.2.10 --width 12 Cable
./ptoucher mcp --network-printer PT-P900W=192.0.2.10
```

Remove `--dry-run` for an authorized print. Supply the model, a literal
unicast IP and the tape width. Network defaults to uncompressed raster
pending hardware measurements. Use `--compress` for PackBits.

The [Brother command FAQ](https://support.brother.com/g/s/es/dev/en/command/faq/index.html?c=eu_ot&comple=on&lang=en&navi=offall&redirect=on) specifies TCP port 9100 and lists
PT-P900W, PT-P950NW and PT-P750W for status OID
`1.3.6.1.4.1.2435.3.3.9.1.6.1.0`. These models require a successful
SNMPv1 GET on UDP 161 before printing. Set `PTOUCHER_SNMP_COMMUNITY`
on the sending host for a read community other than `public`. Expect a
32-byte octet string. Reject a mismatched model, busy printer, errors
or incompatible tape before opening TCP. PT-E550W is absent from the
FAQ status list. Verify the destination, idle state and standard laminated
or non-laminated tape manually. Status queries fail for this model.
After verification pass `--allow-unverified-media` for CLI printing or
`allowUnverifiedMedia: true` in the MCP plan. Otherwise MCP returns an
offline plan without a usable ID. Only PT-E550W network accepts this option.

Follow section 5.6 of the [360 dpi](https://download.brother.com/welcome/docp100407/cv_ptp900_eng_raster_102.pdf#page=52)
and [180 dpi](https://download.brother.com/welcome/docp100064/cv_pte550wp750wp710bt_eng_raster_102.pdf#page=49)
references. Disable automatic notifications with `ESC i ! 1` and stream
all groups over one TCP connection. Hold the network locks through preflight
and socket close. The printer may still be printing when the lock releases.
Check the device before any further requests. Never replay an uncertain job.

For stdio or HTTP, repeat `--network-printer MODEL=IP` for each permitted
target. Unconfigured pairs allow offline plans only. Example `plan_print` input

```json
{"model":"PT-P900W","transport":"network","address":"192.0.2.10","widthMm":12,"labels":[{"text":"Cable"}]}
```

A successful write reports `submitted` pages and `completionUnknown=true`.
`completed` stays zero. The zero completion and ready waits mean unavailable.
Transfer time covers host writes and close. Neither output nor cuts are
confirmed. Loopback tests cover all four profiles. Hardware remains unverified.

## Concurrent access

The CLI and MCP worker take nonblocking macOS `flock` locks through
disconnect, even if the MCP parent exits. All sessions and USB inventory
hold a shared lock on `/private/tmp/ptoucher.lock` to exclude older builds.
Additional lock files use a scope and SHA-256 digest in the same directory.
Keep the empty files in place. Closing the descriptors releases the locks.

After closing an RFCOMM channel, keep the locks for two more seconds
before returning to the CLI or MCP parent. On one PT-P910BT, USB status
immediately after Bluetooth identification timed out with zero bytes read.
The delay also applies to Bluetooth-only sessions and failed status exchanges
on an opened channel. It is outside the per-page transfer and completion timers.

CLI and stdio MCP automatic status both selected USB successfully after
the delay. In the reverse direction, both immediate Bluetooth opens needed
one retry after USB status. With a two-second gap, CLI received an incomplete
status reply and MCP needed an open retry. A five-second gap succeeded on
the first attempt in both clients. Each result is a single observation on
one device. USB close has no added delay.

On models with live Bluetooth support, USB device close records the
time before releasing the locks. Each macOS user atomically replaces
an empty marker per model under `/private/tmp`. Enumeration does not
update it. If recording fails, warn without changing the print result.

Before opening RFCOMM, take the identification or exclusive model lock
and wait for the remainder of five seconds since the latest marker
modification time across users. Cap the wait at five seconds even after
a clock change. The serial is unavailable until the channel opens, so
USB use of a different unit of the same model can also cause a wait.
The same rule applies to CLI, MCP workers and automatic identification.

On one PT-P910BT the measured wait requested before each Bluetooth
status query was as follows. Each cell represents one run. All six
queries succeeded on the first open.

| Gap after USB status | CLI | stdio MCP |
| --- | ---: | ---: |
| Immediate | 4.873 s | 4.991 s |
| 2 s | 2.885 s | 2.978 s |
| 6 s | 0 s | 0 s |

CLI USB followed by MCP automatic status waited 4.782 s before Bluetooth
identification. Subsequent CLI automatic status waited 4.823 s. Both
selected USB. Explicit USB selection avoids the Bluetooth query.

- Identified USB devices lock the model and case-sensitive unit serial
  together as one key. Distinct units can run concurrently across processes.
- PT-P910BT Classic sessions first lock the address and exclude USB for
  that model before sending any bytes. Acquire the same unit lock as USB
  before releasing this temporary restriction. If USB is already active,
  even a different PT-P910BT cannot start a new Classic query until USB
  closes. Lock acquisition never relies on cached identities.
- Unreadable or unexpected USB identity, experimental Bluetooth and LAN
  use exclusive model locks. LAN also locks the IP. Model detection
  reserves the supported SNMP models for the duration of the query.
- A conflict returns `printer busy`. A submitted MCP plan is still consumed.
  One MCP server still serializes its calls. Offline work and Bluetooth
  discovery take no locks. Restart older servers after upgrading.

Other applications, phones and other computers do not participate.
Avoid overlapping their jobs or queries with ptoucher. After an interruption,
check that the printer has actually stopped before requesting status.
The [Brother Bluetooth FAQ](https://support.brother.com/g/b/faqend.aspx?c=us&faqid=faqp00100288_000&lang=en&pfs=1&prod=p910bteus)
allows only one mobile device to print at a time.

## Printer selection

The CLI and MCP intersect all supplied constraints before rendering. Live
operations require one match. A failed selection never retries another link.
USB uses Brother vendor and product IDs in the libusb build. Classic uses
paired devices with matching model names, including potentially offline ones.
MCP includes configured network targets. Neither interface scans the LAN.

| Constraint | CLI | MCP |
| --- | --- | --- |
| Transport priority (default) | `--select auto` | `"select":"auto"` |
| One printer across transports | `--select unique` | `"select":"unique"` |
| Model | `--model MODEL` | `model` |
| USB only | `--usb` | `"transport":"usb"` |
| Exact USB serial | `--usb-serial SERIAL` | `usbSerial` |
| Bluetooth only | `--bluetooth auto` | `"transport":"bluetooth"` |
| Classic device | `--address MAC` or `--bluetooth MAC` | `address` with a MAC |
| Network | `--address IP` or `--network IP` | `address` with an IP or `"transport":"network"` |
| Width filter | `--match-tape --width 12` | `"matchTape":true,"widthMm":12` |
| Tape type | `--media laminated` | `"media":"laminated"` |
| Background | `--background white` | `"background":"white"` |
| Text color | `--text-color black` | `"textColor":"black"` |
| All explicit tape conditions | `--match-tape` | `"matchTape":true` |

With `auto`, check USB, Bluetooth Classic and configured network printers
in order. Stop at the first transport with matches. Multiple matches there
are an error. Only an empty candidate set or a verified tape mismatch for
every candidate permits advancing. A busy or unreachable device stops
selection. Explicit transport, address and USB serial restrict either policy.
MCP `transport:auto` leaves the transport unconstrained. The `select` field
is independent. Submission uses the destination pinned by the plan.

With `unique`, consider all permitted transports together.
When both local transports remain possible for PT-P910BT, identify the
paired Bluetooth candidates and prefer USB only for a one-to-one match
of all nine case-sensitive characters. Strip exactly three leading zeros
from a 12-character USB descriptor. Never infer identity from the factory
name. If the query fails, select a transport explicitly. Other models
keep separate entries. The full USB descriptor remains the USB selector.

CLI and MCP share a per-user cache in `~/Library/Caches/ptoucher/`.
Each verified PT-P910BT Bluetooth reply records the model, Classic address,
serial and verification time in a private JSON file replaced atomically.
Only use entries younger than 30 days that match one current USB descriptor.
Missing, unreadable, malformed, expired or nonmatching entries trigger
live identification. USB selection does not extend the lifetime. A changed
serial during a live Bluetooth query invalidates the mapping and stops
that operation. Explicit Bluetooth access always queries the device.

Cached identities only merge duplicate routes. Tape checks still use live
status. Independent printers that match all conditions remain ambiguous
because enumeration order can change. Use the exact USB serial or Classic
address when the destination matters.

### Selection timing

On one dual-connected PT-P910BT, all 24 status calls selected the expected
USB unit. Each cell is the median of three calls. CLI includes process
startup. MCP measures `get_status` over initialized stdio. Each round
used an isolated cache and ran the four columns in order. The first
call omitted the policy and the last explicitly requested `auto`.

| Client | Default, empty | Unique, empty | Unique, populated | Auto, populated |
| --- | ---: | ---: | ---: | ---: |
| CLI | 39.7 ms | 7.187 s | 134.3 ms | 35.1 ms |
| MCP | 25.9 ms | 6.777 s | 31.4 ms | 17.1 ms |

The default returned before Bluetooth enumeration and left the cache empty.
The 5.4-second gap before the first `unique` call excluded the USB quiet
period. That call populated the cache. Differences between the two `auto`
columns include call order and device warmup. Neither reads the cache.

The original cross-transport policy (now `unique`) on one dual-connected PT-P910BT selected the expected
USB unit in all 12 calls. Each row shows the median of three calls per
condition, with 5.3 seconds before each call to exclude the USB quiet period.
Each hit reused an entry written by the other client. CLI includes process
startup. MCP uses an initialized stdio server.

| Client | Cache miss | Cache hit |
| --- | ---: | ---: |
| CLI `status` | 6.872 s | 0.138 s |
| MCP `get_status` | 7.015 s | 0.030 s |

In a separate check immediately after a real Bluetooth worker exited,
cached MCP status took 3.063 seconds. The cache does not remove USB
response latency after a transport switch.

### Identity verification and offline selection

The [Android probe](tools/android-serial-probe/README.md) used Brother Print
SDK 4.13.2 on a Pixel 9 Pro XL (API 37). With USB disconnected, two
Bluetooth Classic `requestSerialNumber()` calls on one PT-P910BT returned
`NoError` and nine characters matching the previously recorded USB serial
after removing its `000` prefix. See the [USB descriptor specification](https://download.brother.com/welcome/docp100407/cv_ptp900_eng_raster_102.pdf#page=53).
The HCI capture and macOS replay on this unit showed `1B 69 53` followed
by the 32-byte status, then `1B 69 11 49 53 00 00 00` and a 14-byte reply
starting with `00 01 00 09 00`. Accept exactly nine ASCII letters or digits
after that header. Query only an idle PT-P910BT on the same RFCOMM channel.
CLI status and MCP `get_status` report `serial` when available.
A live Bluetooth worker held the lock derived from the earlier USB
descriptor until disconnect. A second process could acquire it after exit.
No other model has been verified with this command.

Under `unique`, mixed PT-P910BT links can trigger a live identity check even in previews,
dry runs and MCP plans. Use only idle devices. Explicit transport selection
avoids cross-link checks. `--offline` or `offline:true` skips inventory entirely.
Offline rendering defaults to PT-P910BT and uses USB for other profiles unless
specified. Without a detected candidate, local planning can return an offline
estimate. Offline-only plans have no usable ID. CLI IP selection can infer
PT-P900W, PT-P950NW and PT-P750W from live SNMP status. Supply the model for
offline IP planning and PT-E550W. MCP uses the server's configured pairs.

`ptoucher tapes` and MCP `list_tape_conditions` list accepted values offline.
`ptoucher tapes --json` returns the same fields as the MCP structured result.
Pass `--model MODEL` or MCP `model` to restrict widths and media to a profile.
The lists describe independent conditions. Physical combinations depend on
available cassettes. `requiresSpecialTape` identifies media requiring no cuts.

Each supplied condition guards submission on links with status checks.
Use `media`, `background` and `textColor` from MCP `get_status` or `media`,
`background` and `text` from CLI `status`. Names are case-insensitive.
Plans echo the requested attributes. They describe the cassette and do not
change the monochrome raster. The driver rejects ambiguous names such as
`other`, unknown codes and maintenance cartridges as conditions. Fabric
and satin require special tape mode. PT-E550W network cannot verify tape
attributes and rejects the three new conditions even with manual confirmation.

By default these conditions do not trigger status queries during selection.
`--match-tape` or MCP `matchTape:true` filters by all supplied conditions.
Supply at least one condition. Filtering requires live access even for a
preview or dry run. Use it only when all candidates are idle. Query each
candidate in the current set and require one match. Ambiguous identities, unreadable
status, busy printers and unknown requested attributes stop selection.
With `--match-tape` and no width, USB and Bluetooth use the detected width
for rendering and pin it for submission.

MCP `autoWidth:true` reads the width of a unique idle target for planning
or preview. After identity resolution, multiple candidates prevent width detection unless explicit
`matchTape` filtering is requested. When combined, both use the same status
reply. Omit `widthMm` and `offline`. Missing or unknown width stops the call.
Network plans require `widthMm` or `autoWidth:true` on a configured printer
with SNMP status. PT-E550W network and all CLI network prints require a width.

Selection and submission are separate checks. The latter runs on the selected
device before sending. USB and Bluetooth also check completion frames between
jobs. Network checks only before opening the print socket. A swap after a
check or a replacement with identical reported attributes can go undetected.

## USB status and printing

The optional libusb build filters by USB product ID and Brother vendor ID
(default 04f9:20c7), then by serial when requested. It keeps a device
reference from that enumeration until open. With libusb 1.0.30 or newer
the [device string API](https://libusb.sourceforge.io/api-1.0/group__libusb__desc.html)
can read a cached serial. If unavailable, a temporary handle may be opened
to read the ASCII string descriptor. USB enumeration takes the shared compatibility lock
and sends no printer commands. The selected session claims
printer interface 0 without detaching a driver or resetting the printer.
See [Brother Appendix A](https://download.brother.com/welcome/docp100407/cv_ptp900_eng_raster_102.pdf#page=53).
Send ESC i S to bulk OUT 0x02 and read bulk IN 0x81 in 64-byte buffers.
A zero-length read occurred on macOS. Keep reading under one deadline
without repeating the command. Use the same 32-byte decoder as Bluetooth.
Use `print --usb TEXT` for a full cut or `print --usb --no-final-cut TEXT` to leave the tape attached.
A normal status reply can precede the print notifications. Wait for completion
and the receive phase. Embedded USB hosts remain untested.

## MCP server

Use Go 1.25 or newer for the official Go MCP SDK. Build with libusb for
USB access. Configure a trusted stdio client to launch the absolute binary
path directly. For a read-only client, add `--read-only` after `mcp`.

```json
{
  "mcpServers": {
    "ptoucher": {
      "command": "/absolute/path/to/ptoucher",
      "args": ["mcp"]
    }
  }
}
```

### Streamable HTTP

For a long-running server, set a private random token and explicitly choose
an address. This local example omits the physical print tool.

```sh
export PTOUCHER_MCP_TOKEN="$(openssl rand -hex 32)"
./ptoucher mcp --http 127.0.0.1:8080 --read-only
```

Configure a trusted native MCP client for Streamable HTTP at
`http://127.0.0.1:8080/mcp`. Send `Authorization: Bearer <token>` on every
request using the same token from the client's secret store. Keep it out of
URLs and command arguments. This is a shared secret with no per-user roles
or OAuth discovery. Requests carrying an Origin header are rejected.
Remove `--read-only` only when all token holders may operate the printer.

For another machine, use a tunnel to the loopback listener or configure TLS
with a certificate trusted by the clients and valid for the server hostname.
For example, with the token set and a private LAN address on the server,

```sh
./ptoucher mcp --http 192.168.1.20:8443 --tls-cert server.crt --tls-key server.key --read-only
```

Use the corresponding HTTPS URL ending in `/mcp`. Restrict access to trusted
machines. Non-loopback listeners require TLS even in read-only mode.
USB, Bluetooth and fonts are local to the server. Clients using this server
share one execution queue and the device locking rules above. Phones and computers
printing directly to the printer remain outside that lock.

Use a stateful client that returns the MCP session ID on subsequent requests.
The SDK expires idle sessions after 15 minutes. HTTP request bodies are
limited to 16 MiB. Reconnect and prepare a new plan after session expiry.
Never replay a print with an unknown outcome.

### Tools

The project skill prefers MCP for ordinary requests. Use the CLI for pipes,
programmatic processing, active discovery, CSV, serial templates, SVG and
local font or image paths. MCP accepts literal label values. For images
use `format` set to `image` and put base64 PNG or JPEG bytes in each entry's
`text` field (up to 4 MiB encoded per entry). The server accepts no file paths.

- `list_tape_conditions` returns `widthsMm`, `media`, `backgrounds`, `textColors` and `requiresSpecialTape` without contacting a device.
- `list_printers` returns one entry per model in `profiles`. Check each
  entry's `transports` for support and `devices` for detected hardware.
  `devices.bluetoothAddresses` lists paired Classic devices.
  `devices.usbSerials` lists readable USB serials for that model.
  `devices.usbCount` includes devices without serials. If USB enumeration fails,
  `usbError` explains the failure and all USB counts are omitted.
  Pairing alone does not establish reachability. `get_status` contacts an idle
  device, for example with `{"transport":"usb"}`.
- `preview_label` takes a single label and returns PNG image content.
  `plan_print` accepts up to 99 pages and returns the cuts, nominal length
  including margins, [tape estimates](#tape-estimates), byte counts and a random plan ID. Both use the selector above and can query status for mixed PT-P910BT links or with `autoWidth` or `matchTape`.
  Local plans assume 9 mm unless a width is supplied or detected through `autoWidth` or `matchTape`. The plan reports `widthSource` as `default`, `detected` or `explicit`. Actual feed can vary.
- `print_labels` requires `{"planId":"<returned ID>","confirm":true}`.
  Check user authorization before calling. The confirmation field records
  caller intent and provides no independent authentication. Use read-only
  mode to omit this tool entirely.

Example arguments for `plan_print`

```json
{
  "transport": "bluetooth",
  "widthMm": 9,
  "labels": [{"text":"A","copies":2},{"text":"B","copies":2}],
  "cut": {"betweenCopies":"half","betweenLabels":"full","final":"full"}
}
```

The server keeps only the latest successful plan per session in memory. It
accepts that ID for ten minutes and consumes it before opening the printer.
Except on PT-E550W over Wi-Fi, the print call checks live media against the planned width and requested tape attributes and sends the
prepared bytes without re-rendering. The plan retains the resolved address or readable USB serial.
If the USB serial cannot be read, submission still requires a single matching
unit of that model and cannot guarantee physical identity across a swap.
Each server serializes its own calls on the main thread for IOBluetooth.
The cross-process lock above also applies to read-only status calls.

Standard output carries MCP messages only. Diagnostics use stderr. A successful
USB or Bluetooth print returns the confirmed count and aggregate timing fields in microseconds.
Cancellation can stop later jobs but an active job may finish. A lost reply
or process restart leaves the outcome uncertain. Never automatically repeat
a print, including through a new plan. No print history persists across restarts.
