package solutions

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/fzerorubigd/pentomino-solver/day"
)

// store keeps each day's solutions in its own JSON file, under a directory per
// calendar, and every day's index in one SQLite database. Nothing is ever
// deleted.
type store struct {
	dir string
	db  *sql.DB
}

type savedDay struct {
	Complete  bool     `json:"complete"`
	Solutions []string `json:"solutions"`
}

func newStore(dir string) (*store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "index.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS days (
		calendar TEXT NOT NULL,
		date     TEXT NOT NULL,
		next     INTEGER NOT NULL DEFAULT 0,
		total    INTEGER NOT NULL DEFAULT 0,
		complete INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (calendar, date)
	)`)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("index database: %w", err)
	}
	return &store{dir: dir, db: db}, nil
}

func (s *store) close() error {
	return s.db.Close()
}

func (s *store) path(d day.Day) string {
	return filepath.Join(s.dir, d.Calendar.String(), d.String()+".json")
}

// load returns the day's saved solutions and the place of the next one to hand
// out. A day never saved has none.
func (s *store) load(d day.Day) (savedDay, int, error) {
	var saved savedDay
	b, err := os.ReadFile(s.path(d))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return saved, 0, err
	default:
		if err := json.Unmarshal(b, &saved); err != nil {
			return saved, 0, fmt.Errorf("%s: %w", s.path(d), err)
		}
	}

	var next int
	err = s.db.QueryRow(`SELECT next FROM days WHERE calendar = ? AND date = ?`, d.Calendar.String(), d.String()).Scan(&next)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return saved, 0, err
	}
	return saved, next, nil
}

// saveSolutions replaces the day's file and records its total in the index.
func (s *store) saveSolutions(d day.Day, solutions []string, complete bool) error {
	b, err := json.Marshal(savedDay{Complete: complete, Solutions: solutions})
	if err != nil {
		return err
	}
	if err := writeFile(s.path(d), b); err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO days (calendar, date, total, complete) VALUES (?, ?, ?, ?)
		ON CONFLICT (calendar, date) DO UPDATE SET total = excluded.total, complete = excluded.complete`,
		d.Calendar.String(), d.String(), len(solutions), complete)
	return err
}

// saveIndex records the place of the day's next solution to hand out.
func (s *store) saveIndex(d day.Day, next int) error {
	_, err := s.db.Exec(`INSERT INTO days (calendar, date, next) VALUES (?, ?, ?)
		ON CONFLICT (calendar, date) DO UPDATE SET next = excluded.next`,
		d.Calendar.String(), d.String(), next)
	return err
}

// writeFile replaces path in one step, so a crash leaves the old file or the
// new one and never part of either.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
