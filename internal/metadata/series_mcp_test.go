package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSeriesMapping(t *testing.T) {
	data := map[string]string{
		"/3/search/tv":         `{"results":[{"id":5,"name":"Example","first_air_date":"2023-01-01"},{"id":6,"name":"Unmapped"}]}`,
		"/3/tv/5/external_ids": `{"id":5,"tvdb_id":32}`,
		"/3/tv/6/external_ids": `{"id":6,"tvdb_id":null}`,
		"/3/find/32":           `{"tv_results":[{"id":5}]}`,
		"/3/find/33":           `{"tv_results":[{"id":5}]}`,
		"/3/tv/5":              `{"id":5,"name":"Example","external_ids":{"tvdb_id":32},"seasons":[{"season_number":1}]}`,
		"/3/tv/5/season/1":     `{"season_number":1,"episodes":[{"episode_number":1,"season_number":1,"air_date":"2023-12-01","name":"Pilot"}]}`,
	}
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/3/search/tv" &&
				r.URL.Query().Get("first_air_date_year") != "2023" {
				t.Error("missing year")
			}
			if r.URL.Path == "/3/find/32" &&
				r.URL.Query().Get("external_source") != "tvdb_id" {
				t.Error("wrong provider")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(data[r.URL.Path]))
		}),
	)
	defer srv.Close()
	client := &TMDB{BaseURL: srv.URL, client: srv.Client()}
	ctx := context.Background()
	data["/3/tv/7"] = `{"id":7,"name":"Partial","seasons":[{"season_number":1}]}`
	data["/3/tv/7/season/1"] = `{"season_number":1,"episodes":[]}`
	if _, e := client.TVForRegistration(ctx, 7); e == nil {
		t.Fatal("missing external_ids accepted")
	}
	data["/3/tv/313463"] = `{"id":313463,"name":"Ева","external_ids":{"tvdb_id":null},"seasons":[{"season_number":1,"episode_count":3}]}`
	data["/3/tv/313463/season/1"] = `{"season_number":1,"episodes":[{"season_number":1,"episode_number":1},{"season_number":1,"episode_number":2},{"season_number":1,"episode_number":3}]}`
	unlinked, e := client.TVForRegistration(ctx, 313463)
	if e != nil || unlinked.TMDBTVID != 313463 || unlinked.TVDBID != 0 ||
		len(unlinked.Episodes) != 3 {
		t.Fatal("unlinked series", e)
	}
	if _, e := client.TVForRegistration(ctx, 5); !errors.Is(e, ErrSeriesIdentity) {
		t.Fatal("mapped series accepted as unlinked")
	}
	rows, err := client.SearchTV(ctx, "Example", 2023)
	if err != nil || len(rows) != 2 || rows[1].TMDBID != 6 || rows[1].TVDBID != 0 ||
		rows[0].TVDBID != 32 {
		t.Fatal("mapping", err)
	}
	if _, e := client.TVDetailsByID(
		ctx,
		5,
		33,
		nil,
	); !errors.Is(
		e,
		ErrSeriesIdentity,
	) {
		t.Fatal("changed mapping treated as removal", e)
	}
	d, err := client.TVByTVDB(ctx, 32)
	if err != nil || len(d.Episodes) != 1 || d.Episodes[0].Number != 1 ||
		d.Episodes[0].AirDate == nil {
		t.Fatal("episodes", err)
	}
	if _, err = client.TVByTVDB(ctx, 33); err == nil {
		t.Fatal("accepted mismatched identity")
	}
}
