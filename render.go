package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/qr"
	xd "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

func loadFont(path string) (*opentype.Font, error) {
	if path != "" {
		b, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		return opentype.Parse(b)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	var data []byte
	for _, dir := range []string{filepath.Join(home, "Library", "Fonts"), "/Library/Fonts"} {
		data, err = os.ReadFile(filepath.Join(dir, "UDEVGothic-Bold.ttf"))
		if !os.IsNotExist(err) {
			break
		}
	}
	if err != nil {
		return nil, fmt.Errorf("install UDEV Gothic Bold in ~/Library/Fonts or /Library/Fonts: %w", err)
	}
	return opentype.Parse(data)
}

func white(w, h int) *image.Gray {
	im := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(im, im.Bounds(), image.White, image.Point{}, draw.Src)
	return im
}

func renderText(s string) (*image.Gray, error) {
	r, err := newRenderer(settings{})
	if err != nil {
		return nil, err
	}
	return r.render(s)
}

type renderer struct {
	settings
	font                  *opentype.Font
	height, limit, length int
}

func newRenderer(o settings) (renderer, error) {
	if o.width == 0 {
		o.width = 9
	}
	m, w, err := o.dimensions()
	if err != nil {
		return renderer{}, err
	}
	r := renderer{settings: o, height: o.model.geometry()[o.width].height, limit: o.dotLimit() - 2*m, length: w}
	if r.height == 0 {
		return r, fmt.Errorf("unsupported width")
	}
	if !o.image && !o.qr && !o.barcode {
		r.font, err = loadFont(o.fontPath)
	}
	return r, err
}

func (r renderer) text(s string, h int) (*image.Gray, error) {
	lines := strings.Split(norm.NFC.String(strings.ReplaceAll(s, "\r\n", "\n")), "\n")
	cell := h / len(lines)
	if cell < 2 {
		return nil, fmt.Errorf("too many lines")
	}
	size := r.size
	if size == 0 {
		size = max(1, cell*96/106)
	}
	if size > cell {
		return nil, fmt.Errorf("font size exceeds line height %d", cell)
	}
	face, err := opentype.NewFace(r.font, &opentype.FaceOptions{Size: float64(size), DPI: 72})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	type glyph struct {
		letter string
		dot    fixed.Point26_6
	}
	var glyphs []glyph
	width := 0
	for i, line := range lines {
		if r.vertical {
			i = len(lines) - 1 - i
		}
		if r.fontPath == "" {
			blank := "  "
			if r.vertical {
				blank = " "
			}
			line = strings.ReplaceAll(line, "　", blank)
		}
		var bounds fixed.Rectangle26_6
		var advance fixed.Int26_6
		start := len(glyphs)
		for _, ch := range line {
			b, a, ok := face.GlyphBounds(ch)
			if !unicode.IsPrint(ch) || !ok || a < 0 {
				return nil, fmt.Errorf("unsupported character %U", ch)
			}
			if r.fontPath == "" && a != fixed.I(size)/2 && a != fixed.I(size) {
				return nil, fmt.Errorf("unsupported advance %U", ch)
			}
			pos := fixed.Point26_6{X: advance}
			advance += a
			if r.vertical {
				pos.X = fixed.I((i+1)*cell) - (b.Min.X+b.Max.X)/2 - fixed.I(cell)/2
				pos.Y = fixed.I((len(glyphs)-start)*size) + fixed.I(size)/2 - (b.Min.Y+b.Max.Y)/2
				advance = fixed.I((len(glyphs) - start + 1) * size)
			}
			if advance.Ceil() > maxDots {
				return nil, fmt.Errorf("text too long")
			}
			bounds = bounds.Union(b.Add(pos))
			glyphs = append(glyphs, glyph{string(ch), pos})
		}
		if r.vertical {
			if bounds.Min.X < fixed.I(i*cell) || bounds.Max.X > fixed.I((i+1)*cell) || bounds.Min.Y < 0 || bounds.Max.Y > advance {
				return nil, fmt.Errorf("glyph exceeds vertical cell")
			}
		} else {
			ink := (bounds.Max.Y - bounds.Min.Y).Ceil()
			if ink > cell || bounds.Min.X < -fixed.I(4) || bounds.Max.X > advance+fixed.I(4) {
				return nil, fmt.Errorf("glyphs exceed printable area")
			}
			offset := fixed.P(4, i*cell+(cell-ink)/2)
			offset.Y -= bounds.Min.Y
			for j := start; j < len(glyphs); j++ {
				glyphs[j].dot = glyphs[j].dot.Add(offset)
			}
		}
		width = max(width, advance.Ceil()+8)
	}
	if width > maxDots {
		return nil, fmt.Errorf("text too long")
	}
	if r.vertical {
		width, h = h, width
		for j := range glyphs {
			glyphs[j].dot.Y += fixed.I(4)
		}
	}
	im := white(width, h)
	d := font.Drawer{Dst: im, Src: image.Black, Face: face}
	for _, g := range glyphs {
		d.Dot = g.dot
		d.DrawString(g.letter)
	}
	if r.vertical {
		// Lay the column along the feed axis. Turn the strip clockwise to read.
		return rotate(im, 270), nil
	}
	return im, nil
}

func loadImage(path string, h int, sideways bool) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var src io.ReadSeeker = f
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		w := maxDots
		if sideways {
			w, h = h, w
		}
		cmd := exec.CommandContext(ctx, "rsvg-convert", "-a", "-w", strconv.Itoa(w), "-h", strconv.Itoa(h))
		cmd.Stdin = f
		data, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("SVG requires rsvg-convert: %w", err)
		}
		src = bytes.NewReader(data)
	}
	return decodeImage(src)
}

