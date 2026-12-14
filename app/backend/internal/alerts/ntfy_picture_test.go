package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func ntfySend(t *testing.T, answer func(int) (int, string), m Message) ([]appCall, error) {
	t.Helper()
	s, v := open(t)
	base, got := fakeApp(t, answer)
	a, err := Add(context.Background(), s, v, Input{Name: "Phone", Kind: "ntfy", ServerURL: base, Topic: "holyarrs", AllowLocal: &yes}, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	snd := &Sender{Store: s, Vault: v, Backoff: []time.Duration{}, Pictures: "https://meta.example/v1/img"}
	err = snd.SendOne(context.Background(), a, m)
	return got(), err
}

func TestNtfyAttachesPoster(t *testing.T) {
	calls, err := ntfySend(t, ok200, Message{Moment: MomentReady, Subject: "Ready to watch: Dune (2021)", Text: "Dune is in the Library.",
		Poster: tgPoster, AskedBy: []string{"ana", "ben"}, About: "A duke's son\nleads desert warriors."})
	if err != nil || len(calls) != 1 || calls[0].header.Get("Attach") != tgPoster {
		t.Fatalf("calls %+v %v", calls, err)
	}
	if want := "Dune is in the Library.\nRequested by ana, ben\n\nA duke's son leads desert warriors."; calls[0].body != want {
		t.Fatalf("body %q", calls[0].body)
	}
}

func TestNtfyAttachesOwnPicturesAsJPEG(t *testing.T) {
	calls, err := ntfySend(t, ok200, Message{Moment: MomentImport, Subject: "x", Poster: "https://meta.example/v1/img/album/abc/500.webp"})
	if err != nil || calls[0].header.Get("Attach") != "https://meta.example/v1/img/album/abc/500.jpg" {
		t.Fatalf("calls %+v %v", calls, err)
	}
}

func TestNtfyRefusedPictureFallsBackToText(t *testing.T) {
	calls, err := ntfySend(t, func(n int) (int, string) {
		if n == 1 {
			return 400, `{"code":40014,"error":"invalid request: attachments not allowed"}`
		}
		return ok200(n)
	}, Message{Moment: MomentReady, Subject: "x", Text: "Dune is ready", Poster: tgPoster})
	if err != nil || len(calls) != 2 || calls[1].header.Get("Attach") != "" || calls[1].body != "Dune is ready" {
		t.Fatalf("calls %+v %v", calls, err)
	}
}

// A busy ntfy is tried again later, never answered with a second message.
func TestNtfyBusyDoesNotFallBack(t *testing.T) {
	calls, err := ntfySend(t, func(int) (int, string) { return 502, `{}` }, Message{Moment: MomentReady, Subject: "x", Poster: tgPoster})
	if err == nil || !retryable(err) || len(calls) != 1 {
		t.Fatalf("calls %+v %v", calls, err)
	}
}

// A picture only the local network can reach, or none, is left out.
func TestNtfyNoPublicPictureSendsText(t *testing.T) {
	calls, err := ntfySend(t, ok200, Message{Moment: MomentReady, Subject: "x", Text: "Hi", Poster: "http://192.168.1.2/p.jpg"})
	if err != nil || len(calls) != 1 || calls[0].header.Get("Attach") != "" || !strings.HasPrefix(calls[0].body, "Hi") {
		t.Fatalf("calls %+v %v", calls, err)
	}
}
