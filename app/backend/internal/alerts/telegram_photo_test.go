package alerts

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

const tgPoster = "https://image.tmdb.org/t/p/w342/dune.jpg"

func tgOK(int) (int, string) { return 200, `{"ok":true,"result":{}}` }

func tgSend(t *testing.T, answer func(int) (int, string), m Message) ([]tgCall, error) {
	t.Helper()
	s, v := open(t)
	got := fakeTelegram(t, answer)
	a, err := Add(context.Background(), s, v, Input{Name: "TG", Kind: "telegram", BotToken: tgToken, ChatID: "-100", ThreadID: "7", AllowLocal: &yes}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	snd := &Sender{Store: s, Vault: v, Backoff: []time.Duration{}, Pictures: "https://meta.example/v1/img"}
	err = snd.SendOne(context.Background(), a, m)
	return got(), err
}

func TestTelegramSendsPosterAsPhoto(t *testing.T) {
	calls, err := tgSend(t, tgOK, Message{Moment: MomentReady, Subject: "Ready to watch: Dune (2021)", Text: "Dune is in the Library.",
		Poster: tgPoster, AskedBy: []string{"ana", "ben"}, About: "A duke's son\nleads desert warriors. " + strings.Repeat("sand ", 200)})
	if err != nil || len(calls) != 1 || calls[0].path != "/bot"+tgToken+"/sendPhoto" {
		t.Fatalf("calls %+v %v", calls, err)
	}
	b := calls[0].body
	caption, _ := b["caption"].(string)
	if b["photo"] != tgPoster || b["chat_id"] != "-100" || b["message_thread_id"] != float64(7) || b["parse_mode"] != nil {
		t.Fatalf("body %v", b)
	}
	if !strings.HasPrefix(caption, "Ready to watch: Dune (2021)\nDune is in the Library.\nRequested by ana, ben\n\nA duke's son leads desert warriors.") ||
		!strings.HasSuffix(caption, "…") || utf8.RuneCountInString(caption) > 400 {
		t.Fatalf("caption %q", caption)
	}
}

// Telegram takes only JPEG and PNG reliably; the metadata server has both.
func TestTelegramAsksOwnPicturesAsJPEG(t *testing.T) {
	calls, err := tgSend(t, tgOK, Message{Moment: MomentImport, Subject: "x", Poster: "https://meta.example/v1/img/album/abc/500.webp"})
	if err != nil || calls[0].body["photo"] != "https://meta.example/v1/img/album/abc/500.jpg" {
		t.Fatalf("calls %+v %v", calls, err)
	}
}

func TestTelegramRefusedPhotoFallsBackToText(t *testing.T) {
	calls, err := tgSend(t, func(n int) (int, string) {
		if n == 1 {
			return 400, `{"ok":false,"description":"Bad Request: wrong file identifier/HTTP URL specified"}`
		}
		return tgOK(n)
	}, Message{Moment: MomentReady, Subject: "Dune is ready", Poster: tgPoster})
	if err != nil || len(calls) != 2 || !strings.HasSuffix(calls[1].path, "/sendMessage") || calls[1].body["text"] != "Dune is ready" {
		t.Fatalf("calls %+v %v", calls, err)
	}
}

// A busy Telegram is tried again later, never answered with a second message.
func TestTelegramBusyPhotoDoesNotFallBack(t *testing.T) {
	calls, err := tgSend(t, func(int) (int, string) { return 502, `{"ok":false}` }, Message{Moment: MomentReady, Subject: "x", Poster: tgPoster})
	if err == nil || !retryable(err) || len(calls) != 1 {
		t.Fatalf("calls %+v %v", calls, err)
	}
}

// A caption holds 1024 letters; a longer message stays whole as text, and a
// picture only on the local network is never sent.
func TestTelegramKeepsTextWhenNoPhotoFits(t *testing.T) {
	for _, m := range []Message{
		{Moment: MomentImport, Subject: "x", Text: strings.Repeat("S01E01 name\n", 100), Poster: tgPoster},
		{Moment: MomentImport, Subject: "x", Poster: "/api/v1/artwork/a.jpg"},
		{Moment: MomentImport, Subject: "x", Poster: "http://10.0.0.2/a.jpg"},
	} {
		calls, err := tgSend(t, tgOK, m)
		if err != nil || len(calls) != 1 || !strings.HasSuffix(calls[0].path, "/sendMessage") {
			t.Fatalf("calls %+v %v", calls, err)
		}
	}
}

// A message that only names its title gets the poster and description from
// the Library; music gets the album cover or artist photo.
func TestSendFillsPictureFromTitle(t *testing.T) {
	s, v := open(t)
	ctx := context.Background()
	got := fakeTelegram(t, tgOK)
	addTelegramVault(t, s, v)
	id, _ := showWorld(t, s)
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE titles SET poster_url = ?, overview = ? WHERE id = ?", tgPoster, "A duke's son.", id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	snd := &Sender{Store: s, Vault: v, Backoff: []time.Duration{}, Pictures: "https://meta.example/v1/img"}
	if err := snd.Send(ctx, Message{Moment: MomentReady, Subject: "Ready", TitleID: id}); err != nil {
		t.Fatal(err)
	}
	if err := snd.Send(ctx, Message{Moment: MomentWaiting, Subject: "Asked", ArtistMBID: "5b11f4ce-a62d-471e-81fc-a69a8278c7da"}); err != nil {
		t.Fatal(err)
	}
	c := got()
	if c[0].body["photo"] != tgPoster || c[0].body["caption"] != "Ready\n\nA duke's son." {
		t.Fatalf("movie %v", c[0].body)
	}
	if c[1].body["photo"] != "https://meta.example/v1/img/artist/5b11f4ce-a62d-471e-81fc-a69a8278c7da/500.jpg" {
		t.Fatalf("artist %v", c[1].body)
	}
}
