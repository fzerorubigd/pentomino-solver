// Package day names a day on one of the two calendar boards and turns it into
// the cells the board blocks out.
package day

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mshafiee/jalali"
)

// Calendar is the board a day is set on.
type Calendar int

const (
	Gregorian Calendar = iota
	Jalali
)

func (c Calendar) String() string {
	if c == Jalali {
		return "jalali"
	}
	return "gregorian"
}

// Board is a calendar board's span of years: each calendar's first year cell
// and how many year cells follow. The board blocks out one weekday, day, month
// and year cell for a date, and can be set only for years it has a cell for.
type Board struct {
	FirstGregorian int
	FirstJalali    int
	Years          int
}

// Standard is the board with ten year cells, from 2025 and from 1404.
var Standard = Board{FirstGregorian: 2025, FirstJalali: 1404, Years: 10}

// FirstYear is the year in the board's first year cell on calendar c.
func (b Board) FirstYear(c Calendar) int {
	if c == Jalali {
		return b.FirstJalali
	}
	return b.FirstGregorian
}

// LastYear is the year in the board's last year cell on calendar c.
func (b Board) LastYear(c Calendar) int {
	return b.FirstYear(c) + b.Years - 1
}

// Has reports whether the board has a cell for the day's year.
func (b Board) Has(d Day) bool {
	return d.Year >= b.FirstYear(d.Calendar) && d.Year <= b.LastYear(d.Calendar)
}

// Day is a date on one calendar.
type Day struct {
	Calendar Calendar
	Year     int
	Month    int
	Day      int
}

var (
	// ErrFormat means the text is not a year, month and day.
	ErrFormat = errors.New("not a date")
	// ErrInvalid means the date does not exist on its calendar.
	ErrInvalid = errors.New("no such date")
	// ErrOutOfRange means the board has no cell for the year.
	ErrOutOfRange = errors.New("year not on the board")
)

var dateText = regexp.MustCompile(`^(\d{4})\s*[/.\-]\s*(\d{1,2})\s*[/.\-]\s*(\d{1,2})$`)

// Parse reads year/month/day on calendar c. Zero padding is optional, and
// "-" or "." may stand for "/". Persian and Arabic digits are read as digits.
func (b Board) Parse(c Calendar, text string) (Day, error) {
	parts := dateText.FindStringSubmatch(asciiDigits(strings.TrimSpace(text)))
	if parts == nil {
		return Day{}, ErrFormat
	}
	y, _ := strconv.Atoi(parts[1])
	m, _ := strconv.Atoi(parts[2])
	d, _ := strconv.Atoi(parts[3])
	return b.New(c, y, m, d)
}

// New checks that the board has a cell for the year and that the date exists
// on calendar c.
func (b Board) New(c Calendar, year, month, d int) (Day, error) {
	day := Day{Calendar: c, Year: year, Month: month, Day: d}
	if !b.Has(day) {
		return Day{}, ErrOutOfRange
	}
	if month < 1 || month > 12 || d < 1 || d > daysIn(c, year, month) {
		return Day{}, ErrInvalid
	}
	return day, nil
}

func daysIn(c Calendar, year, month int) int {
	if c == Jalali {
		return jalali.Date(year, jalali.Month(month), 1, 0, 0, 0, 0, time.UTC).DaysInMonth()
	}
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// Of is the date of t, in t's location, on calendar c. It does not check
// that a board has the year; use Board.Has for that.
func Of(c Calendar, t time.Time) Day {
	if c == Jalali {
		j := jalali.ToJalali(t)
		return Day{Calendar: Jalali, Year: j.Year(), Month: int(j.Month()), Day: j.Day()}
	}
	return Day{Calendar: Gregorian, Year: t.Year(), Month: int(t.Month()), Day: t.Day()}
}

// Cells returns the weekday, day, month and year cells the day blocks out on
// the board, in the numbering the pcalendar command takes: weekday 1 to 7,
// day 1 to 31, month 1 to 12, and year from 1 for the board's first year
// cell. The day must be one the board has.
func (b Board) Cells(d Day) (weekday, dayOfMonth, month, year int) {
	g := d.gregorian()
	if d.Calendar == Jalali {
		weekday = int(jalali.ToJalali(g).Weekday()) + 2
		if weekday > 7 {
			weekday -= 7
		}
	} else {
		weekday = int(g.Weekday()) + 1
	}
	return weekday, d.Day, d.Month, d.Year - b.FirstYear(d.Calendar) + 1
}

func (d Day) gregorian() time.Time {
	if d.Calendar == Jalali {
		return jalali.Date(d.Year, jalali.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC).ToGregorian()
	}
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
}

// String is the date as yyyy-mm-dd on its own calendar.
func (d Day) String() string {
	return fmt.Sprintf("%d-%02d-%02d", d.Year, d.Month, d.Day)
}

// Key names the day uniquely across both calendars.
func (d Day) Key() string {
	return d.Calendar.String() + "-" + d.String()
}

func asciiDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		}
		return r
	}, s)
}