func decodeImage(src io.ReadSeeker) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(src)
	if err != nil {
		return nil, err
	}
	if cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > 32000000/cfg.Height || max(cfg.Width, cfg.Height) > 65536 {
		return nil, fmt.Errorf("image exceeds 32 megapixels or 65536 dots on one axis")
	}
	if _, err := src.Seek(0, 0); err != nil {
		return nil, err
	}
	im, _, err := image.Decode(src)
	return im, err
}

func rotate(src image.Image, angle int) *image.Gray {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if angle%180 != 0 {
		w, h = h, w
	}
	dst := white(w, h)
	for y := range h {
		for x := range w {
			a, b := x, y
			switch angle {
			case 90:
				a, b = y, w-1-x
			case 180:
				a, b = w-1-x, h-1-y
			case 270:
				a, b = h-1-y, x
			}
			dst.Set(x, y, src.At(a, b))
		}
	}
	return dst
}

func (r renderer) content(s string, h int) (*image.Gray, error) {
	side := r.rotate%180 != 0
	if r.image {
		var src image.Image
		var err error
		if r.inlineImage {
			data, e := base64.StdEncoding.DecodeString(s)
			if e != nil {
				return nil, fmt.Errorf("invalid base64 image")
			}
			src, err = decodeImage(bytes.NewReader(data))
		} else {
			src, err = loadImage(s, h, side)
		}
		if err != nil {
			return nil, err
		}
		w0, h0 := src.Bounds().Dx(), src.Bounds().Dy()
		if side {
			w0, h0 = h0, w0
		}
		w := max(1, (w0*h+h0/2)/h0)
		if w > maxDots {
			return nil, fmt.Errorf("image too wide")
		}
		if side {
			w, h = h, w
		}
		im := white(w, h)
		xd.CatmullRom.Scale(im, im.Bounds(), src, src.Bounds(), draw.Over, nil)
		return im, nil
	}
	if r.qr || r.barcode {
		var src image.Image
		var err error
		var w int
		if r.qr {
			if len(s) > 3000 {
				return nil, fmt.Errorf("QR input too long")
			}
			src, err = qr.Encode(s, qr.M, qr.Auto)
			if err != nil {
				return nil, err
			}
			n := src.Bounds().Dx() + 8
			scale := h / n
			if scale == 0 {
				return nil, fmt.Errorf("QR does not fit")
			}
			w = n * scale
			im := white(w, w)
			for y := 4 * scale; y < w-4*scale; y++ {
				for x := 4 * scale; x < w-4*scale; x++ {
					im.Set(x, y, src.At(x/scale-4, y/scale-4))
				}
			}
			return im, nil
		}
		src, err = code128.Encode(s)
		if err != nil {
			return nil, err
		}
		w = (src.Bounds().Dx() + 20) * 3
		im := white(w, h)
		for x := 30; x < w-30; x++ {
			c := src.At(x/3-10, 0)
			for y := 0; y < h; y++ {
				im.Set(x, y, c)
			}
		}
		return im, nil
	}
	return r.text(s, h)
}

