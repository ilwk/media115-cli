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

func optionalShare(path string) (*drive.ShareRef, error) {
	if path == "" {
		return nil, nil
	}
	ref, err := readShare(path)
	if err != nil {
		return nil, err
	}
	return &ref, nil
}

func shareProvider(d drive.Provider) (drive.ShareProvider, error) {
	sp, ok := d.(drive.ShareProvider)
	if !ok {
		return nil, errors.New("drive has no share capability")
	}
	return sp, nil
}

func folderList(d drive.Provider, shareFile string) (func(context.Context, string) ([]drive.Entry, error), error) {
	ref, err := optionalShare(shareFile)
	if err != nil {
		return nil, err
	}
	if ref == nil {
		return d.List, nil
	}
	sp, err := shareProvider(d)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, id string) ([]drive.Entry, error) { return sp.ListShare(ctx, *ref, id) }, nil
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
		ref, err := optionalShare(*shareFile)
		if err != nil {
			return err
		}
		p, err = c.executeImport(ctx, p, ref)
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
	ref, err := optionalShare(*shareFile)
	if err != nil {
		return err
	}
	p, err := c.previewImport(ctx, cmp.Or(*driveName, c.defaultDrive), id, kind, workID, ref)
	if err != nil {
		return err
	}
	return output(out, p)
}

func (c cli) previewImport(ctx context.Context, driveName, id, kind, workID string, ref *drive.ShareRef) (library.Plan, error) {
	var plan library.Plan
	if id == "0" && ref == nil {
		return plan, errors.New("select one work folder, not whole drive")
	}
	binding, err := c.binding(driveName)
	if err != nil {
		return plan, err
	}
	d := binding.provider
	if ref != nil {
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
	if ref != nil {
		sp, err := shareProvider(d)
		if err != nil {
			return plan, err
		}
		entries, err := library.ScanShare(ctx, sp, *ref, id)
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

func (c cli) executeImport(ctx context.Context, p library.Plan, ref *drive.ShareRef) (library.Plan, error) {
	if p.SourceKind == "received" {
		return p, errors.New("received plan is already organized")
	}
	if (p.SourceKind == "share") != (ref != nil) {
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
		sp, err := shareProvider(d)
		if err != nil {
			return p, err
		}
		return library.Receive(ctx, d, sp, *ref, p, root)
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

type syncOptions struct {
	dir, base, secret, refreshURL, refreshToken string
}

func configuredSync(dir, base string, noRefresh bool) (syncOptions, error) {
	o := syncOptions{dir: dir, base: base, secret: os.Getenv("STRM_GO_PLAY_SECRET")}
	if dir == "" {
		return o, errors.New("set STRM_GO_LIBRARY_DIR or pass --output")
	}
	if _, err := library.PlaybackURL(base, o.secret, "115", "validate"); err != nil {
		return o, err
	}
	if refreshURL := os.Getenv("MEDIA_SERVER_URL"); !noRefresh && refreshURL != "" {
		o.refreshToken = os.Getenv("MEDIA_SERVER_TOKEN")
		endpoint, err := serverRefreshURL(refreshURL, o.refreshToken)
		if err != nil {
			return o, err
		}
		o.refreshURL = endpoint
	}
	return o, nil
}

func defaultPlaybackBase() string {
	return cmp.Or(os.Getenv("STRM_GO_PLAY_URL"), "http://"+defaultListen)
}

func (c cli) runSync(ctx context.Context, f *flag.FlagSet, args []string, out io.Writer) error {
	dir := f.String("output", os.Getenv("STRM_GO_LIBRARY_DIR"), "STRM output directory")
	base := f.String("base", defaultPlaybackBase(), "reachable playback URL")
	noRefresh := f.Bool("no-refresh", false, "do not refresh the configured media server")
	if err := f.Parse(args); err != nil {
		return err
	}
	path, err := positional(f, "plan")
	if err != nil {
		return err
	}
	opts, err := configuredSync(*dir, *base, *noRefresh)
	if err != nil {
		return err
	}
	p, err := readPlan(path)
	if err != nil {
		return err
	}
	result, err := c.syncPlan(ctx, p, opts)
	if err != nil {
		return err
	}
	return output(out, result)
}

func (c cli) syncPlan(ctx context.Context, p library.Plan, o syncOptions) (map[string]any, error) {
	if _, err := c.binding(p.Drive); err != nil {
		return nil, err
	}
	if err := library.WriteSTRM(o.dir, p, o.base, o.secret, p.Drive); err != nil {
		return nil, err
	}
	if images, ok := c.metadata.(metadata.PosterProvider); ok && p.Work.Poster != "" {
		poster, err := images.PosterImage(ctx, p.Work.Poster)
		if err != nil {
			return nil, fmt.Errorf("STRM/NFO written; poster failed: %w", err)
		}
		if err = library.WritePoster(o.dir, p, poster); err != nil {
			return nil, err
		}
	}
	result := map[string]any{"status": "synced", "count": len(p.Items)}
	if o.refreshURL != "" {
		if err := refreshMedia(ctx, o.refreshURL, o.refreshToken); err != nil {
			return nil, fmt.Errorf("STRM/NFO synced; media refresh failed: %w", err)
		}
		result["refresh"] = "requested"
	}
	return result, nil
}
