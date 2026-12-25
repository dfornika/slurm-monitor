package main

import (
	"slices"
	"strings"
	"testing"
)

func TestPieces(t *testing.T) {
	got := pieces("ab  ──────────── x")
	want := []string{"ab", "  ", "────────", "────", " ", "x"}
	if !slices.Equal(got, want) {
		t.Errorf("pieces: %q", got)
	}
}

func TestSVGPlacesWordsOnTheGrid(t *testing.T) {
	svg := toSVG("\x1b[1mJOB\x1b[0m  \x1b[41mx\x1b[0m…y", 10)
	for _, want := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg" width="108"`, // 10 cells and the padding
		`x="12.0" y="25.0" fill="#c5c8c6" textLength="25.2" lengthAdjust="spacingAndGlyphs" font-weight="bold">JOB</text>`,
		`<rect x="54.0"`, // the red cell, 5 cells in
		`x="54.0" y="25.0" fill="#c5c8c6" textLength="8.4"`,
		`>…y</text>`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("no %q in\n%s", want, svg)
		}
	}
}
