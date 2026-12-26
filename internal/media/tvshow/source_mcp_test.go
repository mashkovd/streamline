package tvshow

import (
	"testing"
	"time"

	"github.com/datahearth/streamline/ent"
	"github.com/datahearth/streamline/internal/db"
)

func TestSeriesSource(t *testing.T) {
	dir := t.TempDir()
	show := &ent.TVShow{ID: 1, TvdbID: 2, CreateTime: time.Now()}
	if yes, err := usesTMDB(dir, show); yes || err != nil {
		t.Fatal("default provider")
	}
	if err := recordSource(dir, show); err != nil {
		t.Fatal(err)
	}
	if yes, err := usesTMDB(dir, show); !yes || err != nil {
		t.Fatal("provider lost")
	}
	show.TvdbID++
	if yes, _ := usesTMDB(dir, show); yes {
		t.Fatal("reidentified")
	}
	show.TvdbID--
	show.CreateTime = show.CreateTime.Add(time.Minute)
	if yes, _ := usesTMDB(dir, show); yes {
		t.Fatal("recreated")
	}
}

func TestSeriesRoundTrip(t *testing.T) {
	ctx := t.Context()
	client, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	dir := t.TempDir()
	now := time.Now().Add(-time.Hour)
	show, err := db.New(client).
		CreateTVShow(ctx, db.CreateTVShowParams{Title: "Example", TvdbID: 19, Unmonitored: true, RecordSource: func(sh *ent.TVShow) error { return recordSource(dir, sh) }, Seasons: []db.SeasonSeed{{Number: 1, Unmonitored: true, Episodes: []db.EpisodeSeed{{Number: 1, Title: "Pilot", AirDate: &now}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if ok, e := usesTMDB(dir, show); e != nil || !ok || show.Monitored {
		t.Fatal("source round trip", e)
	}
	season := show.Edges.Seasons[0]
	ep := season.Edges.Episodes[0]
	if season.Monitored || ep.Monitored || ep.Status != "wanted" {
		t.Fatal("unsafe seed")
	}
}

func TestTMDBOnlySeries(t *testing.T) {
	ctx := t.Context()
	client, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	store := db.New(client)
	for _, id := range []uint32{313463, 313464} {
		p := db.CreateTVShowParams{Title: "Example", TmdbTvID: id, Unmonitored: true}
		show, err := store.CreateTVShow(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.FindTVShowByTMDBTVID(ctx, id)
		if err != nil || got == nil || got.ID != show.ID || got.TvdbID != 0 ||
			got.Monitored {
			t.Fatal("identity", err)
		}
		if _, err := store.CreateTVShow(ctx, p); err == nil {
			t.Fatal("duplicate")
		}
	}
}
