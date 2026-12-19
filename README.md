# ptoucher

A macOS CLI and MCP server for Brother P-touch label printers. Preview text,
images, QR codes and Code 128 barcodes, estimate tape use and plan batches
with half and full cuts. The PT-P910BT has been tested over Bluetooth Classic
and USB. [Other models and direct network printing](DESIGN.md#printer-connection-support)
are experimental. The CLI and MCP interface may change.

## Build

Install Go 1.25 or newer and Xcode Command Line Tools. Enable cgo and install
[UDEV Gothic Bold](https://github.com/yuru7/udev-gothic/releases) as
`~/Library/Fonts/UDEVGothic-Bold.ttf` for text rendering and tests.
For a USB-enabled build with SVG support, install any missing dependencies
with Homebrew and build with the libusb tag.

```sh
brew install libusb pkgconf librsvg
brew install --cask font-udev-gothic
go build -tags libusb -o ptoucher .
./ptoucher version --json
```

For Bluetooth Classic and network only, use `go build -o ptoucher .`.
Only SVG input needs `rsvg-convert` from librsvg. Check `./ptoucher models`
for both compiled features and model support. MCP exposes the same build
information in `list_printers.build`. The `usb` field describes the binary,
even when no printer is attached.

Use `./ptoucher --version` for the version alone and `./ptoucher help print`
or `./ptoucher print --help` for command-specific options.

## Try it offline

```sh
./ptoucher models
./ptoucher preview --offline --width 12 --frame Cable > cable.png
./ptoucher print --offline --dry-run --usb --width 12 --length 25.4 --half-cut --copies 2 A :: B
```

The batch requests four labels with a full cut after each pair. It uses
an estimated 126.6 mm of tape, including 25 mm of initial feed.
Check the [estimate assumptions](DESIGN.md#tape-estimates) before comparing batches.

## Print

Check an idle printer with `./ptoucher status --usb`. To send the example
batch, load 12 mm tape and remove `--offline --dry-run` from the print command.
For Bluetooth Classic, pair the printer in macOS and replace `--usb` with
`--bluetooth ADDRESS`. Use `./ptoucher discover` to find its Classic address.
Print arguments such as `usb` and MAC addresses are labels. Always use
flags to select a device. Omit selectors for automatic matching, or narrow
the search with `--model`, `--usb`, `--usb-serial SERIAL`, `--bluetooth auto`
or `--address MAC|IP`. Run `./ptoucher discover --usb` to list USB serials.

The default `--select auto` (MCP `"select":"auto"`) checks USB, Bluetooth,
then configured network printers. It stops at the first transport with
matches and requires exactly one match there. Connecting a USB printer
can change the default destination.

Use `--select unique` or MCP `"select":"unique"` to require a single printer
across all allowed transports. Matching PT-P910BT links count once, with
USB preferred. A cache miss can query Bluetooth even during planning.
Keep printers idle or use `--offline` for design work. CLI and MCP share
[device locks](DESIGN.md#concurrent-access) on this Mac.

Run `./ptoucher tapes` or MCP `list_tape_conditions` with `{}` to list accepted
values without accessing a printer. Use `./ptoucher tapes --model PT-P710BT --json`
or `{"model":"PT-P710BT"}` to restrict widths and media to one profile.

Pin any combination of tape width, media, background and text color to
stop before submission if the cassette differs. Use names from `status`.
Add `--match-tape` to also select a printer by these conditions.

```sh
./ptoucher print --dry-run --match-tape --width 12 --media laminated --background white --text-color black Cable
```

Equivalent MCP `plan_print` input

```json
{"matchTape":true,"widthMm":12,"media":"laminated","background":"white","textColor":"black","labels":[{"text":"Cable"}]}
```

Matching queries candidates on each transport considered, even for a dry run. Use it only
with idle printers. For width alone, use `--match-tape --width 12` or
`{"matchTape":true,"widthMm":12,"labels":[{"text":"Cable"}]}`.

To size an MCP `preview_label` or `plan_print` from one selected idle printer,
use `{"autoWidth":true,"labels":[{"text":"Cable"}]}`. Omit `widthMm` and
`offline`. The plan reports `widthSource: "detected"` and checks the width
again at submission. PT-E550W network submission requires manual verification
and cannot check the cassette.
See [printer selection](DESIGN.md#printer-selection) for USB preference and ambiguity.
If communication fails after sending, check the printer before retrying.

Run `./ptoucher mcp --read-only` for stdio tools that can preview and plan
without printing. See the [MCP guide](DESIGN.md#mcp-server) for physical
printing and authenticated Streamable HTTP, or use the
[agent skill](.agents/skills/ptoucher/SKILL.md).

## License

[MIT](LICENSE) covers ptoucher's own code and documentation. Dependencies,
fonts and external tools retain their respective licenses. This independent
project is unaffiliated with Brother Industries, Ltd.
