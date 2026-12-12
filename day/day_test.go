package day

import (
	"errors"
	"testing"
	"time"

	"github.com/mshafiee/jalali"
)

func TestParse(t *testing.T) {
	cases := []struct {
		cal  Calendar
		text string
		want Day
		err  error
	}{
		{Gregorian, "2026/12/9", Day{Gregorian, 2026, 12, 9}, nil},
		{Gregorian, "2026/09/8", Day{Gregorian, 2026, 9, 8}, nil},
		{Gregorian, "2026/9/8", Day{Gregorian, 2026, 9, 8}, nil},
		{Gregorian, "2026/9/08", Day{Gregorian, 2026, 9, 8}, nil},
		{Gregorian, " 2026 / 9 / 08 ", Day{Gregorian, 2026, 9, 8}, nil},
		{Gregorian, "2026-9-8", Day{Gregorian, 2026, 9, 8}, nil},
		{Gregorian, "2026.9.8", Day{Gregorian, 2026, 9, 8}, nil},
		{Gregorian, "2028/2/29", Day{Gregorian, 2028, 2, 29}, nil},
		{Gregorian, "2025/1/1", Day{Gregorian, 2025, 1, 1}, nil},
		{Gregorian, "2034/12/31", Day{Gregorian, 2034, 12, 31}, nil},
		{Jalali, "1405/12/8", Day{Jalali, 1405, 12, 8}, nil},
		{Jalali, "۱۴۰۵/۱۲/۸", Day{Jalali, 1405, 12, 8}, nil},
		{Jalali, "1404/1/1", Day{Jalali, 1404, 1, 1}, nil},
		{Jalali, "1413/12/29", Day{Jalali, 1413, 12, 29}, nil},
		{Jalali, "1404/6/31", Day{Jalali, 1404, 6, 31}, nil},

		{Gregorian, "", Day{}, ErrFormat},
		{Gregorian, "tomorrow", Day{}, ErrFormat},
		{Gregorian, "2026/12", Day{}, ErrFormat},
		{Gregorian, "26/12/9", Day{}, ErrFormat},
		{Gregorian, "2026/123/9", Day{}, ErrFormat},
		{Gregorian, "2026/12/9/1", Day{}, ErrFormat},
		{Gregorian, "2026/2/29", Day{}, ErrInvalid},
		{Gregorian, "2026/4/31", Day{}, ErrInvalid},
		{Gregorian, "2026/13/1", Day{}, ErrInvalid},
		{Gregorian, "2026/0/1", Day{}, ErrInvalid},
		{Gregorian, "2026/1/0", Day{}, ErrInvalid},
		{Jalali, "1404/7/31", Day{}, ErrInvalid},
		{Jalali, "1405/12/30", Day{}, ErrInvalid},
		{Gregorian, "2016/12/9", Day{}, ErrOutOfRange},
		{Gregorian, "2024/12/31", Day{}, ErrOutOfRange},
		{Gregorian, "2035/1/1", Day{}, ErrOutOfRange},
		{Gregorian, "0000/1/1", Day{}, ErrOutOfRange},
		{Jalali, "1403/12/30", Day{}, ErrOutOfRange},
		{Jalali, "1414/1/1", Day{}, ErrOutOfRange},
		{Jalali, "2026/12/9", Day{}, ErrOutOfRange},
	}
	for _, tc := range cases {
		got, err := Standard.Parse(tc.cal, tc.text)
		if !errors.Is(err, tc.err) {
			t.Errorf("Parse(%v, %q) error = %v, want %v", tc.cal, tc.text, err, tc.err)
			continue
		}
		if got != tc.want {
			t.Errorf("Parse(%v, %q) = %+v, want %+v", tc.cal, tc.text, got, tc.want)
		}
	}
}

// pcalendarMapping is the conversion the pcalendar command made by hand,
// kept here so every board Cells sets matches the ones the command set
// before.
func pcalendarMapping(date time.Time, j bool) (int, int, int, int) {
	if j {
		jDate := jalali.ToJalali(date)
		wd := int(jDate.Weekday()) + 2
		if wd > 7 {
			wd -= 7
		}
		return wd, jDate.Day(), int(jDate.Month()), jDate.Year() - 1403
	}
	return int(date.Weekday()) + 1, date.Day(), int(date.Month()), date.Year() - 2024
}

func TestBoardMatchesThePcalendarMapping(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	end := time.Date(2035, 3, 21, 0, 0, 0, 0, berlin)
	for date := time.Date(2025, 1, 1, 12, 0, 0, 0, berlin); date.Before(end); date = date.AddDate(0, 0, 1) {
		for _, c := range []Calendar{Gregorian, Jalali} {
			d := Of(c, date)
			if !Standard.Has(d) {
				continue
			}
			w, dd, m, y := Standard.Cells(d)
			ww, wd, wm, wy := pcalendarMapping(date, c == Jalali)
			if w != ww || dd != wd || m != wm || y != wy {
				t.Fatalf("%s: Cells() = %d %d %d %d, pcalendar had %d %d %d %d", d.Key(), w, dd, m, y, ww, wd, wm, wy)
			}
			if y < 1 || y > 10 || w < 1 || w > 7 {
				t.Fatalf("%s: cell out of the board: weekday %d year %d", d.Key(), w, y)
			}
			back, err := Standard.New(c, d.Year, d.Month, d.Day)
			if err != nil || back != d {
				t.Fatalf("%s does not round trip through New: %v", d.Key(), err)
			}
			seen++
		}
	}
	// Ten years on each board.
	if seen < 2*3652 {
		t.Errorf("only %d days checked", seen)
	}
}

func TestOfUsesTheTimesOwnLocation(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	// 23:30 UTC on 12 December is already 13 December in Berlin.
	at := time.Date(2026, 12, 12, 23, 30, 0, 0, time.UTC).In(berlin)
	if got := Of(Gregorian, at); got != (Day{Gregorian, 2026, 12, 13}) {
		t.Errorf("Of = %+v", got)
	}
}

func TestKeyTellsTheCalendarsApart(t *testing.T) {
	g := Day{Gregorian, 1405, 1, 1}
	j := Day{Jalali, 1405, 1, 1}
	if g.Key() == j.Key() {
		t.Errorf("both keys are %q", g.Key())
	}
	if j.Key() != "jalali-1405-01-01" || j.String() != "1405-01-01" {
		t.Errorf("Key %q String %q", j.Key(), j.String())
	}
}

func TestAnotherBoardIsJustAnotherValue(t *testing.T) {
	wider := Board{FirstGregorian: 2025, FirstJalali: 1404, Years: 20}
	if _, err := Standard.Parse(Gregorian, "2040/1/1"); !errors.Is(err, ErrOutOfRange) {
		t.Errorf("the standard board took 2040: %v", err)
	}
	d, err := wider.Parse(Gregorian, "2040/1/1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, y := wider.Cells(d); y != 16 {
		t.Errorf("2040 is year cell %d, want 16", y)
	}
	if wider.LastYear(Jalali) != 1423 {
		t.Errorf("LastYear(Jalali) = %d", wider.LastYear(Jalali))
	}
}
