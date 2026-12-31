package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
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
	err := (cli{drives: map[string]driveBinding{"115": {d, os.Getenv("STRM_GO_115_ROOT"), "STRM_GO_115_ROOT", true}}, defaultDrive: "115", metadata: testMetadata{}, search: s}).run(context.Background(), args, &out)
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
	if _, err := runTestCLI(t, nil, s, "search", "--provider", "quark", "Another"); err != nil || s.query.Provider != "quark" {
		t.Fatalf("query=%+v err=%v", s.query, err)
	}
	help, err := runTestCLI(t, nil, s, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"search", "identify", "list", "import", "sync", "serve", "refresh"} {
		if !strings.Contains(help, "  "+name+" ") {
			t.Fatalf("missing %s in help", name)
		}
		if _, err := runTestCLI(t, nil, s, name, "--help"); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("help %s: %v", name, err)
		}
	}
	for _, args := range [][]string{{"search", "--query", "Legacy"}, {"search", "One", "Two"}, {"help", "--all"}, {"plan"}, {"sync", "--plan", "old"}, {"list", "--folder", "1"}, {"serve", "extra"}, {"refresh", "extra"}, {"import", "--work", "tv:1", "1", "extra"}, {"identify"}, {"list"}} {
		if _, err := runTestCLI(t, nil, s, args...); err == nil {
			t.Fatalf("accepted legacy/invalid args %v", args)
		}
	}
}

func TestShareImportAndSync(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STRM_GO_115_ROOT", "root")
	t.Setenv("STRM_GO_PLAY_SECRET", strings.Repeat("x", 32))
	t.Setenv("STRM_GO_LIBRARY_DIR", filepath.Join(dir, "library"))
	t.Setenv("STRM_GO_PLAY_URL", "")
	d := &testDrive{owned: map[string][]drive.Entry{}, share: []drive.Entry{{ID: "s1", Name: "example.mkv", Size: 10, SHA1: strings.Repeat("a", 40)}}}
	shareFile := filepath.Join(dir, "share.json")
	save(t, shareFile, `{"url":"https://example.invalid/authorized-share","password":"test"}`)
	if _, err := runTestCLI(t, d, nil, "list", "--share-file", shareFile, "0"); err != nil {
		t.Fatal(err)
	}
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
	if _, err := runTestCLI(t, d, nil, "import", planFile); err == nil || d.receives != 0 {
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
	t.Setenv("STRM_GO_115_ROOT", "root")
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

func TestOwnedDirectSyncAndOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STRM_GO_115_ROOT", "")
	t.Setenv("STRM_GO_PLAY_SECRET", strings.Repeat("x", 32))
	t.Setenv("STRM_GO_PLAY_URL", "")
	t.Setenv("MEDIA_SERVER_URL", "")
	t.Setenv("MEDIA_SERVER_TOKEN", "")
	t.Setenv("STRM_GO_LIBRARY_DIR", filepath.Join(dir, "default"))
	d := &testDrive{owned: map[string][]drive.Entry{"source": {{ID: "1", Name: "Example.S01E01.mkv", PlayID: "p1", ParentID: "source"}}}}
	if _, err := runTestCLI(t, d, nil, "list", "source"); err != nil {
		t.Fatal(err)
	}
	data, err := runTestCLI(t, d, nil, "import", "--work", "tv:42", "source")
	if err != nil {
		t.Fatal(err)
	}
	p := parsePlan(t, data)
	file := filepath.Join(dir, "plan.json")
	save(t, file, data)
	if _, err := runTestCLI(t, d, nil, "import", "--confirm", file); err == nil {
		t.Fatal("accepted empty cloud root")
	}
	if _, err := runTestCLI(t, d, nil, "sync", file); err != nil {
		t.Fatal(err)
	}
	check := func(root, base string) {
		content, err := os.ReadFile(filepath.Join(root, p.Items[0].Relative))
		if err != nil || !strings.HasPrefix(string(content), base+"/play?") {
			t.Fatalf("STRM %s: %s %v", root, content, err)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(filepath.Join(root, p.Items[0].Relative))), "tvshow.nfo")); err != nil {
			t.Fatal(err)
		}
	}
	check(filepath.Join(dir, "default"), "http://127.0.0.1:8091")
	t.Setenv("STRM_GO_PLAY_URL", "http://env.example:8091")
	t.Setenv("STRM_GO_LIBRARY_DIR", filepath.Join(dir, "env"))
	if _, err := runTestCLI(t, d, nil, "sync", file); err != nil {
		t.Fatal(err)
	}
	check(filepath.Join(dir, "env"), "http://env.example:8091")
	t.Setenv("MEDIA_SERVER_URL", "http://example.invalid")
	override := filepath.Join(dir, "override")
	if _, err := runTestCLI(t, d, nil, "sync", "--output", override, "--base", "http://override.example:8091", file); err == nil {
		t.Fatal("missing refresh token")
	}
	if _, err := os.Stat(override); !os.IsNotExist(err) {
		t.Fatalf("unexpected local output: %v", err)
	}
	if _, err := runTestCLI(t, d, nil, "sync", "--no-refresh", "--output", override, "--base", "http://override.example:8091", file); err != nil {
		t.Fatal(err)
	}
	check(override, "http://override.example:8091")
	if d.moves+d.dirs+d.receives != 0 {
		t.Fatal("direct sync mutated cloud")
	}
}

