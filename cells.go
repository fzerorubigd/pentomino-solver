package psolver

import "fmt"

// Cells returns the board row by row as one string, one byte per cell. An
// empty cell is '.', as in String.
func (m *Matrix) Cells() string {
	b := make([]byte, len(m.data))
	for i, c := range m.data {
		if c == 0 {
			c = '.'
		}
		b[i] = c
	}
	return string(b)
}

// NewMatrixFromCells builds a w by h board from a string written by Cells.
func NewMatrixFromCells(w, h int, cells string) (*Matrix, error) {
	if len(cells) != w*h {
		return nil, fmt.Errorf("%d cells do not fill a %dx%d board", len(cells), w, h)
	}
	m := NewMatrix(w, h)
	for i := 0; i < len(cells); i++ {
		if cells[i] != '.' {
			m.data[i] = cells[i]
		}
	}
	return m, nil
}
