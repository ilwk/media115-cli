package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/library"
	"github.com/ilwk/strm-go/internal/metadata"
)

// A positional argument replaces its equivalent legacy flag, never both.
func positional(f *flag.FlagSet, value, name string) (string, error) {
	if f.NArg() > 1 || (f.NArg() == 1 && value != "") {
		return "", fmt.Errorf("provide one %s (flags before positional argument)", name)
	}
	if f.NArg() == 1 {
		value = f.Arg(0)
	}
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s required", name)
	}
	return value, nil
}

func readPlan(path string) (library.Plan, error) {
	var p library.Plan
	b, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("invalid plan: %w", err)
	}
	return p, nil
}

func destinationFor(p library.Plan) (library.Destination, error) {
	root := "STRM_GO_" + strings.ToUpper(p.Drive) + "_ROOT"
	key := root + "_" + strings.ToUpper(p.Work.Category())
	dest := library.Destination{ID: strings.TrimSpace(os.Getenv(key))}
	if dest.ID == "" {
		key = root
		dest = library.Destination{ID: strings.TrimSpace(os.Getenv(key)), IncludeCategory: true}
	}
	if dest.ID == "" || dest.ID == "0" {
		return dest, fmt.Errorf("set %s to a non-root folder ID", key)
	}
	return dest, nil
}

// import is intentionally two-phase: preview the selected work, then apply
// that exact saved plan. It never selects a search result or writes on preview.
func runImport(ctx context.Context, f *flag.FlagSet, args []string, out io.Writer, drives map[string]drive.Provider, metas map[string]metadata.Provider) error {
	folder := f.String("folder", "", "selected work folder ID")
	work := f.String("work", "", "verified metadata type and ID, e.g. tv:123")
	shareFile := f.String("share-file", "", "authorized share JSON file (optional)")
	path := f.String("plan", "", "reviewed plan JSON file")
	confirm := f.Bool("confirm", false, "apply a reviewed plan")
	driveName := f.String("drive", "115", "drive provider")
	metaName := f.String("source", "tmdb", "metadata provider")
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Preview: strm import --work tv:ID [--share-file FILE] FOLDER_ID")
		fmt.Fprintln(f.Output(), "Apply:   strm import --confirm [--share-file FILE] PLAN")
		f.PrintDefaults()
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if *confirm {
		if *work != "" || *folder != "" {
			return errors.New("apply a saved plan, not a new work or folder")
		}
		planPath, err := positional(f, *path, "reviewed plan")
		if err != nil {
			return err
		}
		p, err := readPlan(planPath)
		if err != nil {
			return err
		}
		p, err = executeImport(ctx, drives, p, *shareFile)
		if err != nil {
			return err
		}
		return output(out, p)
	}
	if *path != "" {
		return errors.New("applying an existing plan requires --confirm")
	}
	id, err := positional(f, *folder, "selected folder")
	if err != nil {
		return err
	}
	kind, workID, ok := strings.Cut(*work, ":")
	if !ok || (kind != "movie" && kind != "tv") || strings.TrimSpace(workID) == "" {
		return errors.New("verified --work movie:ID or tv:ID required")
	}
	p, err := previewImport(ctx, drives, metas, *driveName, *metaName, id, kind, workID, *shareFile)
	if err != nil {
		return err
	}
	return output(out, p)
}

func previewImport(ctx context.Context, drives map[string]drive.Provider, metas map[string]metadata.Provider, driveName, metaName, id, kind, workID, shareFile string) (library.Plan, error) {
	var plan library.Plan
	if kind != "movie" && kind != "tv" || workID == "" {
		return plan, errors.New("verified metadata type and ID required")
	}
	if id == "" || shareFile == "" && id == "0" {
		return plan, errors.New("select one work folder, not whole drive")
	}
	d, ok := drives[driveName]
	if !ok {
		return plan, errors.New("unknown drive provider")
	}
	m, ok := metas[metaName]
	if !ok {
		return plan, errors.New("unknown metadata provider")
	}
	w, err := m.Details(ctx, kind, workID)
	if err != nil {
		return plan, err
	}
	if shareFile != "" {
		ref, err := readShare(shareFile)
		if err != nil {
			return plan, err
		}
		shares, ok := d.(drive.ShareProvider)
		if !ok {
			return plan, errors.New("drive has no share capability")
		}
		entries, err := library.ScanShare(ctx, shares, ref, id)
		if err != nil {
			return plan, err
		}
		plan, err = library.PlanShare(w, id, entries)
		if err != nil {
			return plan, err
		}
	} else {
		entries, err := library.Scan(ctx, d, id)
		if err != nil {
			return plan, err
		}
		plan, err = library.PlanWork(w, id, entries)
		if err != nil {
			return plan, err
		}
	}
	plan.Drive = driveName
	return plan, nil
}

