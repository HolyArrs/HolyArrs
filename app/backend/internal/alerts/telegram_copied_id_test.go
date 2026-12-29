package alerts

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// A show whose TMDB id is copied from another source gets no TMDB button: it
// would open another show's page (#3585). The IMDb button stays.
func TestTelegramNoButtonForCopiedTMDB(t *testing.T) {
	for _, c := range []struct {
		m    Message
		tmdb string
	}{
		{Message{Show: &Show{Name: "Severance", TMDB: "371980", TVDB: "371980", IMDb: "tt11280740"}}, ""},
		{Message{Show: &Show{Name: "Severance", TMDB: "44933", TVMaze: "44933", IMDb: "tt11280740"}}, ""},
		{Message{Show: &Show{Name: "Severance", TMDB: "95396", TVDB: "371980", TVMaze: "44933", IMDb: "tt11280740"}}, "https://www.themoviedb.org/tv/95396"},
	} {
		c.m.Moment, c.m.Subject = MomentReady, "x"
		calls, err := tgSend(t, tgOK, c.m)
		if err != nil {
			t.Fatal(err)
		}
		b := buttons(calls[0].body)
		if b["TMDB"] != c.tmdb || b["IMDb"] != "https://www.imdb.com/title/tt11280740/" {
			t.Errorf("%+v: buttons %v", c.m.Show, b)
		}
	}
}

// The same for a message that only names its title.
func TestTelegramNoButtonForCopiedTMDBFromTitle(t *testing.T) {
	for _, other := range []string{"tvdb", "tvmaze"} {
		s, v := open(t)
		ctx := context.Background()
		got := fakeTelegram(t, tgOK)
		addTelegramVault(t, s, v)
		id, _ := showWorld(t, s)
		if err := s.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE titles SET poster_url = '', source_ids = json_object('tmdb', '371980', ?, '371980', 'imdb', 'tt11280740') WHERE id = ?`, other, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		snd := &Sender{Store: s, Vault: v, Backoff: []time.Duration{}, Pictures: "https://meta.example/metadata/v1/img"}
		if err := snd.Send(ctx, Message{Moment: MomentWaiting, Subject: "Asked", TitleID: id}); err != nil {
			t.Fatal(err)
		}
		b := buttons(got()[0].body)
		if b["TMDB"] != "" || b["IMDb"] != "https://www.imdb.com/title/tt11280740/" {
			t.Errorf("%s: buttons %v", other, b)
		}
	}
}
