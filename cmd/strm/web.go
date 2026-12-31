package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/library"
	"github.com/ilwk/strm-go/internal/metadata"
	"github.com/ilwk/strm-go/internal/search"
)

//go:embed web/*
var webAssets embed.FS

const previewTTL = 15 * time.Minute
const previewLimit = 24

type webPreview struct {
	plan    library.Plan
	ref     *drive.ShareRef
	expires time.Time
}

type webUI struct {
	cli        cli
	opts       syncOptions
	password   [32]byte
	mu         sync.Mutex
	transferMu sync.Mutex
	previews   map[string]webPreview
}

func newWebUI(c cli, opts syncOptions, password string) (*webUI, error) {
	if len(password) < 16 {
		return nil, errors.New("STRM_GO_WEB_PASSWORD must have at least 16 characters when --web is enabled")
	}
	b, err := c.binding("115")
	if err != nil || !b.configured || b.root == "" || b.root == "0" {
		return nil, errors.New("--web requires STRM_GO_115_COOKIE and STRM_GO_115_ROOT for share transfer")
	}
	if _, err = shareProvider(b.provider); err != nil {
		return nil, err
	}
	return &webUI{cli: c, opts: opts, password: sha256.Sum256([]byte(password)), previews: make(map[string]webPreview)}, nil
}

func (u *webUI) handler(playback http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/play", playback)
	mux.Handle("/health", playback)
	mux.Handle("/", u)
	return mux
}

