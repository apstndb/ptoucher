package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type tapeQuery struct {
	Model string `json:"model,omitempty" jsonschema:"Optional model from list_printers. Omit for all supported values."`
}

type tapeConditions struct {
	Model       string    `json:"model,omitempty"`
	Widths      []float64 `json:"widthsMm"`
	Media       []string  `json:"media"`
	Backgrounds []string  `json:"backgrounds"`
	TextColors  []string  `json:"textColors"`
	Special     []string  `json:"requiresSpecialTape" jsonschema:"These media require specialTape=true and no cuts."`
}

func selectableTapeName(name string) bool {
	switch name {
	case "none", "other", "incompatible", "cleaning", "stencil":
		return false
	}
	return true
}

func (m model) supportsMedia(name string) bool {
	return profiles[m].DPI != 180 || name == "laminated" || name == "non-laminated"
}

func specialMedia(name tapeName) bool { return name == "fabric" || name == "satin" }

func conditionNames(names map[byte]string) []string {
	var values []string
	for _, name := range names {
		if selectableTapeName(name) {
			values = append(values, name)
		}
	}
	slices.Sort(values)
	return values
}

func conditionsFor(name string) (tapeConditions, error) {
	m, err := parseModel(name)
	if err != nil {
		return tapeConditions{}, err
	}
	out := tapeConditions{Media: conditionNames(mediaNames), Backgrounds: conditionNames(tapeColors), TextColors: conditionNames(textColors), Special: []string{}}
	geometry := bands
	if name != "" {
		out.Model = m.String()
		geometry = m.geometry()
		out.Media = slices.DeleteFunc(out.Media, func(v string) bool { return !m.supportsMedia(v) })
	}
	for w := range geometry {
		out.Widths = append(out.Widths, millimeters(w))
	}
	slices.Sort(out.Widths)
	for _, v := range out.Media {
		if specialMedia(tapeName(v)) {
			out.Special = append(out.Special, v)
		}
	}
	return out, nil
}

func listTapeConditions(_ context.Context, q tapeQuery) (*mcp.CallToolResult, tapeConditions, error) {
	out, err := conditionsFor(q.Model)
	return nil, out, err
}

func writeTapes(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("tapes", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	modelName := fs.String("model", "", "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: ptoucher tapes [--model MODEL] [--json]")
	}
	out, err := conditionsFor(*modelName)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(w).Encode(out)
	}
	var widths []string
	for _, v := range out.Widths {
		widths = append(widths, fmt.Sprint(v))
	}
	var b strings.Builder
	if out.Model != "" {
		fmt.Fprintf(&b, "Model        %s\n", out.Model)
	}
	fmt.Fprintf(&b, "--width (mm) %s\n--media      %s\n--background %s\n--text-color %s\n", strings.Join(widths, " "), strings.Join(out.Media, " "), strings.Join(out.Backgrounds, " "), strings.Join(out.TextColors, " "))
	if len(out.Special) > 0 {
		fmt.Fprintf(&b, "Requires --special-tape and no cuts for %s.\n", strings.Join(out.Special, ", "))
	}
	b.WriteString("Use --match-tape to filter idle printers by all supplied conditions.\n")
	_, err = io.WriteString(w, b.String())
	return err
}
