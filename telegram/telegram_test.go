package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/fzerorubigd/pentomino-solver/day"
	"github.com/fzerorubigd/pentomino-solver/solutions"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// boards is a solver that finds the same three full boards for every day.
func boards(_ context.Context, d day.Day, found func(string)) error {
	for _, p := range "FIL" {
		found(strings.Repeat(string(p), 70))
	}
	return nil
}

func newHandler(t *testing.T) (*Handler, *[]day.Day) {
	t.Helper()
	var asked []day.Day
	var mu sync.Mutex
	solve := func(ctx context.Context, d day.Day, found func(string)) error {
		mu.Lock()
		asked = append(asked, d)
		mu.Unlock()
		return boards(ctx, d, found)
	}
	svc, err := solutions.New(t.TempDir(), solve, 3, quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	berlin, _ := time.LoadLocation("Europe/Berlin")
	return &Handler{
		Solutions: svc,
		Board:     day.Standard,
		Location:  berlin,
		Username:  "calendarbot",
		Wait:      5 * time.Second,
		Log:       quiet,
		// 23:30 UTC on 12 December: already the 13th in Berlin.
		Now: func() time.Time { return time.Date(2026, 12, 12, 23, 30, 0, 0, time.UTC) },
	}, &asked
}

func TestCommandsAnswerWithTheDaysSolution(t *testing.T) {
	cases := []struct {
		text    string
		caption string
	}{
		{"/tomorrow", "Gregorian 2026-12-14, solution 1"},
		{"/jtomorrow", "Jalali 1405-09-23, solution 1"},
		{"/date 2026/9/8", "Gregorian 2026-09-08, solution 1"},
		{"/date 2026/09/8", "Gregorian 2026-09-08, solution 2"},
		{"/date@calendarbot 2026/9/08", "Gregorian 2026-09-08, solution 3"},
		{"/DATE 2026/9/8", "Gregorian 2026-09-08, solution 1"},
		{"/jdate 1405/12/8", "Jalali 1405-12-08, solution 1"},
		{"/jdate ۱۴۰۵/۱۲/۸", "Jalali 1405-12-08, solution 2"},
	}
	h, _ := newHandler(t)
	for _, tc := range cases {
		r, ok := h.Answer(context.Background(), tc.text, false, nil)
		if !ok || r.Photo == nil {
			t.Errorf("%s: reply %+v, %v", tc.text, r, ok)
			continue
		}
		// The solve may still be running, so the caption's tail varies.
		if !strings.HasPrefix(r.Caption, tc.caption+" ") {
			t.Errorf("%s: caption %q, want it to start %q", tc.text, r.Caption, tc.caption)
		}
		if _, err := png.Decode(bytes.NewReader(r.Photo)); err != nil {
			t.Errorf("%s: %v", tc.text, err)
		}
	}
}

func TestTheCaptionSaysWhetherTheListIsWhole(t *testing.T) {
	d := day.Day{Calendar: day.Jalali, Year: 1405, Month: 9, Day: 18}
	if got := caption(solutions.Pick{Day: d, N: 4, Known: 463, Complete: true}); got != "Jalali 1405-09-18, solution 4 of 463" {
		t.Errorf("complete: %q", got)
	}
	if got := caption(solutions.Pick{Day: d, N: 4, Known: 12}); got != "Jalali 1405-09-18, solution 4 (12 found so far)" {
		t.Errorf("still solving: %q", got)
	}
}

func TestTomorrowIsTheDayAfterTodayInTheBotsTimeZone(t *testing.T) {
	h, _ := newHandler(t)
	// Ten minutes before midnight in Berlin, tomorrow is still the 13th.
	h.Now = func() time.Time { return time.Date(2026, 12, 12, 22, 50, 0, 0, time.UTC) }
	r, _ := h.Answer(context.Background(), "/tomorrow", true, nil)
	if !strings.HasPrefix(r.Caption, "Gregorian 2026-12-13,") {
		t.Errorf("caption %q", r.Caption)
	}
}

func TestBadDatesGetAFriendlyAnswer(t *testing.T) {
	cases := []struct{ text, want string }{
		{"/date", "Which day? Write it as year/month/day, for example /date 2026/12/9."},
		{"/jdate", "Which day? Write it as year/month/day, for example /jdate 1405/9/18."},
		{"/date next friday", `I could not read "next friday" as a date. Write it as year/month/day, for example /date 2026/12/9.`},
		{"/date 2026/2/30", "2026/2/30 is not a day on the Gregorian calendar."},
		{"/jdate 1405/12/30", "1405/12/30 is not a day on the Jalali calendar."},
		{"/date 2016/12/9", "The Gregorian board has years 2025 to 2034 only."},
		{"/jdate 1403/1/1", "The Jalali board has years 1404 to 1413 only."},
	}
	h, asked := newHandler(t)
	for _, tc := range cases {
		r, ok := h.Answer(context.Background(), tc.text, false, func() { t.Errorf("%s: started on a solution", tc.text) })
		if !ok || r.Text != tc.want || r.Photo != nil {
			t.Errorf("%s: reply %q, %v; want %q", tc.text, r.Text, ok, tc.want)
		}
	}
	if len(*asked) != 0 {
		t.Errorf("solved %v", *asked)
	}
}

func TestTomorrowPastTheBoardsLastYearSaysSo(t *testing.T) {
	h, _ := newHandler(t)
	h.Now = func() time.Time { return time.Date(2034, 12, 31, 12, 0, 0, 0, time.UTC) }
	r, _ := h.Answer(context.Background(), "/tomorrow", true, nil)
	if r.Text != "The Gregorian board has years 2025 to 2034 only." {
		t.Errorf("reply %+v", r)
	}
}

func TestWhatTheBotAnswersAndWhatItLeavesAlone(t *testing.T) {
	cases := []struct {
		text    string
		private bool
		answer  bool
	}{
		{"hello", true, true},
		{"hello", false, false},
		{"/start", false, true},
		{"/help", false, true},
		{"/weather", true, true},
		{"/weather", false, false},
		{"/date@otherbot 2026/9/8", false, false},
		{"/date@otherbot 2026/9/8", true, false},
		{"/tomorrow@CalendarBot", false, true},
	}
	h, _ := newHandler(t)
	for _, tc := range cases {
		r, ok := h.Answer(context.Background(), tc.text, tc.private, nil)
		if ok != tc.answer {
			t.Errorf("%q in a private chat %v: answered %v (%+v)", tc.text, tc.private, ok, r)
		}
	}
}

func TestASlowSolveTellsTheUserToComeBack(t *testing.T) {
	h, _ := newHandler(t)
	block := make(chan struct{})
	defer close(block)
	svc, err := solutions.New(t.TempDir(), func(ctx context.Context, _ day.Day, _ func(string)) error {
		select {
		case <-block:
		case <-ctx.Done():
		}
		return nil
	}, 3, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close() }()
	h.Solutions = svc
	h.Wait = 50 * time.Millisecond

	worked := false
	r, _ := h.Answer(context.Background(), "/tomorrow", true, func() { worked = true })
	if r.Text != "That day is still being solved. Please ask again in a minute." {
		t.Errorf("reply %+v", r)
	}
	if !worked {
		t.Error("the chat was not told a photo is on its way")
	}
}

// fakeTelegram serves the few Bot API methods the bot calls. It hands out the
// given updates on the first poll and records every request after that.
type fakeTelegram struct {
	updates []map[string]any

	mu    sync.Mutex
	polls int
	calls []call
	sent  chan call
}

type call struct {
	method string
	fields map[string]string
	photo  []byte
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	var result any
	c := call{method: method, fields: map[string]string{}}
	if err := r.ParseMultipartForm(1 << 20); err == nil {
		for k, v := range r.MultipartForm.Value {
			c.fields[k] = v[0]
		}
		if fh := r.MultipartForm.File["photo"]; len(fh) > 0 {
			file, _ := fh[0].Open()
			c.photo, _ = io.ReadAll(file)
		}
	}
	switch method {
	case "getMe":
		result = map[string]any{"id": 1, "is_bot": true, "first_name": "Calendar", "username": "calendarbot"}
	case "getUpdates":
		f.mu.Lock()
		f.polls++
		first := f.polls == 1
		f.mu.Unlock()
		if first {
			result = f.updates
		} else {
			time.Sleep(20 * time.Millisecond)
			result = []any{}
		}
	default:
		f.mu.Lock()
		f.calls = append(f.calls, c)
		f.mu.Unlock()
		if method != "sendChatAction" {
			f.sent <- c
		}
		result = map[string]any{"message_id": 99, "date": 0, "chat": map[string]any{"id": 7, "type": "private"}}
		if method == "sendChatAction" {
			result = true
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func message(id int, chatType, text string) map[string]any {
	return map[string]any{
		"update_id": id,
		"message": map[string]any{
			"message_id": id,
			"date":       0,
			"chat":       map[string]any{"id": 7, "type": chatType},
			"text":       text,
		},
	}
}

func TestTheBotRepliesOverTheBotAPI(t *testing.T) {
	fake := &fakeTelegram{sent: make(chan call, 10), updates: []map[string]any{
		message(1, "private", "/date 2026/9/8"),
		message(2, "group", "/date 2016/1/1"),
		message(3, "group", "just chatting"),
	}}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	h, _ := newHandler(t)
	b, err := bot.New("123:fake", bot.WithServerURL(srv.URL), bot.WithDefaultHandler(h.Handle))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Start(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	got := map[string]call{}
	for range 2 {
		select {
		case c := <-fake.sent:
			got[c.method] = c
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d replies", len(got))
		}
	}

	photo := got["sendPhoto"]
	if !strings.HasPrefix(photo.fields["caption"], "Gregorian 2026-09-08, solution 1 ") || photo.fields["chat_id"] != "7" {
		t.Errorf("photo fields %v", photo.fields)
	}
	if !strings.Contains(photo.fields["reply_parameters"], `"message_id":1`) {
		t.Errorf("the photo does not reply to its command: %v", photo.fields)
	}
	if _, err := png.Decode(bytes.NewReader(photo.photo)); err != nil {
		t.Errorf("photo: %v", err)
	}

	if !strings.Contains(got["sendMessage"].fields["text"], "2025 to 2034") {
		t.Errorf("text reply %v", got["sendMessage"].fields)
	}

	// The plain chat line in the group gets nothing.
	select {
	case c := <-fake.sent:
		t.Errorf("also sent %s %v", c.method, c.fields)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestTheHelpSaysNothingAboutTheUserIsKept(t *testing.T) {
	h, _ := newHandler(t)
	r, _ := h.Answer(context.Background(), "/start", true, nil)
	if !strings.Contains(r.Text, "Privacy: this bot keeps nothing about you.") {
		t.Errorf("help is %q", r.Text)
	}
}

func TestAFailedReplyLogsNothingAboutTheChat(t *testing.T) {
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/sendChatAction") {
			_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`)
	}))
	defer refuse.Close()

	h, _ := newHandler(t)
	var logged bytes.Buffer
	h.Log = slog.New(slog.NewTextHandler(&logged, nil))
	b, err := bot.New("123:fake", bot.WithServerURL(refuse.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}

	const chat = 987654321
	for _, text := range []string{"/help", "/date 2026/9/8"} {
		h.Handle(context.Background(), b, &models.Update{Message: &models.Message{
			ID:   42,
			Chat: models.Chat{ID: chat, Type: models.ChatTypePrivate, Username: "someone"},
			From: &models.User{ID: chat, Username: "someone"},
			Text: text,
		}})
	}

	if got := strings.Count(logged.String(), "could not send a reply"); got != 2 {
		t.Fatalf("logged %d failed replies:\n%s", got, logged.String())
	}
	for _, private := range []string{"987654321", "someone", "2026/9/8"} {
		if strings.Contains(logged.String(), private) {
			t.Errorf("the log holds %q:\n%s", private, logged.String())
		}
	}
}
