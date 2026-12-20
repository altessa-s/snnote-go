// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snnote_test

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/altessa-s/snnote-go"
)

// TestPageMachineZero pins that a page with machine type 0 and orientation 1090 is read as a
// landscape A5 page.
func TestPageMachineZero(t *testing.T) {
	data := begin()
	page := len(data)
	data = block(data, []byte("<PAGEMACHINETYPE:0><ORIENTATION:1090>"))
	n := parse(t, finish(data, fmt.Sprintf("<PAGE1:%d>", page)))

	if len(n.Pages) != 1 || n.Pages[0].Size != (snnote.Size{Width: 1872, Height: 1404}) {
		t.Fatalf("expected one landscape A5 page, got %+v", n.Pages)
	}
}

// TestLayerNameHashes pins that a layer name holding hash characters and quotes is read literally,
// whichever separator the table uses.
func TestLayerNameHashes(t *testing.T) {
	for _, separator := range []string{":", "#"} {
		t.Run(separator, func(t *testing.T) {
			data := begin()
			page := len(data)
			table := fmt.Sprintf(`[{"name"%s"#ink\"#2"}]`, separator)
			data = block(data, []byte("<LAYERINFO:"+table+">"))
			n := parse(t, finish(data, fmt.Sprintf("<PAGE1:%d>", page)))

			if len(n.Pages) != 1 || len(n.Pages[0].LayerInfo) != 1 || n.Pages[0].LayerInfo[0].Name != `#ink"#2` {
				t.Fatalf("layer name lost literal hashes: %+v", n.Pages)
			}
		})
	}
}

// TestWideLayerTable pins that a layer table stored as base64 UTF-16 is decoded, accents included.
func TestWideLayerTable(t *testing.T) {
	wide := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(`[{"name":"café"}]`)) {
		wide = binary.LittleEndian.AppendUint16(wide, unit)
	}

	data := begin()
	page := len(data)
	data = block(data, []byte("<LAYERINFO:"+base64.StdEncoding.EncodeToString(wide)+">"))
	n := parse(t, finish(data, fmt.Sprintf("<PAGE1:%d>", page)))

	if len(n.Pages) != 1 || len(n.Pages[0].LayerInfo) != 1 || n.Pages[0].LayerInfo[0].Name != "café" {
		t.Fatalf("lost UTF-16 layer table: %+v", n.Pages)
	}
}

// TestAbsentAnnotations pins that title, keyword and link addresses of 0, none or empty give no
// annotations.
func TestAbsentAnnotations(t *testing.T) {
	for _, address := range []string{"0", "none", ""} {
		data := finish(begin(), fmt.Sprintf("<TITLE_0001:%[1]s><KEYWORD_0001:%[1]s><LINKO_0001:%[1]s>", address))
		n := parse(t, data)

		if len(n.Titles)+len(n.Keywords)+len(n.Links) != 0 {
			t.Errorf("address %q produced %d titles, %d keywords, %d links", address, len(n.Titles), len(n.Keywords), len(n.Links))
		}
	}
}

// TestUnsignedFormatVersion pins that a format version written with a sign is refused with
// ErrUnsupportedFormat at its offset.
func TestUnsignedFormatVersion(t *testing.T) {
	for _, sign := range []byte{'+', '-'} {
		data := finish(begin(), "")
		data[16] = sign
		n, err := snnote.Parse(data)

		var detail *snnote.Error

		if n != nil || !errors.Is(err, snnote.ErrUnsupportedFormat) || !errors.As(err, &detail) || detail.Value != 16 {
			t.Errorf("version sign %q: notebook present=%v, error=%v", sign, n != nil, err)
		}
	}
}

