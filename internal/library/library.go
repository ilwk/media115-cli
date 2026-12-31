package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/metadata"
)

type Item struct {
	File     drive.Entry `json:"file"`
	Relative string      `json:"relative"`
	Season   int         `json:"season,omitempty"`
	Episode  int         `json:"episode,omitempty"`
}
type Plan struct {
	SourceKind string        `json:"source_kind"`
	Drive      string        `json:"drive"`
	Work       metadata.Work `json:"work"`
	Category   string        `json:"category"`
	SourceID   string        `json:"source_id"`
	Items      []Item        `json:"items"`
}

// workDir returns the work folder of a non-empty plan, above any season folder.
func (p Plan) workDir() string {
	dir := filepath.Dir(p.Items[0].Relative)
	if p.Work.Type == "tv" {
		dir = filepath.Dir(dir)
	}
	return dir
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
	title, e := Component(w.Title)
	if e != nil {
		return p, e
	}
	year := w.Year
	if year == "" {
		return p, errors.New("TMDB release year missing")
	}
	if y, err := strconv.Atoi(year); err != nil || len(year) != 4 || y <= 0 {
		return p, errors.New("invalid year")
	}
	folder := fmt.Sprintf("%s (%s)", title, year)
	if w.Source == "tmdb" {
		if id, e := strconv.Atoi(w.ID); e != nil || id <= 0 {
			return p, errors.New("invalid TMDB ID")
		}
		folder += fmt.Sprintf(" [tmdbid=%s]", w.ID)
	}
	seen := map[string]bool{}
	seenIDs := map[string]bool{}
	for _, f := range files {
		if f.Directory || !IsVideo(f.Name) {
			continue
		}
		if strings.TrimSpace(f.ID) == "" || (!share && strings.TrimSpace(f.PlayID) == "") {
			return p, errors.New("file has no stable playback id")
		}
		if seenIDs[f.ID] {
			return p, errors.New("duplicate file ID")
		}
		seenIDs[f.ID] = true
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
		if !filepath.IsLocal(item.Relative) {
			return p, errors.New("invalid relative path")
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

// Validate the current plan schema and its derived, canonical paths before
// using it for either cloud operations or local output.
func (p Plan) Validate() error {
	switch p.SourceKind {
	case "owned", "received":
		if strings.TrimSpace(p.SourceID) == "" || p.SourceID == "0" {
			return errors.New("invalid owned source; regenerate plan")
		}
	case "share":
		if strings.TrimSpace(p.SourceID) == "" {
			return errors.New("invalid share source; regenerate plan")
		}
	default:
		return errors.New("invalid source_kind; regenerate plan")
	}
	if strings.TrimSpace(p.Drive) == "" {
		return errors.New("missing drive provider; regenerate plan")
	}
	files := make([]drive.Entry, len(p.Items))
	for i, item := range p.Items {
		files[i] = item.File
	}
	_, err := p.matchGroups(files, false)
	return err
}

func (p Plan) ValidateSync() error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p.SourceKind == "share" {
		return errors.New("confirm and verify the share before generating STRM")
	}
	return nil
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
