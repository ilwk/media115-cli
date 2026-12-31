package tmdb

import (
	"context"
	"github.com/ilwk/strm-go/internal/metadata"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMetadataNormalization(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Error("missing token")
		}
		switch r.URL.Path {
		case "/search/multi":
			w.Write([]byte(`{"results":[{"id":5,"media_type":"tv","name":"Example","first_air_date":"2020-01-01","genre_ids":[16]},{"id":1,"media_type":"person"}]}`))
		case "/tv/5":
			w.Write([]byte(`{"id":5,"name":"Example","first_air_date":"2020-01-01","genres":[{"id":16}]}`))
		default:
			t.Errorf("wrong path %s", r.URL.Path)
		}
	}))
	defer s.Close()
	c := New("token")
	c.Base = s.URL
	var p metadata.VideoProvider = c
	results, e := p.Search(context.Background(), "example")
	if e != nil || len(results) != 1 || results[0].Category() != "Anime" || results[0].ID != "5" {
		t.Fatalf("search: %v %v", results, e)
	}
	w, e := p.Details(context.Background(), "tv", "5")
	if e != nil || w.Source != "tmdb" || w.Year != "2020" || !w.Animation {
		t.Fatalf("details: %v %v", w, e)
	}
}
