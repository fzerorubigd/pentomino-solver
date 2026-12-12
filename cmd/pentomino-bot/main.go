// Command pentomino-bot is a Telegram bot that replies to date commands with
// a solution of the calendar pentomino puzzle. It reads its token from the
// TELEGRAM_BOT_TOKEN environment variable and polls for updates, so it needs
// no public address.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/go-telegram/bot"

	"github.com/fzerorubigd/pentomino-solver/day"
	"github.com/fzerorubigd/pentomino-solver/solutions"
	"github.com/fzerorubigd/pentomino-solver/telegram"
)

func main() {
	if err := run(); err != nil {
		slog.Error("pentomino-bot stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		dataDir  string
		maxSolve int
		ahead    int
		zone     string
		wait     time.Duration
		apiURL   string
	)
	flag.StringVar(&dataDir, "data", "data", "Directory that keeps the solutions and the index")
	flag.IntVar(&maxSolve, "solves", 3, "How many days may be solved at once")
	flag.IntVar(&ahead, "ahead", 3, "How many days after today to solve in advance, every midnight")
	flag.StringVar(&zone, "timezone", "Europe/Berlin", "Time zone that decides when a day starts")
	flag.DurationVar(&wait, "wait", 10*time.Minute, "How long a reply waits for a day being solved")
	flag.StringVar(&apiURL, "api-url", "", "Bot API server to use instead of Telegram's, such as a local one")
	flag.Parse()

	token := os.Getenv("TELEGRAM_BOT_TOKEN")
	if token == "" {
		return errors.New("TELEGRAM_BOT_TOKEN is not set")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	board := day.Standard
	svc, err := solutions.New(dataDir, solutions.BoardSolver(board), maxSolve, log)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	h := &telegram.Handler{Solutions: svc, Board: board, Location: loc, Wait: wait, Log: log}
	opts := []bot.Option{bot.WithDefaultHandler(h.Handle)}
	if apiURL != "" {
		opts = append(opts, bot.WithServerURL(apiURL))
	}
	b, err := bot.New(token, opts...)
	if err != nil {
		return fmt.Errorf("connecting to Telegram: %w", err)
	}
	me, err := b.GetMe(ctx)
	if err != nil {
		return fmt.Errorf("connecting to Telegram: %w", err)
	}
	h.Username = me.Username

	go warmEveryMidnight(ctx, svc, board, loc, ahead)

	log.Info("pentomino-bot started", "bot", me.Username, "data", dataDir)
	b.Start(ctx)
	// Solves still running are dropped here. What they found so far is on disk,
	// and the next start solves those days again.
	return nil
}

// warmEveryMidnight solves the coming days now and again each time a day
// starts in loc.
func warmEveryMidnight(ctx context.Context, svc *solutions.Service, board day.Board, loc *time.Location, ahead int) {
	for {
		now := time.Now().In(loc)
		svc.Warm(solutions.Upcoming(board, now, ahead)...)
		t := time.NewTimer(time.Until(nextMidnight(now)))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// nextMidnight is the start of the day after now's, in now's location.
func nextMidnight(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
}
