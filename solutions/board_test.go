package solutions

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/fzerorubigd/pentomino-solver/day"
)

func TestTheBoardSolverFindsAWholeBoardForTheDay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	var first string
	err := BoardSolver(day.Standard)(ctx, jdec9, func(cells string) {
		if first == "" {
			first = cells
			t.Logf("first solution after %s", time.Since(start).Round(time.Millisecond))
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("solve error = %v", err)
	}

	if len(first) != boardWidth*boardHeight {
		t.Fatalf("%d cells", len(first))
	}
	// Four date cells and the six unused cells of the last row are blocked.
	if n := strings.Count(first, "O"); n != 10 {
		t.Errorf("%d blocked cells in %s", n, first)
	}
	for _, piece := range "FILNPTUVWXYZ" {
		if n := strings.Count(first, string(piece)); n != 5 {
			t.Errorf("piece %c covers %d cells", piece, n)
		}
	}
}

func TestTheBoardSolverRefusesAYearTheBoardHasNoCellFor(t *testing.T) {
	old := day.Day{Calendar: day.Gregorian, Year: 2016, Month: 12, Day: 9}
	err := BoardSolver(day.Standard)(context.Background(), old, func(string) {
		t.Error("found a solution")
	})
	if !errors.Is(err, day.ErrOutOfRange) {
		t.Errorf("solve error = %v", err)
	}
}

func TestPNGDrawsTheBoardWithItsDate(t *testing.T) {
	cells := strings.Repeat("F", boardWidth*boardHeight)
	b, err := PNG(Pick{Day: dec9, Cells: cells})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	// 20 pixels a cell, and a 20 pixel footer for the date.
	if got := img.Bounds().Size(); got.X != 200 || got.Y != 160 {
		t.Errorf("image is %v", got)
	}

	if _, err := PNG(Pick{Day: dec9, Cells: "short"}); err == nil {
		t.Error("drew a board from five cells")
	}
}
