// Package telegram answers chat commands with solution images. It only reads
// commands and sends replies; the solutions package does the work.
package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/fzerorubigd/pentomino-solver/day"
	"github.com/fzerorubigd/pentomino-solver/solutions"
)

// Handler turns commands into replies.
type Handler struct {
	// Solutions hands out the images.
	Solutions *solutions.Service
	// Board decides which years can be asked for.
	Board day.Board
	// Location decides when tomorrow starts.
	Location *time.Location
	// Username is the bot's own, so a command addressed to another bot in a
	// group is left alone.
	Username string
	// Wait bounds how long a reply waits for an unsolved day.
	Wait time.Duration
	Log  *slog.Logger
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Reply is what the bot sends back: a photo with a caption, or text.
type Reply struct {
	Photo   []byte
	Caption string
	Text    string
}

const help = `Send me a command and I reply with one solution of the calendar pentomino puzzle. Each time a day is asked for, the next of its solutions comes back.

/tomorrow - tomorrow on the Gregorian board
/jtomorrow - tomorrow on the Jalali board
/date 2026/12/9 - a Gregorian date
/jdate 1405/9/18 - a Jalali date

Privacy: this bot keeps nothing about you. No messages, user IDs or history are stored; only the puzzle solutions are.`

// Answer returns the reply to a message's text. It returns false for a
// message the bot should not answer: anything but a command, or a command
// for another bot. In a private chat, anything that is not one of the
// commands gets the help text. working, if not nil, is called once the reply
// is known to be a solution, before any wait for one.
func (h *Handler) Answer(ctx context.Context, text string, private bool, working func()) (Reply, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return Reply{Text: help}, private
	}
	name, target, _ := strings.Cut(strings.TrimPrefix(fields[0], "/"), "@")
	if target != "" && !strings.EqualFold(target, h.Username) {
		return Reply{}, false
	}
	arg := strings.Join(fields[1:], " ")

	switch strings.ToLower(name) {
	case "tomorrow":
		return h.solution(ctx, day.Of(day.Gregorian, h.tomorrow()), working), true
	case "jtomorrow":
		return h.solution(ctx, day.Of(day.Jalali, h.tomorrow()), working), true
	case "date":
		return h.date(ctx, day.Gregorian, arg, working), true
	case "jdate":
		return h.date(ctx, day.Jalali, arg, working), true
	case "start", "help":
		return Reply{Text: help}, true
	}
	return Reply{Text: help}, private
}

func (h *Handler) tomorrow() time.Time {
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	return now().In(h.Location).AddDate(0, 0, 1)
}

func (h *Handler) date(ctx context.Context, c day.Calendar, arg string, working func()) Reply {
	example := "/date 2026/12/9"
	if c == day.Jalali {
		example = "/jdate 1405/9/18"
	}
	if arg == "" {
		return Reply{Text: "Which day? Write it as year/month/day, for example " + example + "."}
	}
	d, err := h.Board.Parse(c, arg)
	switch {
	case errors.Is(err, day.ErrFormat):
		return Reply{Text: fmt.Sprintf("I could not read %q as a date. Write it as year/month/day, for example %s.", arg, example)}
	case errors.Is(err, day.ErrInvalid):
		return Reply{Text: fmt.Sprintf("%s is not a day on the %s calendar.", arg, title(c))}
	case errors.Is(err, day.ErrOutOfRange):
		return h.outOfRange(c)
	case err != nil:
		return Reply{Text: "I could not read that date."}
	}
	return h.solution(ctx, d, working)
}

func (h *Handler) outOfRange(c day.Calendar) Reply {
	return Reply{Text: fmt.Sprintf("The %s board has years %d to %d only.", title(c), h.Board.FirstYear(c), h.Board.LastYear(c))}
}

func (h *Handler) solution(ctx context.Context, d day.Day, working func()) Reply {
	if !h.Board.Has(d) {
		return h.outOfRange(d.Calendar)
	}
	if working != nil {
		working()
	}
	ctx, cancel := context.WithTimeout(ctx, h.Wait)
	defer cancel()
	p, err := h.Solutions.Next(ctx, d)
	if errors.Is(err, context.DeadlineExceeded) {
		return Reply{Text: "That day is still being solved. Please ask again in a minute."}
	}
	if err != nil {
		h.Log.Error("could not pick a solution", "day", d.Key(), "err", err)
		return Reply{Text: "Something went wrong. Please try again later."}
	}
	img, err := solutions.PNG(p)
	if err != nil {
		h.Log.Error("could not draw a solution", "day", d.Key(), "err", err)
		return Reply{Text: "Something went wrong. Please try again later."}
	}
	return Reply{Photo: img, Caption: caption(p)}
}

func caption(p solutions.Pick) string {
	of := fmt.Sprintf("solution %d of %d", p.N, p.Known)
	if !p.Complete {
		of = fmt.Sprintf("solution %d (%d found so far)", p.N, p.Known)
	}
	return fmt.Sprintf("%s %s, %s", title(p.Day.Calendar), p.Day, of)
}

func title(c day.Calendar) string {
	if c == day.Jalali {
		return "Jalali"
	}
	return "Gregorian"
}

// Handle is a bot.HandlerFunc: it answers a message and sends the reply.
func (h *Handler) Handle(ctx context.Context, b *bot.Bot, u *models.Update) {
	msg := u.Message
	if msg == nil || msg.Text == "" {
		return
	}
	private := msg.Chat.Type == models.ChatTypePrivate
	working := func() {
		_, _ = b.SendChatAction(ctx, &bot.SendChatActionParams{
			ChatID:          msg.Chat.ID,
			MessageThreadID: msg.MessageThreadID,
			Action:          models.ChatActionUploadPhoto,
		})
	}
	r, ok := h.Answer(ctx, msg.Text, private, working)
	if !ok {
		return
	}
	reply := &models.ReplyParameters{MessageID: msg.ID, AllowSendingWithoutReply: true}
	var err error
	if r.Photo != nil {
		_, err = b.SendPhoto(ctx, &bot.SendPhotoParams{
			ChatID:          msg.Chat.ID,
			MessageThreadID: msg.MessageThreadID,
			Photo:           &models.InputFileUpload{Filename: "solution.png", Data: bytes.NewReader(r.Photo)},
			Caption:         r.Caption,
			ReplyParameters: reply,
		})
	} else {
		_, err = b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID:          msg.Chat.ID,
			MessageThreadID: msg.MessageThreadID,
			Text:            r.Text,
			ReplyParameters: reply,
		})
	}
	if err != nil {
		// Nothing about the chat is logged: the bot keeps nothing about the
		// people who use it.
		h.Log.Error("could not send a reply", "err", err)
	}
}