func TestPlanStateAndMalformedInputs(t *testing.T) {
	t.Setenv("STRM_GO_115_ROOT", "root")
	t.Setenv("STRM_GO_PLAY_SECRET", strings.Repeat("x", 32))
	t.Setenv("MEDIA_SERVER_URL", "")
	dir := t.TempDir()
	d := &testDrive{owned: map[string][]drive.Entry{"source": {{ID: "1", Name: "Example.S01E01.mkv", PlayID: "p1", ParentID: "source"}, {ID: "2", Name: "Example.S02E01.mkv", PlayID: "p2", ParentID: "source"}}}}
	data, err := runTestCLI(t, d, nil, "import", "--work", "tv:42", "source")
	if err != nil {
		t.Fatal(err)
	}
	shareFile := filepath.Join(dir, "share.json")
	save(t, shareFile, `{"url":"https://example.invalid/share"}`)
	for _, tc := range []struct {
		name             string
		change           func(*library.Plan)
		importOK, syncOK bool
	}{
		{"empty", func(p *library.Plan) { p.SourceKind = "" }, false, false},
		{"unknown", func(p *library.Plan) { p.SourceKind = "unknown" }, false, false},
		{"wrong-category", func(p *library.Plan) { p.Category = "Movies" }, false, false},
		{"bad-path", func(p *library.Plan) { p.Items[1].Relative = "../bad.strm" }, false, false},
		{"duplicate-id", func(p *library.Plan) { p.Items[1].File.ID = p.Items[0].File.ID }, false, false},
		{"received", func(p *library.Plan) { p.SourceKind = "received" }, false, true},
		{"share", func(p *library.Plan) { p.SourceKind = "share" }, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := parsePlan(t, data)
			tc.change(&p)
			b, _ := json.Marshal(p)
			file := filepath.Join(dir, tc.name+".json")
			save(t, file, string(b))
			if _, e := runTestCLI(t, d, nil, "import", "--confirm", file); (e == nil) != tc.importOK {
				t.Fatalf("confirm result %v", e)
			}
			out := filepath.Join(dir, tc.name)
			if _, e := runTestCLI(t, d, nil, "sync", "--output", out, file); (e == nil) != tc.syncOK {
				t.Fatalf("sync result %v", e)
			}
			if !tc.syncOK {
				if _, e := os.Stat(out); !os.IsNotExist(e) {
					t.Fatal("invalid plan wrote output", e)
				}
			}
		})
	}
	missing := filepath.Join(dir, "missing.json")
	var raw map[string]any
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw, "source_kind")
	b, _ := json.Marshal(raw)
	save(t, missing, string(b))
	if _, err := runTestCLI(t, d, nil, "import", "--confirm", missing); err == nil {
		t.Fatal("missing source_kind accepted")
	}
	if _, err := runTestCLI(t, d, nil, "sync", "--output", filepath.Join(dir, "missing"), missing); err == nil {
		t.Fatal("missing source_kind accepted for sync")
	}
	path := filepath.Join(dir, "valid.json")
	save(t, path, data)
	if _, e := runTestCLI(t, d, nil, "import", "--confirm", "--share-file", shareFile, path); e == nil {
		t.Fatal("owned plan accepted share")
	}
	if _, e := runTestCLI(t, d, nil, "import", "--confirm", path, "extra"); e == nil {
		t.Fatal("extra argument allowed")
	}
	t.Setenv("STRM_GO_115_ROOT", "0")
	if _, e := runTestCLI(t, d, nil, "import", "--confirm", path); e == nil {
		t.Fatal("root zero allowed")
	}
	if d.moves+d.dirs+d.receives != 0 {
		t.Fatal("invalid plan mutated cloud")
	}
}