func (r renderer) render(s string) (*image.Gray, error) {
	if !r.inlineImage && (!utf8.ValidString(s) || strings.TrimSpace(s) == "" || len(s) > 65536) {
		return nil, fmt.Errorf("expected nonempty UTF-8 input up to 64 KiB")
	}
	pad := 0
	if r.frame {
		pad = 5
	}
	h := r.height - 2*pad
	src, err := r.content(s, h)
	if err != nil {
		return nil, err
	}
	if r.rotate != 0 {
		src = rotate(src, r.rotate)
	}
	if src.Rect.Dy() > h {
		if r.size != 0 || r.barcode {
			return nil, fmt.Errorf("rotated content exceeds tape")
		}
		w := max(1, src.Rect.Dx()*h/src.Rect.Dy())
		fit := white(w, h)
		xd.CatmullRom.Scale(fit, fit.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = fit
	}
	w := src.Rect.Dx() + 2*pad
	if r.length > 0 {
		if w > r.length {
			return nil, fmt.Errorf("content needs %d dots, only %d available", w, r.length)
		}
		w = r.length
	}
	if w > r.limit {
		return nil, fmt.Errorf("label exceeds 1 m")
	}
	im := white(w, r.height)
	p := image.Pt((w-src.Rect.Dx())/2, (r.height-src.Rect.Dy())/2)
	draw.Draw(im, src.Rect.Add(p), src, image.Point{}, draw.Src)
	if r.dither {
		dst := image.NewPaletted(im.Rect, color.Palette{color.Black, color.White})
		draw.FloydSteinberg.Draw(dst, im.Rect, im, image.Point{})
		draw.Draw(im, im.Rect, dst, image.Point{}, draw.Src)
	}
	ink := false
	for i, v := range im.Pix {
		x, y := i%w, i/w
		black := v < 128 || r.frame && (x < 2 || x >= w-2 || y < 2 || y >= r.height-2)
		if black != r.invert {
			im.Pix[i] = 0
			ink = true
		} else {
			im.Pix[i] = 255
		}
	}
	if !ink {
		return nil, fmt.Errorf("empty rendered label")
	}
	return im, nil
}

const defaultWidthNotice = "Assuming 9 mm tape offline. Use --width to match the cassette. Live USB and Bluetooth prints detect the width."

func preview(o printOptions) error {
	if o.width == 0 {
		fmt.Fprintln(os.Stderr, defaultWidthNotice)
	}
	return writePreview(os.Stdout, o)
}
func writePreview(dst io.Writer, o printOptions) error {
	if len(o.labels) != 1 || o.copies != 1 {
		return fmt.Errorf("preview expects one label")
	}
	r, err := newRenderer(o.settings)
	if err != nil {
		return err
	}
	im, err := r.render(o.labels[0])
	if err != nil {
		return err
	}
	if o.mirror {
		for y := range im.Rect.Dy() {
			row := im.Pix[y*im.Stride:][:im.Stride]
			slices.Reverse(row)
		}
	}
	return png.Encode(dst, im)
}
