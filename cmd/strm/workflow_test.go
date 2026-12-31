package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/library"
	"github.com/ilwk/strm-go/internal/metadata"
	"github.com/ilwk/strm-go/internal/search"
)

type testDrive struct {
	owned                 map[string][]drive.Entry
	share                 []drive.Entry
	moves, receives, dirs int
}

func (d *testDrive) List(_ context.Context, id string) ([]drive.Entry, error) {
	return append([]drive.Entry(nil), d.owned[id]...), nil
}
func (d *testDrive) MakeDir(_ context.Context, parent, name string) (string, error) {
	d.dirs++
	id := fmt.Sprintf("dir-%d", d.dirs)
	d.owned[parent] = append(d.owned[parent], drive.Entry{ID: id, Name: name, ParentID: parent, Directory: true})
	return id, nil
}
func (d *testDrive) Move(_ context.Context, ids []string, parent string) error {
	d.moves++
	for _, id := range ids {
		found := false
		for src, rows := range d.owned {
			for i, entry := range rows {
				if entry.ID == id {
					d.owned[src] = append(rows[:i], rows[i+1:]...)
					entry.ParentID = parent
					d.owned[parent] = append(d.owned[parent], entry)
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			return errors.New("not found")
		}
	}
	return nil
}
func (*testDrive) Rename(context.Context, string, string) error {
	return errors.New("unexpected rename")
}
func (*testDrive) Resolve(context.Context, string, string) (string, error) {
	return "", errors.New("unexpected resolve")
}
func (d *testDrive) ListShare(_ context.Context, _ drive.ShareRef, id string) ([]drive.Entry, error) {
	if id != "0" {
		return nil, errors.New("unexpected share directory")
	}
	return append([]drive.Entry(nil), d.share...), nil
}
func (d *testDrive) ReceiveShare(_ context.Context, _ drive.ShareRef, ids []string, parent string) error {
	d.receives++
	for _, id := range ids {
		for _, entry := range d.share {
			if entry.ID == id {
				entry.ID, entry.PlayID, entry.ParentID = "owned-"+id, "play-"+id, parent
				d.owned[parent] = append(d.owned[parent], entry)
			}
		}
	}
	return nil
}

type testMetadata struct{}

func (testMetadata) Search(_ context.Context, title string) ([]metadata.Work, error) {
	return []metadata.Work{{Title: title}}, nil
}
func (testMetadata) Details(_ context.Context, kind, id string) (metadata.Work, error) {
	return metadata.Work{Title: "Example", Year: "2025", Type: kind, Source: "tmdb", ID: id}, nil
}
func (testMetadata) PosterImage(context.Context, string) ([]byte, error) {
	return nil, errors.New("unexpected poster")
}

type testSearch struct{ query search.Query }

func (s *testSearch) Search(_ context.Context, q search.Query) ([]search.Candidate, error) {
	s.query = q
	return []search.Candidate{{Provider: q.Provider, URL: "https://example.invalid/share"}}, nil
}

func runTestCLI(t *testing.T, d *testDrive, s *testSearch, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runWithProviders(context.Background(), args, &out, map[string]drive.Provider{"115": d}, map[string]metadata.Provider{"tmdb": testMetadata{}}, map[string]search.Provider{"pansou": s})
	return out.String(), err
}
func save(t *testing.T, file, data string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
func parsePlan(t *testing.T, data string) library.Plan {
	t.Helper()
	var p library.Plan
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestShortSearchAndHelp(t *testing.T) {
	s := &testSearch{}
	if _, err := runTestCLI(t, nil, s, "search", "Example"); err != nil || s.query.Keyword != "Example" {
		t.Fatalf("query=%+v, err=%v", s.query, err)
	}
	if _, err := runTestCLI(t, nil, s, "search", "--query", "Legacy"); err != nil || s.query.Keyword != "Legacy" {
		t.Fatalf("legacy query=%+v, err=%v", s.query, err)
	}
	if _, err := runTestCLI(t, nil, s, "search", "--query", "One", "Two"); err == nil {
		t.Fatal("ambiguous query accepted")
	}
	help, err := runTestCLI(t, nil, s, "--help")
	if err != nil || !strings.Contains(help, "import") || strings.Contains(help, "share-plan") {
		t.Fatalf("help=%s err=%v", help, err)
	}
	help, err = runTestCLI(t, nil, s, "help", "--all")
	if err != nil || !strings.Contains(help, "share-plan") {
		t.Fatalf("advanced help missing: %v", err)
	}
}

func TestShareImportAndSync(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STRM_GO_115_ROOT_MOVIES", "root")
	t.Setenv("STRM_GO_PLAY_SECRET", strings.Repeat("x", 32))
	t.Setenv("STRM_GO_LIBRARY_DIR", filepath.Join(dir, "library"))
	t.Setenv("STRM_GO_PLAY_URL", "http://127.0.0.1:8091")
	d := &testDrive{owned: map[string][]drive.Entry{}, share: []drive.Entry{{ID: "s1", Name: "example.mkv", Size: 10, SHA1: strings.Repeat("a", 40)}}}
	shareFile := filepath.Join(dir, "share.json")
	save(t, shareFile, `{"url":"https://example.invalid/authorized-share","password":"test"}`)
	data, err := runTestCLI(t, d, nil, "import", "--work", "movie:42", "--share-file", shareFile, "0")
	if err != nil {
		t.Fatal(err)
	}
	plan := parsePlan(t, data)
	if plan.SourceKind != "share" || plan.Category != "Movies" || d.receives != 0 || d.dirs != 0 {
		t.Fatalf("preview mutated or invalid: %+v", plan)
	}
	if strings.Contains(data, "authorized-share") || strings.Contains(data, "password") {
		t.Fatal("share credentials leaked")
	}
	planFile := filepath.Join(dir, "plan.json")
	save(t, planFile, data)
	if _, err := runTestCLI(t, d, nil, "import", "--plan", planFile); err == nil || d.receives != 0 {
		t.Fatal("applied without confirmation")
	}
	if _, err := runTestCLI(t, d, nil, "import", "--confirm", planFile); err == nil || d.receives != 0 {
		t.Fatal("applied without share reference")
	}
	data, err = runTestCLI(t, d, nil, "import", "--confirm", "--share-file", shareFile, planFile)
	if err != nil {
		t.Fatal(err)
	}
	owned := parsePlan(t, data)
	if owned.SourceKind != "received" || d.receives != 1 || owned.Items[0].File.PlayID != "play-s1" {
		t.Fatalf("unverified transfer: %+v", owned)
	}
	ownedFile := filepath.Join(dir, "owned.json")
	save(t, ownedFile, data)
	var refreshes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/Library/Refresh" || r.Header.Get("X-Emby-Token") != "test-token" {
			t.Errorf("unexpected refresh: %s %s", r.Method, r.URL.Path)
		}
		refreshes.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv("MEDIA_SERVER_URL", server.URL)
	t.Setenv("MEDIA_SERVER_TOKEN", "test-token")
	data, err = runTestCLI(t, d, nil, "sync", ownedFile)
	if err != nil || !strings.Contains(data, `"refresh": "requested"`) || refreshes.Load() != 1 {
		t.Fatalf("sync=%s err=%v refreshes=%d", data, err, refreshes.Load())
	}
	strmPath := filepath.Join(dir, "library", owned.Items[0].Relative)
	content, err := os.ReadFile(strmPath)
	if err != nil || !strings.Contains(string(content), "id=play-s1") {
		t.Fatalf("content=%s err=%v", content, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(strmPath), "movie.nfo")); err != nil {
		t.Fatal(err)
	}
	if _, err := runTestCLI(t, d, nil, "sync", "--no-refresh", ownedFile); err != nil || refreshes.Load() != 1 {
		t.Fatalf("no-refresh failed: %v", err)
	}
}

func TestOwnedImport(t *testing.T) {
	t.Setenv("STRM_GO_115_ROOT_TV", "root")
	d := &testDrive{owned: map[string][]drive.Entry{"source": {{ID: "file1", PlayID: "play1", Name: "Example S01E01.mkv", ParentID: "source"}}}}
	data, err := runTestCLI(t, d, nil, "import", "--work", "tv:42", "source")
	if err != nil {
		t.Fatal(err)
	}
	p := parsePlan(t, data)
	if p.SourceKind != "owned" || p.Category != "TV" || d.moves != 0 || d.dirs != 0 {
		t.Fatalf("bad preview: %+v", p)
	}
	planFile := filepath.Join(t.TempDir(), "plan.json")
	save(t, planFile, data)
	data, err = runTestCLI(t, d, nil, "import", "--confirm", planFile)
	if err != nil || d.moves != 1 || parsePlan(t, data).Items[0].File.PlayID != "play1" {
		t.Fatalf("bad apply: %v", err)
	}
}

func TestRefreshRejectsInvalidEndpoint(t *testing.T) {
	for _, s := range []string{"http:foo", "https://user:pass@example.invalid", "https://example.invalid/?token=x", "ftp://example.invalid"} {
		if _, err := serverRefreshURL(s, "abc"); err == nil {
			t.Fatalf("accepted %s", s)
		}
	}
}