func TestConfiguredDriveSelection(t *testing.T) {
	t.Setenv("STRM_GO_115_COOKIE", "")
	t.Setenv("STRM_GO_GUANGYA_CLIENT_ID", "client")
	t.Setenv("STRM_GO_GUANGYA_TOKEN", "token")
	t.Setenv("STRM_GO_DEFAULT_DRIVE", "")
	c := newCLI()
	if c.defaultDrive != "guangya" || len(c.playbackProviders()) != 1 {
		t.Fatal("single configured drive not selected")
	}
	t.Setenv("STRM_GO_115_COOKIE", "fixture=sample")
	c = newCLI()
	if c.defaultDrive != "115" || len(c.playbackProviders()) != 2 {
		t.Fatal("configured provider binding incorrect")
	}
	t.Setenv("STRM_GO_DEFAULT_DRIVE", "guangya")
	if newCLI().defaultDrive != "guangya" {
		t.Fatal("explicit default ignored")
	}
}

func TestPlanRetainsDrive(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STRM_GO_PLAY_SECRET", strings.Repeat("x", 32))
	t.Setenv("STRM_GO_LIBRARY_DIR", filepath.Join(dir, "library"))
	t.Setenv("STRM_GO_PLAY_URL", "")
	t.Setenv("MEDIA_SERVER_URL", "")
	a := &testDrive{owned: map[string][]drive.Entry{"source": {{ID: "115file", Name: "Example.S01E01.mkv", PlayID: "115play", ParentID: "source"}}}}
	b := &testDrive{owned: map[string][]drive.Entry{"source": {{ID: "gyfile", Name: "Example.S01E01.mkv", PlayID: "gyplay", ParentID: "source"}}}}
	c := cli{drives: map[string]driveBinding{"115": {a, "aroot", "STRM_GO_115_ROOT", true}, "guangya": {struct{ drive.Provider }{b}, "broot", "STRM_GO_GUANGYA_ROOT", true}}, defaultDrive: "115", metadata: testMetadata{}, search: &testSearch{}}
	call := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := c.run(context.Background(), args, &out)
		return out.String(), err
	}
	data, e := call("import", "--drive", "guangya", "--work", "tv:42", "source")
	if e != nil {
		t.Fatal(e)
	}
	p := parsePlan(t, data)
	if p.Drive != "guangya" || p.Items[0].File.ID != "gyfile" {
		t.Fatalf("wrong drive %+v", p)
	}
	plan := filepath.Join(dir, "plan.json")
	save(t, plan, data)
	if _, e := call("import", "--confirm", "--drive", "115", plan); e == nil {
		t.Fatal("confirm accepted drive override")
	}
	data, e = call("import", "--confirm", plan)
	if e != nil {
		t.Fatal(e)
	}
	if a.moves+a.dirs != 0 || b.moves != 1 || len(b.owned["broot"]) != 1 {
		t.Fatal("wrong destination drive")
	}
	save(t, plan, data)
	if _, e := call("sync", plan); e != nil {
		t.Fatal(e)
	}
	bytes, e := os.ReadFile(filepath.Join(dir, "library", p.Items[0].Relative))
	if e != nil || !strings.Contains(string(bytes), "provider=guangya") || !strings.Contains(string(bytes), "id=gyplay") {
		t.Fatalf("wrong STRM link %s %v", bytes, e)
	}
	share := filepath.Join(dir, "share.json")
	save(t, share, `{"url":"https://example.invalid/share"}`)
	if _, e := call("list", "--drive", "guangya", "--share-file", share, "0"); e == nil {
		t.Fatal("unsupported share listing accepted")
	}
}
