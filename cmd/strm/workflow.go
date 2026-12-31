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

func positional(f *flag.FlagSet, name string) (string, error) {
	if f.NArg() != 1 || strings.TrimSpace(f.Arg(0)) == "" {
		return "", fmt.Errorf("provide one %s (flags before positional argument)", name)
	}
	return f.Arg(0), nil
}

func noPositionals(f *flag.FlagSet) error {
	if f.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	return nil
}

func readPlan(path string) (library.Plan, error) {
	var p library.Plan
	b, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("invalid plan: %w; regenerate plan", err)
	}
	if err = p.Validate(); err != nil {
		return p, err
	}
	if p.Work.Source != metadataKind {
		return p, errors.New("unknown plan provider; regenerate plan")
	}
	return p, nil
}

func shareInput(d drive.Provider, path string) (drive.ShareProvider, drive.ShareRef, error) {
	ref, err := readShare(path)
	if err != nil {
		return nil, ref, err
	}
	sp, ok := d.(drive.ShareProvider)
	if !ok {
		return nil, ref, errors.New("drive has no share capability")
	}
	return sp, ref, nil
}

func folderList(d drive.Provider, shareFile string) (func(context.Context, string) ([]drive.Entry, error), error) {
	if shareFile == "" {
		return d.List, nil
	}
	sp, ref, err := shareInput(d, shareFile)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, id string) ([]drive.Entry, error) { return sp.ListShare(ctx, ref, id) }, nil
}

// Preview and confirmation are deliberately separate operations.
func (c cli) runImport(ctx context.Context, f *flag.FlagSet, args []string, out io.Writer) error {
	driveName := f.String("drive", "", "drive provider (default: STRM_GO_DEFAULT_DRIVE)")
	work := f.String("work", "", "verified metadata type and ID, e.g. tv:123")
	shareFile := f.String("share-file", "", "authorized share JSON file")
	confirm := f.Bool("confirm", false, "apply a reviewed plan")
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Preview: strm import [--drive KIND] --work movie:ID|tv:ID [--share-file FILE] FOLDER_ID")
		fmt.Fprintln(f.Output(), "Apply:   strm import --confirm [--share-file FILE] PLAN")
		f.PrintDefaults()
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if *confirm {
		if *work != "" || *driveName != "" {
			return errors.New("apply a saved plan, not a new work or drive")
		}
		path, err := positional(f, "reviewed plan")
		if err != nil {
			return err
		}
		p, err := readPlan(path)
		if err != nil {
			return err
		}
		p, err = c.executeImport(ctx, p, *shareFile)
		if err != nil {
			return err
		}
		return output(out, p)
	}
	id, err := positional(f, "selected folder")
	if err != nil {
		return err
	}
	kind, workID, ok := strings.Cut(*work, ":")
	if !ok || (kind != "movie" && kind != "tv") || strings.TrimSpace(workID) == "" {
		return errors.New("verified --work movie:ID or tv:ID required")
	}
	p, err := c.previewImport(ctx, cmp.Or(*driveName, c.defaultDrive), id, kind, workID, *shareFile)
	if err != nil {
		return err
	}
	return output(out, p)
}

func (c cli) previewImport(ctx context.Context, driveName, id, kind, workID, shareFile string) (library.Plan, error) {
	var plan library.Plan
	if id == "0" && shareFile == "" {
		return plan, errors.New("select one work folder, not whole drive")
	}
	binding, err := c.binding(driveName)
	if err != nil {
		return plan, err
	}
	d := binding.provider
	if shareFile != "" {
		if _, ok := d.(drive.ShareProvider); !ok {
			return plan, errors.New("drive has no share capability")
		}
	}
	w, err := c.metadata.Details(ctx, kind, workID)
	if err != nil {
		return plan, err
	}
	if w.Type != kind || w.ID != workID || w.Source != metadataKind {
		return plan, errors.New("metadata does not match requested work")
	}
	if shareFile != "" {
		sp, ref, err := shareInput(d, shareFile)
		if err != nil {
			return plan, err
		}
		entries, err := library.ScanShare(ctx, sp, ref, id)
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
	return plan, plan.Validate()
}

func (c cli) executeImport(ctx context.Context, p library.Plan, shareFile string) (library.Plan, error) {
	if p.SourceKind == "received" {
		return p, errors.New("received plan is already organized")
	}
	if (p.SourceKind == "share") != (shareFile != "") {
		return p, errors.New("share-file must match plan source kind")
	}
	binding, err := c.binding(p.Drive)
	if err != nil {
		return p, err
	}
	d := binding.provider
	root := binding.root
	if root == "" || root == "0" {
		return p, fmt.Errorf("set %s to a non-root folder ID", binding.rootEnv)
	}
	if p.SourceKind == "share" {
		sp, ref, err := shareInput(d, shareFile)
		if err != nil {
			return p, err
		}
		return library.Receive(ctx, d, sp, ref, p, root)
	}
	return p, library.Apply(ctx, d, p, root)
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

func refreshMedia(ctx context.Context, endpoint, token string) error {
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

func (c cli) runSync(ctx context.Context, f *flag.FlagSet, args []string, out io.Writer) error {
	dir := f.String("output", os.Getenv("STRM_GO_LIBRARY_DIR"), "STRM output directory")
	base := f.String("base", cmp.Or(os.Getenv("STRM_GO_PLAY_URL"), "http://"+defaultListen), "reachable playback URL")
	noRefresh := f.Bool("no-refresh", false, "do not refresh the configured media server")
	if err := f.Parse(args); err != nil {
		return err
	}
	planPath, err := positional(f, "plan")
	if err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("set STRM_GO_LIBRARY_DIR or pass --output")
	}
	refreshURL, token := os.Getenv("MEDIA_SERVER_URL"), os.Getenv("MEDIA_SERVER_TOKEN")
	var endpoint string
	if !*noRefresh && refreshURL != "" {
		endpoint, err = serverRefreshURL(refreshURL, token)
		if err != nil {
			return err
		}
	}
	p, err := readPlan(planPath)
	if err != nil {
		return err
	}

	if _, err = c.binding(p.Drive); err != nil {
		return err
	}
	if err = library.WriteSTRM(*dir, p, *base, os.Getenv("STRM_GO_PLAY_SECRET"), p.Drive); err != nil {
		return err
	}
	if images, ok := c.metadata.(metadata.PosterProvider); ok && p.Work.Poster != "" {
		poster, err := images.PosterImage(ctx, p.Work.Poster)
		if err != nil {
			return fmt.Errorf("STRM/NFO written; poster failed: %w", err)
		}
		if err = library.WritePoster(*dir, p, poster); err != nil {
			return err
		}
	}
	result := map[string]any{"status": "synced", "count": len(p.Items)}
	if endpoint != "" {
		if err := refreshMedia(ctx, endpoint, token); err != nil {
			return fmt.Errorf("STRM/NFO synced; media refresh failed: %w", err)
		}
		result["refresh"] = "requested"
	}
	return output(out, result)
}
