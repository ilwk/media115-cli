package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/library"
	"github.com/ilwk/strm-go/internal/metadata"
)

type webMetadata struct{ testMetadata }

func (webMetadata) Search(_ context.Context, title string) ([]metadata.Work, error) {
	return []metadata.Work{{Source: "tmdb", ID: "42", Title: title, Year: "2025", Type: "movie"}}, nil
}

const webPassword = "fixture-test-password"

func testWeb(t *testing.T, dir string) (http.Handler, *testDrive) {
	t.Helper()
	d := &testDrive{owned: map[string][]drive.Entry{}, share: []drive.Entry{{ID: "s1", Name: "example.mkv", Size: 100, SHA1: strings.Repeat("a", 40)}}}
	c := cli{drives: map[string]driveBinding{"115": {provider: d, root: "root", rootEnv: "STRM_GO_115_ROOT", configured: true}}, defaultDrive: "115", metadata: webMetadata{}, search: &testSearch{}}
	ui, err := newWebUI(c, syncOptions{dir: dir, base: "http://127.0.0.1:8091", secret: strings.Repeat("x", 32)}, webPassword)
	if err != nil {
		t.Fatal(err)
	}
	return ui.handler(library.Handler(c.playbackProviders(), strings.Repeat("x", 32))), d
}
func webRequest(t *testing.T, h http.Handler, method, path string, v any, auth, header bool) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	if v != nil {
		if err := json.NewEncoder(&body).Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, path, &body)
	if auth {
		r.SetBasicAuth("strm", webPassword)
	}
	if header {
		r.Header.Set("X-Strm-UI", "1")
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func tokenFrom(t *testing.T, w *httptest.ResponseRecorder, key string) string {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode %v: %s", err, w.Body.String())
	}
	token, _ := p[key].(string)
	if token == "" {
		t.Fatalf("missing %s: %v", key, p)
	}
	return token
}
func TestWebShareFlow(t *testing.T) {
	dir := t.TempDir()
	h, d := testWeb(t, dir)
	if w := webRequest(t, h, "GET", "/", nil, false, false); w.Code != 401 {
		t.Fatal("UI not protected")
	}
	if w := webRequest(t, h, "GET", "/health", nil, false, false); w.Code != 200 {
		t.Fatal("health requires auth")
	}
	if w := webRequest(t, h, "GET", "/", nil, true, false); w.Code != 200 || !strings.Contains(w.Body.String(), "今天想看什么") {
		t.Fatal("UI absent")
	}
	if w := webRequest(t, h, "GET", "/ui/app.js", nil, true, false); w.Code != 200 || !strings.Contains(w.Body.String(), "confirm") {
		t.Fatal("JS absent")
	}
	if w := webRequest(t, h, "POST", "/ui/api/search", map[string]string{"title": "Example"}, true, false); w.Code != 403 {
		t.Fatal("CSRF guard failed")
	}
	if w := webRequest(t, h, "POST", "/ui/api/search", map[string]string{"title": "Example"}, true, true); w.Code != 200 || !strings.Contains(w.Body.String(), "works") {
		t.Fatalf("search %d %s", w.Code, w.Body.String())
	}
	in := webShareInput{URL: "https://115.com/s/sample", Password: "test", Folder: "0", Work: "movie:42"}
	if w := webRequest(t, h, "POST", "/ui/api/list", in, true, true); w.Code != 200 || !strings.Contains(w.Body.String(), "example.mkv") {
		t.Fatalf("list %d %s", w.Code, w.Body.String())
	}
	w := webRequest(t, h, "POST", "/ui/api/preview", in, true, true)
	if w.Code != 200 || d.receives+d.dirs != 0 {
		t.Fatalf("preview %d %s (writes %d)", w.Code, w.Body.String(), d.receives+d.dirs)
	}
	token := tokenFrom(t, w, "token")
	w = webRequest(t, h, "POST", "/ui/api/confirm", map[string]string{"token": token}, true, true)
	if w.Code != 200 || d.receives != 1 {
		t.Fatalf("confirm %d %s", w.Code, w.Body.String())
	}
	path := filepath.Join(dir, "Movies", "Example (2025) [tmdbid=42]", "Example.strm")
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "id=play-s1") {
		t.Fatalf("STRM %v %s", err, b)
	}
	if w = webRequest(t, h, "POST", "/ui/api/confirm", map[string]string{"token": token}, true, true); w.Code != 409 || d.receives != 1 {
		t.Fatal("replayed upload")
	}
}
func TestWebSyncRetryDoesNotReTransfer(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "library")
	if err := os.WriteFile(dir, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	h, d := testWeb(t, dir)
	in := webShareInput{URL: "https://115.com/s/sample", Folder: "0", Work: "movie:42"}
	w := webRequest(t, h, "POST", "/ui/api/preview", in, true, true)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	token := tokenFrom(t, w, "token")
	w = webRequest(t, h, "POST", "/ui/api/confirm", map[string]string{"token": token}, true, true)
	if w.Code != 502 || d.receives != 1 || !strings.Contains(w.Body.String(), "transferred") {
		t.Fatalf("unexpected sync failure %d %s", w.Code, w.Body.String())
	}
	retry := tokenFrom(t, w, "retry")
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	w = webRequest(t, h, "POST", "/ui/api/confirm", map[string]string{"token": retry}, true, true)
	if w.Code != 200 || d.receives != 1 {
		t.Fatalf("sync retry repeated transfer %d %s", w.Code, w.Body.String())
	}
}