func executeImport(ctx context.Context, drives map[string]drive.Provider, p library.Plan, shareFile string) (library.Plan, error) {
	d, ok := drives[p.Drive]
	if !ok {
		return p, errors.New("unknown plan drive provider")
	}
	dest, err := destinationFor(p)
	if err != nil {
		return p, err
	}
	switch p.SourceKind {
	case "share":
		ref, err := readShare(shareFile)
		if err != nil {
			return p, err
		}
		shares, ok := d.(drive.ShareProvider)
		if !ok {
			return p, errors.New("drive has no share capability")
		}
		return library.Receive(ctx, d, shares, ref, p, dest)
	case "owned", "":
		if shareFile != "" {
			return p, errors.New("share-file is only valid for a share plan")
		}
		return p, library.Apply(ctx, d, p, dest)
	default:
		return p, errors.New("expected a new owned or share plan")
	}
}

func serverRefreshURL(base, token string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || token == "" {
		return "", errors.New("valid media server URL and MEDIA_SERVER_TOKEN required")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/Library/Refresh"
	u.RawPath = ""
	return u.String(), nil
}

func refreshMedia(ctx context.Context, base, token string) error {
	endpoint, err := serverRefreshURL(base, token)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return err
	}
	r.Header.Set("X-Emby-Token", token)
	c := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("media refresh HTTP %d", resp.StatusCode)
	}
	return nil
}

func runSync(ctx context.Context, f *flag.FlagSet, args []string, out io.Writer, drives map[string]drive.Provider, metas map[string]metadata.Provider, secret string) error {
	path := f.String("plan", "", "owned plan JSON file")
	dir := f.String("output", os.Getenv("STRM_GO_LIBRARY_DIR"), "STRM output directory")
	base := f.String("base", cmp.Or(os.Getenv("STRM_GO_PLAY_URL"), "http://"+defaultListen), "reachable playback URL")
	noRefresh := f.Bool("no-refresh", false, "do not refresh the configured media server")
	if err := f.Parse(args); err != nil {
		return err
	}
	planPath, err := positional(f, *path, "plan")
	if err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("set STRM_GO_LIBRARY_DIR or pass --output")
	}
	refreshURL, token := os.Getenv("MEDIA_SERVER_URL"), os.Getenv("MEDIA_SERVER_TOKEN")
	if !*noRefresh && refreshURL != "" {
		if _, err := serverRefreshURL(refreshURL, token); err != nil {
			return err
		}
	}
	p, err := readPlan(planPath)
	if err != nil {
		return err
	}
	if _, ok := drives[p.Drive]; !ok {
		return errors.New("unknown plan drive provider; regenerate plan")
	}
	if err = library.WriteSTRM(*dir, p, *base, secret, p.Drive); err != nil {
		return err
	}
	if p.Work.Poster != "" {
		m, ok := metas[p.Work.Source]
		if !ok {
			return errors.New("STRM/NFO written; unknown metadata provider")
		}
		poster, err := m.PosterImage(ctx, p.Work.Poster)
		if err != nil {
			return fmt.Errorf("STRM/NFO written; poster failed: %w", err)
		}
		if err = library.WritePoster(*dir, p, poster); err != nil {
			return err
		}
	}
	result := map[string]any{"status": "synced", "count": len(p.Items)}
	if !*noRefresh && refreshURL != "" {
		if err := refreshMedia(ctx, refreshURL, token); err != nil {
			return fmt.Errorf("STRM/NFO synced; media refresh failed: %w", err)
		}
		result["refresh"] = "requested"
	}
	return output(out, result)
}