func (u *webUI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	name, pass, ok := r.BasicAuth()
	hash := sha256.Sum256([]byte(pass))
	if !ok || name != "strm" || subtle.ConstantTimeCompare(hash[:], u.password[:]) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="strm"`)
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet {
		var asset, ctype string
		switch r.URL.Path {
		case "/", "/ui/":
			asset, ctype = "index.html", "text/html; charset=utf-8"
		case "/ui/style.css":
			asset, ctype = "style.css", "text/css; charset=utf-8"
		case "/ui/app.js":
			asset, ctype = "app.js", "text/javascript; charset=utf-8"
		default:
			http.NotFound(w, r)
			return
		}
		data, err := webAssets.ReadFile("web/" + asset)
		if err != nil {
			http.Error(w, "UI asset unavailable", 500)
			return
		}
		w.Header().Set("Content-Type", ctype)
		_, _ = w.Write(data)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	// Only first-party script requests are allowed; cross-origin forms/fetches
	// cannot set this custom header without a CORS preflight (never granted).
	if r.Header.Get("X-Strm-UI") != "1" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "Invalid UI request", http.StatusForbidden)
		return
	}
	// Large transfers can exceed playback's short write timeout. Only the UI
	// requests use the longer, bounded deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	switch r.URL.Path {
	case "/ui/api/search":
		u.search(ctx, w, r)
	case "/ui/api/list":
		u.list(ctx, w, r)
	case "/ui/api/preview":
		u.preview(ctx, w, r)
	case "/ui/api/confirm":
		u.confirm(ctx, w, r)
	default:
		http.NotFound(w, r)
	}
}

func readUIJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid request")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("invalid request")
	}
	return nil
}
func webJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func webError(w http.ResponseWriter, status int, err error) {
	webJSON(w, status, map[string]string{"error": err.Error()})
}

func (u *webUI) search(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string `json:"title"`
	}
	if err := readUIJSON(w, r, &in); err != nil {
		webError(w, 400, err)
		return
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || len(title) > 400 {
		webError(w, 400, errors.New("enter a work title"))
		return
	}
	candidates, err := u.cli.search.Search(ctx, search.Query{Keyword: title, Provider: "115"})
	if err != nil {
		webError(w, 502, err)
		return
	}
	works, err := u.cli.metadata.Search(ctx, title)
	if err != nil {
		webError(w, 502, err)
		return
	}
	// The UI intentionally exposes only providers that can verify share transfer.
	candidates = filter115(candidates)
	if len(candidates) > 100 {
		candidates = candidates[:100]
	}
	valid := make([]metadata.Work, 0, min(len(works), 20))
	for _, work := range works {
		if work.Valid() && work.Source == metadataKind {
			valid = append(valid, work)
			if len(valid) == 20 {
				break
			}
		}
	}
	webJSON(w, 200, map[string]any{"candidates": candidates, "works": valid})
}
func filter115(items []search.Candidate) []search.Candidate {
	out := make([]search.Candidate, 0, len(items))
	for _, item := range items {
		if item.Provider == "115" {
			out = append(out, item)
		}
	}
	return out
}

type webShareInput struct {
	URL      string `json:"url"`
	Password string `json:"password,omitempty"`
	Folder   string `json:"folder"`
	Work     string `json:"work,omitempty"`
}

func (in webShareInput) ref() (*drive.ShareRef, error) {
	if strings.TrimSpace(in.URL) == "" || len(in.URL) > 2000 || len(in.Password) > 128 || in.Folder == "" || len(in.Folder) > 128 {
		return nil, errors.New("invalid share folder or reference")
	}
	return &drive.ShareRef{URL: in.URL, Password: in.Password}, nil
}

func (u *webUI) list(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var in webShareInput
	if err := readUIJSON(w, r, &in); err != nil {
		webError(w, 400, err)
		return
	}
	ref, err := in.ref()
	if err != nil {
		webError(w, 400, err)
		return
	}
	b, _ := u.cli.binding("115")
	sp, _ := shareProvider(b.provider)
	rows, err := sp.ListShare(ctx, *ref, in.Folder)
	if err != nil {
		webError(w, 502, err)
		return
	}
	type entry struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Directory bool   `json:"directory"`
	}
	out := make([]entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, entry{row.ID, row.Name, row.Directory})
	}
	webJSON(w, 200, out)
}

func (u *webUI) put(p webPreview) (string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	now := time.Now()
	for k, v := range u.previews {
		if now.After(v.expires) {
			delete(u.previews, k)
		}
	}
	if len(u.previews) >= previewLimit {
		return "", errors.New("too many pending previews; wait for old previews to expire")
	}
	token := rand.Text()
	p.expires = now.Add(previewTTL)
	u.previews[token] = p
	return token, nil
}
func (u *webUI) take(token string) (webPreview, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	p, ok := u.previews[token]
	delete(u.previews, token)
	return p, ok && time.Now().Before(p.expires)
}

func (u *webUI) preview(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var in webShareInput
	if err := readUIJSON(w, r, &in); err != nil {
		webError(w, 400, err)
		return
	}
	ref, err := in.ref()
	if err != nil {
		webError(w, 400, err)
		return
	}
	kind, id, ok := strings.Cut(in.Work, ":")
	if !ok || (kind != "movie" && kind != "tv") || id == "" || len(id) > 32 {
		webError(w, 400, errors.New("select a verified work"))
		return
	}
	p, err := u.cli.previewImport(ctx, "115", in.Folder, kind, id, ref)
	if err != nil {
		webError(w, 400, err)
		return
	}
	// The share importer cannot safely verify items missing hashes or sizes.
	if err := p.ValidateShareTransfer(); err != nil {
		webError(w, 400, err)
		return
	}
	token, err := u.put(webPreview{plan: p, ref: ref})
	if err != nil {
		webError(w, 429, err)
		return
	}
	paths := make([]string, 0, len(p.Items))
	for _, it := range p.Items {
		paths = append(paths, it.Relative)
	}
	webJSON(w, 200, map[string]any{"token": token, "title": p.Work.Title, "year": p.Work.Year, "category": p.Category, "paths": paths})
}

func (u *webUI) confirm(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if err := readUIJSON(w, r, &in); err != nil {
		webError(w, 400, err)
		return
	}
	if !u.transferMu.TryLock() {
		webJSON(w, 409, map[string]string{"stage": "busy", "error": "another import is running; retry this preview when it finishes"})
		return
	}
	defer u.transferMu.Unlock()
	p, ok := u.take(in.Token)
	if !ok {
		webError(w, 409, errors.New("preview expired or already used; inspect destination before repeating a transfer"))
		return
	}
	plan := p.plan
	if plan.SourceKind == "share" {
		result, err := u.cli.executeImport(ctx, plan, p.ref)
		if err != nil {
			webError(w, 502, fmt.Errorf("transfer stopped; inspect the cloud destination before retrying: %w", err))
			return
		}
		plan = result
	}
	result, err := u.cli.syncPlan(ctx, plan, u.opts)
	if err != nil {
		// Keep the received plan briefly; retrying sync must never re-transfer.
		retry, saveErr := u.put(webPreview{plan: plan})
		v := map[string]any{"stage": "transferred", "error": err.Error()}
		if saveErr == nil {
			v["retry"] = retry
		}
		webJSON(w, 502, v)
		return
	}
	webJSON(w, 200, result)
}
