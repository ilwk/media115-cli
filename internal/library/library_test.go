package library

import (
	"context"
	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/metadata"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const secret = "a-long-test-secret-only-for-test-1234"

type fakeDrive struct {
	calls   int
	entries map[string][]drive.Entry
}

func (f *fakeDrive) List(_ context.Context, id string) ([]drive.Entry, error) {
	return f.entries[id], nil
}
func (f *fakeDrive) MakeDir(context.Context, string, string) (string, error) {
	panic("unexpected mutation")
}
func (f *fakeDrive) Move(context.Context, []string, string) error { panic("unexpected mutation") }
func (f *fakeDrive) Rename(context.Context, string, string) error { panic("unexpected mutation") }
func (f *fakeDrive) Resolve(_ context.Context, id, ua string) (string, error) {
	f.calls++
	return "https://example.test/media", nil
}
func TestPlanAndSync(t *testing.T) {
	w := metadata.Work{Source: "tmdb", ID: "321", Type: "tv", Title: "Example", Year: "2020", Animation: true}
	d := &fakeDrive{entries: map[string][]drive.Entry{"1": {{ID: "2", Name: "season", Directory: true}}, "2": {{ID: "3", Name: "Example.S01E02.mkv", PlayID: "pick"}}}}
	files, e := Scan(context.Background(), d, "1")
	if e != nil || len(files) != 1 {
		t.Fatalf("scan: %v %v", files, e)
	}
	p, e := PlanWork(w, "1", files)
	if e != nil {
		t.Fatal(e)
	}
	if p.Category != "Anime" || p.Items[0].Season != 1 || p.Items[0].Episode != 2 {
		t.Fatalf("plan: %+v", p)
	}
	root := t.TempDir()
	if e = WriteSTRM(root, p, "http://127.0.0.1:8091", secret, "115"); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(root, p.Items[0].Relative))
	if e != nil || !strings.Contains(string(b), "/play?") {
		t.Fatalf("strm: %s %v", b, e)
	}
	if e = WriteSTRM(root, p, "http://127.0.0.1:8091", secret, "115"); e != nil {
		t.Fatal("not idempotent", e)
	}
	if e = WriteSTRM(root, p, "http://127.0.0.1:8080", secret, "115"); e == nil {
		t.Fatal("overwrote different strm")
	}
}
func TestSignedRedirect(t *testing.T) {
	d := &fakeDrive{}
	handler := Handler(map[string]drive.Provider{"115": d}, secret)
	link, e := PlaybackURL("http://127.0.0.1:8091", secret, "115", "123")
	if e != nil {
		t.Fatal(e)
	}
	u, _ := url.Parse(link)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, u.RequestURI(), nil))
	if rr.Code != 302 || rr.Header().Get("Location") != "https://example.test/media" || d.calls != 1 {
		t.Fatalf("result: %d %v", rr.Code, rr.Header())
	}
	q := u.Query()
	q.Set("id", "456")
	u.RawQuery = q.Encode()
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, u.RequestURI(), nil))
	if rr.Code != 403 || d.calls != 1 {
		t.Fatal("tampered signature resolved")
	}
}
func TestUnsafeAndDuplicate(t *testing.T) {
	w := metadata.Work{Source: "tmdb", ID: "1", Type: "tv", Title: "Example", Year: "2020"}
	if _, e := PlanWork(w, "1", []drive.Entry{{ID: "2", PlayID: "p", Name: "2020.mkv"}}); e == nil {
		t.Fatal("guessed episode")
	}
	p := Plan{Items: []Item{{File: drive.Entry{PlayID: "p"}, Relative: "../escaped.strm"}}}
	if e := WriteSTRM(t.TempDir(), p, "http://localhost", secret, "115"); e == nil {
		t.Fatal("accepted path traversal")
	}
}