// TestFinalHeldRunMustFit pins that an RLE run that overflows a full bitmap is malformed, while
// the tail of the old blank template still fits exactly.
func TestFinalHeldRunMustFit(t *testing.T) {
	b := snnote.Bitmap{Encoding: snnote.EncodingRattaRLE, Bytes: []byte{0x61, 0, 0x62, 0x80}}
	if _, err := b.Codes(1, 1); !errors.Is(err, snnote.ErrMalformed) {
		t.Fatalf("extra run after a full bitmap: %v", err)
	}

	// The old blank-template block leaves just enough room for the final run.
	b.Bytes = []byte{0x61, 255, 0x62, 0xf7}

	codes, err := b.Codes(16384, 1)
	if err != nil || len(codes) != 16384 || codes[1023] != 0x61 || codes[1024] != 0x62 || codes[16383] != 0x62 {
		t.Fatalf("blank-template tail: %d pixels, error=%v", len(codes), err)
	}
}

// TestEmptyCompressedStrokeLog pins how a compressed stroke log with no data, or with one
// unreadable run, is counted as skipped strokes.
func TestEmptyCompressedStrokeLog(t *testing.T) {
	for _, tc := range []struct {
		packed  []byte
		skipped int
	}{
		{[]byte{0}, 0},
		{[]byte{0x10, 'a'}, 1},
	} {
		var log []byte
		for _, word := range []uint32{^uint32(0), 0, 0, uint32(len(tc.packed))} {
			log = binary.LittleEndian.AppendUint32(log, word)
		}

		data := begin()
		logOffset := len(data)
		data = block(data, append(log, tc.packed...))
		page := len(data)
		data = block(data, []byte(fmt.Sprintf("<TOTALPATH:%d>", logOffset)))
		n := parse(t, finish(data, fmt.Sprintf("<PAGE1:%d>", page)))

		if len(n.Pages) != 1 || n.Pages[0].SkippedStrokes != tc.skipped {
			t.Errorf("packed %x: expected one page with %d skipped records", tc.packed, tc.skipped)
		}
	}
}

// sharedMetadataPages returns a synthetic notebook of the given number of pages that all point at
// one metadata block of 256 entries.
func sharedMetadataPages(pages int) []byte {
	data := begin()
	page := len(data)
	data = block(data, []byte(strings.Repeat("<tag:ink>", 256)))

	var footer strings.Builder
	for i := 1; i <= pages; i++ {
		fmt.Fprintf(&footer, "<PAGE%d:%d>", i, page)
	}

	return finish(data, footer.String())
}

// TestRequiredStringsWithinCopyBudget pins that 128 pages sharing 256 metadata entries each parse
// in full within the copy budget.
func TestRequiredStringsWithinCopyBudget(t *testing.T) {
	n := parse(t, sharedMetadataPages(128))
	if len(n.Pages) != 128 {
		t.Fatalf("got %d pages, want 128", len(n.Pages))
	}

	for _, page := range n.Pages {
		if len(page.Metadata.Entries) != 256 || page.Metadata.Entries[255] != (snnote.MetadataEntry{Key: "tag", Value: "ink"}) {
			t.Fatalf("incomplete metadata on page %d", page.Number)
		}
	}
}

// BenchmarkParseSharedMetadata measures parsing 16 pages that share one metadata block.
func BenchmarkParseSharedMetadata(b *testing.B) {
	data := sharedMetadataPages(16)

	b.ReportAllocs()

	for b.Loop() {
		if _, err := snnote.Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkRasterSheet measures decoding an RLE bitmap of 1920 by 2560 pixels to a raster.
func BenchmarkRasterSheet(b *testing.B) {
	const width, height = 1920, 2560

	bitmap := snnote.Bitmap{Encoding: snnote.EncodingRattaRLE}
	for i := range width * height / 16384 {
		bitmap.Bytes = append(bitmap.Bytes, byte(i), 255)
	}

	palette := snnote.CurrentPalette()

	b.ReportAllocs()

	for b.Loop() {
		if _, err := bitmap.Raster(width, height, palette); err != nil {
			b.Fatal(err)
		}
	}
}
