package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"
)

func TestSinglePage(t *testing.T) {
	im, err := renderText("123-456")
	if err != nil {
		t.Fatal(err)
	}
	batch, err := buildJob(printOptions{labels: []string{"123-456"}, copies: 1, halfCut: false, noFinalCut: false})
	if err != nil {
		t.Fatal(err)
	}
	job := batch.data
	w := im.Rect.Dx()
	if int(binary.LittleEndian.Uint32(job[217:])) != w || job[215] != 9 || job[221] != 2 || len(job) != 242+73*w+1 || job[len(job)-1] != 0x1a {
		t.Fatal("invalid single-page envelope")
	}
	ink := 0
	for x := 0; x < w; x++ {
		row := job[242+x*73:][:73]
		if string(row[:3]) != "G\x46\x00" {
			t.Fatal("invalid line")
		}
		for pin := 0; pin < 560; pin++ {
			black := row[3+pin/8]&(0x80>>uint(pin%8)) != 0
			if black {
				ink++
			}
			if black != (pin >= 235 && pin < 341 && im.GrayAt(x, pin-235).Y == 0) {
				t.Fatal(x, pin)
			}
		}
	}
	if ink == 0 {
		t.Fatal("empty label")
	}
}

func TestChain(t *testing.T) {
	im, err := renderText("012-3456-7890")
	if err != nil {
		t.Fatal(err)
	}
	batch, err := buildJob(printOptions{labels: []string{"012-3456-7890"}, copies: 10, halfCut: true, noFinalCut: true})
	if err != nil {
		t.Fatal(err)
	}
	job := batch.data
	size := 41 + 73*im.Rect.Dx()
	if len(job) != 202+10*size {
		t.Fatal("wrong page count")
	}
	for i := 0; i < 10; i++ {
		p := job[202+i*size:][:size]
		page, end := byte(1), byte(12)
		if i == 0 {
			page = 0
		}
		if i == 9 {
			page, end = 2, 26
		}
		if p[19] != page || p[size-1] != end || string(p[21:33]) != "\x1biM\x00\x1biA\x00\x1biK\x04" {
			t.Fatalf("bad chain settings on page %d: %x", i+1, p[:40])
		}
	}
}

func TestSingleChain(t *testing.T) {
	im, err := renderText("123-456")
	if err != nil {
		t.Fatal(err)
	}
	batch, err := buildJob(printOptions{labels: []string{"123-456"}, copies: 1, halfCut: true, noFinalCut: true})
	if err != nil {
		t.Fatal(err)
	}
	job := batch.data
	if len(job) != 243+73*im.Rect.Dx() || job[221] != 2 || string(job[223:235]) != "\x1biM\x00\x1biA\x00\x1biK\x04" || job[len(job)-1] != 26 {
		t.Fatal("expected one chained page without final cut")
	}
}

func TestFixedWidthText(t *testing.T) {
	for s, cells := range map[string]int{"012-3456-7890": 13, "Wi": 2, "日本語": 6, "ＡＢ": 4, "ｶﾅ": 2, "検査 A-1": 8, "か\u3099": 2, "箱　1": 5} {
		im, err := renderText(s)
		if err != nil {
			t.Errorf("%q: %v", s, err)
			continue
		}
		if im.Rect.Dx() != cells*48+8 || im.Rect.Dy() != 106 {
			t.Errorf("%q: %v", s, im.Rect)
		}
	}
}
func TestRejectUnsupportedText(t *testing.T) {
	for _, s := range []string{"", "　", "\U0010ffff", "\xff"} {
		if _, err := renderText(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestIdeographicSpace(t *testing.T) {
	a, err := renderText("箱　1")
	if err != nil {
		t.Fatal(err)
	}
	b, err := renderText("箱  1")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("ideographic space should match two blank cells")
	}
}

func rasterRows(im *image.Gray) []byte {
	return p910.encodeRows(im, 235, false)
}
