package library

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/metadata"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Item struct {
	File     drive.Entry `json:"file"`
	Relative string      `json:"relative"`
	Season   int         `json:"season,omitempty"`
	Episode  int         `json:"episode,omitempty"`
}
type Plan struct {
	SourceKind string        `json:"source_kind,omitempty"`
	Drive      string        `json:"drive"`
	Work       metadata.Work `json:"work"`
	Category   string        `json:"category"`
	SourceID   string        `json:"source_id"`
	Items      []Item        `json:"items"`
}

var epPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s([0-9]{1,3})[ ._-]*e([0-9]{1,4})(?:[^0-9]|$)`)
var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".m4v": true, ".ts": true, ".webm": true, ".wmv": true, ".m2ts": true}

func IsVideo(s string) bool { return videoExt[strings.ToLower(filepath.Ext(s))] }
func Component(s string) (string, error) {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, s))
	s = strings.TrimRight(s, ". ")
	if s == "" || s == "." || s == ".." || len([]byte(s)) > 200 {
		return "", errors.New("invalid path component")
	}
	return s, nil
}
func PlanWork(w metadata.Work, source string, files []drive.Entry) (Plan, error) {
	return planWork(w, source, files, false)
}
func PlanShare(w metadata.Work, source string, files []drive.Entry) (Plan, error) {
	return planWork(w, source, files, true)
}
func planWork(w metadata.Work, source string, files []drive.Entry, share bool) (Plan, error) {
	p := Plan{Work: w, Category: w.Category(), SourceID: source, Items: []Item{}, SourceKind: "owned"}
	if share {
		p.SourceKind = "share"
	}
	if !w.Valid() {
		return p, errors.New("choose a verified TMDB movie or TV id")
	}
	title, e := Component(w.Display())
	if e != nil {
		return p, e
	}
	year := w.Year
	if year == "" {
		return p, errors.New("TMDB release year missing")
	}
	if _, e = strconv.Atoi(year); e != nil {
		return p, errors.New("invalid year")
	}
	folder := fmt.Sprintf("%s (%s)", title, year)
	if w.Source == "tmdb" {
		if _, e := strconv.Atoi(w.ID); e != nil {
			return p, errors.New("invalid TMDB ID")
		}
		folder += fmt.Sprintf(" [tmdbid=%s]", w.ID)
	}
	seen := map[string]bool{}
	for _, f := range files {
		if f.Directory || !IsVideo(f.Name) {
			continue
		}
		if f.ID == "" || (!share && f.PlayID == "") {
			return p, errors.New("file has no stable playback id")
		}
		base, err := Component(strings.TrimSuffix(f.Name, filepath.Ext(f.Name)))
		if err != nil {
			return p, err
		}
		item := Item{File: f}
		if w.Type == "tv" {
			m := epPattern.FindStringSubmatch(base)
			if m == nil {
				return p, fmt.Errorf("episode needs explicit SxxExx: %s", f.Name)
			}
			item.Season, _ = strconv.Atoi(m[1])
			item.Episode, _ = strconv.Atoi(m[2])
			if item.Episode <= 0 {
				return p, errors.New("episode must be positive")
			}
			item.Relative = filepath.Join(p.Category, folder, fmt.Sprintf("Season %02d", item.Season), fmt.Sprintf("%s - S%02dE%02d.strm", title, item.Season, item.Episode))
		} else {
			item.Relative = filepath.Join(p.Category, folder, title+".strm")
		}
		if seen[item.Relative] {
			return p, fmt.Errorf("duplicate target: %s; select one version", item.Relative)
		}
		seen[item.Relative] = true
		p.Items = append(p.Items, item)
	}
	if len(p.Items) == 0 {
		return p, errors.New("no video selected")
	}
	return p, nil
}

func Scan(ctx context.Context, d drive.Provider, root string) ([]drive.Entry, error) {
	return scan(ctx, root, d.List)
}
func ScanShare(ctx context.Context, d drive.ShareProvider, ref drive.ShareRef, root string) ([]drive.Entry, error) {
	return scan(ctx, root, func(c context.Context, id string) ([]drive.Entry, error) { return d.ListShare(c, ref, id) })
}
func scan(ctx context.Context, root string, list func(context.Context, string) ([]drive.Entry, error)) ([]drive.Entry, error) {
	var files []drive.Entry
	visited := map[string]bool{}
	var walk func(string, int) error
	walk = func(id string, depth int) error {
		if depth > 64 || visited[id] {
			return errors.New("directory cycle or too deep")
		}
		visited[id] = true
		rows, e := list(ctx, id)
		if e != nil {
			return e
		}
		for _, r := range rows {
			if r.Directory {
				if e = walk(r.ID, depth+1); e != nil {
					return e
				}
			} else if IsVideo(r.Name) {
				files = append(files, r)
			}
		}
		return nil
	}
	e := walk(root, 0)
	return files, e
}

func signature(secret, provider, id string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(provider + "\n" + id))
	return hex.EncodeToString(m.Sum(nil))
}
func PlaybackURL(base, secret, provider, id string) (string, error) {
	if len(secret) < 32 {
		return "", errors.New("STRM_GO_PLAY_SECRET must have at least 32 characters")
	}
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid playback base URL")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/play"
	u.RawQuery = url.Values{"provider": {provider}, "id": {id}, "sig": {signature(secret, provider, id)}}.Encode()
	return u.String(), nil
}
func Handler(providers map[string]drive.Provider, secret string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /play", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p, id, sig := q.Get("provider"), q.Get("id"), q.Get("sig")
		d, ok := providers[p]
		if len(secret) < 32 || !ok || id == "" || len(id) > 512 || !hmac.Equal([]byte(sig), []byte(signature(secret, p, id))) {
			http.Error(w, "forbidden", 403)
			return
		}
		loc, e := d.Resolve(r.Context(), id, r.UserAgent())
		if e != nil {
			http.Error(w, "unable to resolve playback", 502)
			return
		}
		u, e := url.Parse(loc)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			http.Error(w, "invalid playback location", 502)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		http.Redirect(w, r, loc, http.StatusFound)
	})
	return mux
}

// WriteSTRM refuses to overwrite unrelated files; os.Root confines paths to the output tree.
func WriteSTRM(root string, p Plan, base, secret, provider string) error {
	if p.SourceKind == "share" {
		return errors.New("receive and verify the share before generating STRM")
	}
	if len(p.Items) == 0 {
		return errors.New("empty plan")
	}
	if e := os.MkdirAll(root, 0755); e != nil {
		return e
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	for _, it := range p.Items {
		if it.File.PlayID == "" || !filepath.IsLocal(it.Relative) || filepath.Ext(it.Relative) != ".strm" {
			return errors.New("invalid relative STRM path")
		}
		link, e := PlaybackURL(base, secret, provider, it.File.PlayID)
		if e != nil {
			return e
		}
		if e = writeNew(r, it.Relative, []byte(link+"\n")); e != nil {
			return e
		}
	}
	if len(p.Items) > 0 {
		dir := filepath.Dir(p.Items[0].Relative)
		name := "movie.nfo"
		if p.Work.Type == "tv" {
			dir = filepath.Dir(dir)
			name = "tvshow.nfo"
		}
		tag := "movie"
		if p.Work.Type == "tv" {
			tag = "tvshow"
		}
		v := struct {
			XMLName xml.Name
			Title   string `xml:"title"`
			Year    string `xml:"year"`
			Plot    string `xml:"plot"`
			TMDB    string `xml:"tmdbid,omitempty"`
			Unique  struct {
				Source string `xml:"type,attr"`
				ID     string `xml:",chardata"`
			} `xml:"uniqueid"`
		}{XMLName: xml.Name{Local: tag}, Title: p.Work.Display(), Year: p.Work.Year, Plot: p.Work.Overview}
		if p.Work.Source == "tmdb" {
			v.TMDB = p.Work.ID
		}
		v.Unique.Source = p.Work.Source
		v.Unique.ID = p.Work.ID
		b, e := xml.MarshalIndent(v, "", "  ")
		if e != nil {
			return e
		}
		if e = writeNew(r, filepath.Join(dir, name), append([]byte(xml.Header), b...)); e != nil {
			return e
		}
	}
	return nil
}
func writeNew(r *os.Root, path string, b []byte) error {
	if e := r.MkdirAll(filepath.Dir(path), 0755); e != nil {
		return e
	}
	if old, e := r.ReadFile(path); e == nil {
		if string(old) == string(b) {
			return nil
		}
		return fmt.Errorf("refusing to overwrite differing file: %s", path)
	} else if !errors.Is(e, fs.ErrNotExist) {
		return e
	}
	f, e := r.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if e != nil {
		return e
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil {
		_ = r.Remove(path)
		return werr
	}
	return cerr
}

// WritePoster adds a TMDB poster to the work folder without overwriting an existing poster.
func WritePoster(root string, p Plan, jpeg []byte) error {
	if len(jpeg) == 0 {
		return nil
	}
	if len(p.Items) == 0 {
		return errors.New("empty plan")
	}
	relative := p.Items[0].Relative
	if !filepath.IsLocal(relative) {
		return errors.New("invalid path")
	}
	dir := filepath.Dir(relative)
	if p.Work.Type == "tv" {
		dir = filepath.Dir(dir)
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	return writeNew(r, filepath.Join(dir, "poster.jpg"), jpeg)
}
