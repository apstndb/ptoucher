package main

import (
	"fmt"
	"strings"
)

// A supplied empty MCP string must not silently disable a guard.
type tapeName string

func (n *tapeName) UnmarshalText(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("empty tape condition")
	}
	*n = tapeName(data)
	return nil
}

func (t tapeSpec) String() string {
	var fields []string
	if t.Media != "" {
		fields = append(fields, "media="+string(t.Media))
	}
	if t.Background != "" {
		fields = append(fields, "background="+string(t.Background))
	}
	if t.TextColor != "" {
		fields = append(fields, "text="+string(t.TextColor))
	}
	return strings.Join(fields, " ")
}

// The zero value leaves all three attributes unconstrained. Width is separate
// because it also determines the raster size, including the offline default.
type tapeSpec struct {
	Media      tapeName `json:"media,omitempty" jsonschema:"Required cassette type from get_status, for example laminated or non-laminated."`
	Background tapeName `json:"background,omitempty" jsonschema:"Required tape background name from get_status, for example white or clear."`
	TextColor  tapeName `json:"textColor,omitempty" jsonschema:"Required text color name from get_status, for example black."`
}

func frameTape(b []byte) tapeSpec {
	return tapeSpec{tapeName(label(b[11], mediaNames)), tapeName(label(b[24], tapeColors)), tapeName(label(b[25], textColors))}
}

func (t *tapeSpec) normalize() error {
	for _, f := range []struct {
		name  string
		value *tapeName
		names map[byte]string
	}{{"media", &t.Media, mediaNames}, {"background", &t.Background, tapeColors}, {"textColor", &t.TextColor, textColors}} {
		if *f.value == "" {
			continue
		}
		found := false
		for _, name := range f.names {
			if selectableTapeName(name) && strings.EqualFold(string(*f.value), name) {
				*f.value = tapeName(name)
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("unsupported %s %q, use a specific printable name from status", f.name, *f.value)
		}
	}
	return nil
}

// Unknown reported values must not let a different candidate win by default.
func (t tapeSpec) matches(got tapeSpec) (bool, error) {
	if t.Media == "" {
		got.Media = ""
	} else if got.Media == "" {
		return false, fmt.Errorf("missing media")
	}
	if t.Background == "" {
		got.Background = ""
	} else if got.Background == "" {
		return false, fmt.Errorf("missing background")
	}
	if t.TextColor == "" {
		got.TextColor = ""
	} else if got.TextColor == "" {
		return false, fmt.Errorf("missing text color")
	}
	if err := got.normalize(); err != nil {
		return false, err
	}
	return got == t, nil
}

func (t tapeSpec) check(b []byte) error {
	if t == (tapeSpec{}) {
		return nil
	}
	got := frameTape(b)
	ok, err := t.matches(got)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("tape mismatch: requested %s, loaded %s", t, got)
	}
	return nil
}

func (s *selector) configureTape(t tapeSpec, width float64, matchTape, offline bool) error {
	if !matchTape {
		return nil
	}
	if offline || s.inventory == nil {
		return fmt.Errorf("tape matching requires live inventory")
	}
	if width != 0 && wireWidth(width) == 0 {
		return fmt.Errorf("width matching requires an explicit supported width")
	}
	if width == 0 && t == (tapeSpec{}) {
		return fmt.Errorf("tape matching requires an explicit tape condition")
	}
	s.tape = t
	s.width = width
	return nil
}

func (s selector) filtering() bool   { return s.width != 0 || s.tape != (tapeSpec{}) }
func (s selector) needsStatus() bool { return s.autoWidth || s.filtering() }
