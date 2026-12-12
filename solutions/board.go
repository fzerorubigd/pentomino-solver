package solutions

import (
	"bytes"
	"context"
	"fmt"

	psolver "github.com/fzerorubigd/pentomino-solver"
	"github.com/fzerorubigd/pentomino-solver/day"
)

// The calendar board's size.
const boardWidth, boardHeight = 10, 7

// BoardSolver solves board b for a day with the twelve pentominoes. When ctx
// ends the solve returns at once. The solver itself cannot be stopped, so its
// goroutines then stay blocked until the process exits; this is meant for
// shutdown only.
func BoardSolver(b day.Board) Solver {
	return func(ctx context.Context, d day.Day, found func(cells string)) error {
		if !b.Has(d) {
			return fmt.Errorf("%s: %w", d.Key(), day.ErrOutOfRange)
		}
		w, dd, m, y := b.Cells(d)
		cal := psolver.NewPersianCalendar()
		// SetDate counts the year cell from 1404.
		if err := cal.SetDate(w, dd, m, y+1403); err != nil {
			return err
		}
		answers := make(chan *psolver.Matrix, 10)
		psolver.Solve(&cal.Matrix, psolver.New12(), answers)
		for {
			select {
			case a, ok := <-answers:
				if !ok {
					return nil
				}
				found(a.Cells())
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

// PNG draws a picked solution, with its date under the board.
func PNG(p Pick) ([]byte, error) {
	m, err := psolver.NewMatrixFromCells(boardWidth, boardHeight, p.Cells)
	if err != nil {
		return nil, err
	}
	m.Footer = p.Day.String()
	var buf bytes.Buffer
	if err := psolver.NewPNGExporter().Export(m, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
