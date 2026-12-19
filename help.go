package main

import "fmt"

const usage = `Usage: ptoucher COMMAND [options]

  preview    Render one label as PNG on stdout
  print      Print a batch or estimate cuts and tape with --dry-run
  status     Read an idle printer's cassette, battery and errors
  discover   Find Classic devices or list connected USB printers
  models     Show build features and model support
  tapes      List accepted tape conditions without accessing hardware
  mcp        Start a stdio or Streamable HTTP MCP server
  version    Show version and build features

Run ptoucher help COMMAND or ptoucher COMMAND --help for details.
Try: ptoucher preview --offline --width 12 Cable > cable.png`

const selectionHelp = `

Printer selection
  --select auto|unique   Default auto checks USB, Bluetooth, then network.
                         Require one match on the first matching transport.
                         Unique checks all allowed transports and may query
                         Bluetooth to identify duplicate PT-P910BT links.
  --model MODEL          Restrict selection to a profile from ptoucher models.
  --usb                  Use USB only (requires a libusb build).
  --usb-serial SERIAL    Select an exact USB serial including leading zeros.
  --bluetooth MAC|auto   Use a Classic address or a paired printer.
  --network IP           Use an explicit printer IP. No LAN discovery.
  --address MAC|IP       Infer the transport from an address.
Use one transport selector. Only flags select the destination.`

const layoutHelp = `

Label layout
  --offline              Skip inventory for preview or print --dry-run.
  --width MM             3.5, 6, 9, 12, 18, 24 or 36, depending on model.
                         Preview and dry run assume 9 mm unless specified or
                         detected. Live local printing checks the cassette.
  --media NAME           Require this media type.
  --background NAME      Require this tape color.
  --text-color NAME      Require this print color. See ptoucher tapes.
  --match-tape           Query idle printers to filter by explicit conditions,
                         even during planning. Incompatible with --offline.
  --special-tape         Fabric or satin. Disable cuts.
  --margin MM            Feed margin at each end.
  --length MM            Total length including margins. Zero selects auto.
  --font FILE            Use a font file instead of UDEV Gothic Bold.
  --font-size DOTS       Set text size. Omit for automatic sizing.
  --vertical             Stack characters vertically.
  --rotate 0|90|180|270  Rotate clockwise.
  --frame --invert --mirror --dither
                         Apply individual rendering options.
  --image                Interpret operands as PNG, JPEG or SVG paths.
                         SVG requires rsvg-convert.
  --qr | --barcode       Encode the operand as QR or Code 128.
Put flags before operands. Use -- before literal labels such as --help or ::.`

var commandHelp = map[string]string{
	"print": `Usage: ptoucher print [options] [TEXT ...]

Print one label per operand or stdin line. Limit the batch to 99 pages.
  --dry-run               Estimate tape, cuts and jobs without printing.
  --copies N              Repeat each label before the next.
  --half-cut              Half cuts between pages. Default is full cuts.
  --no-final-cut          Leave the last label attached.
  --cut-every N           Full cut interval, 1-255 subject to model limits.
  --cut-between-labels    Full cut when the text changes.
  ::                      Full cut between groups, as an operand or input line.
  --compress[=false]      PackBits. Default on for Bluetooth, off otherwise.
  --serial-count N        Expand one template such as 'ID-{n}'.
  --serial-start N        First serial number (default 1).
  --serial-step N         Increment (default 1).
  --csv FILE              Expand a template such as '{name}' using a header.
                          Use - for stdin. Choose CSV or serial expansion.
  --allow-unverified-media
                          PT-E550W network only. Check tape and idle state first.

Network requires --width and, without status lookup, --model. TCP submission
does not confirm completion. USB and Bluetooth report transfer and wait times.

Example: ptoucher print --offline --dry-run --half-cut --copies 2 A :: B` + selectionHelp + layoutHelp,
	"preview": `Usage: ptoucher preview [options] TEXT > label.png

Render exactly one label. Use --offline for a device-free preview.
Example: ptoucher preview --offline --width 12 --frame Cable > cable.png` + selectionHelp + layoutHelp,
	"status": `Usage: ptoucher status [options]

Query an idle printer. Avoid status requests during printing.
Example: ptoucher status --usb` + selectionHelp,
	"discover": `Usage: ptoucher discover [--usb | --ble]

By default, check paired devices and run a Bluetooth Classic inquiry.
  --usb   List USB models and serials instead (requires libusb).
  --ble   Include BLE diagnostics. BLE identifiers cannot select printers.`,
	"models": `Usage: ptoucher models

List compiled transports and per-model support without contacting devices.
The table describes the driver. Check the build line for USB availability.`,
	"tapes": `Usage: ptoucher tapes [--model MODEL] [--json]

List accepted tape conditions offline. Combinations depend on the cassette.
  --model MODEL   Limit widths and media to one printer model.
  --json          Write machine-readable output.`,
	"mcp": `Usage: ptoucher mcp [options]

Serve MCP over stdio by default. Diagnostics go to stderr.
  --read-only                 Omit print_labels. Status can still access hardware.
  --network-printer MODEL=IP  Allow a network printer. Repeat for more printers.
  --http HOST:PORT            Serve Streamable HTTP at /mcp. Set PTOUCHER_MCP_TOKEN.
  --tls-cert FILE --tls-key FILE
                              Use TLS. Required outside loopback.

Example: ptoucher mcp --read-only --http 127.0.0.1:8080`,
	"version": `Usage: ptoucher version [--json]

Show the version, Go runtime, platform and compiled printer transports offline.
Use --json for scripts or ptoucher --version for a single line.`,
}

func helpFor(args []string) (string, error) {
	if len(args) == 0 {
		return usage, nil
	}
	if len(args) == 1 {
		if h, ok := commandHelp[args[0]]; ok {
			return h, nil
		}
	}
	return "", fmt.Errorf("use ptoucher help [COMMAND] for a public command")
}
