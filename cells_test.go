package psolver

import (
	"testing"
)

func TestCellsRoundTrip(t *testing.T) {
	m := NewMatrix(3, 2)
	m.data[0] = 'O'
	m.data[4] = 'X'

	cells := m.Cells()
	if cells != "O...X." {
		t.Fatalf("Cells() = %q", cells)
	}

	back, err := NewMatrixFromCells(3, 2, cells)
	if err != nil {
		t.Fatal(err)
	}
	if back.String() != m.String() {
		t.Errorf("round trip:\n%s\nwant\n%s", back.String(), m.String())
	}
	if back.isFull() {
		t.Error("the empty cells came back filled")
	}
}

func TestNewMatrixFromCellsRefusesAWrongSize(t *testing.T) {
	if _, err := NewMatrixFromCells(3, 2, "O...X"); err == nil {
		t.Error("five cells cannot fill a 3x2 board")
	}
}
