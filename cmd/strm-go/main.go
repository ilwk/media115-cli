package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/library"
	"github.com/ilwk/strm-go/internal/metadata"
	"github.com/ilwk/strm-go/internal/search"
	"github.com/ilwk/strm-go/internal/tmdb"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const usage = `strm-go <command>
  search --query NAME --source pansou --provider 115          query configured authorized index
  identify --query NAME                       search TMDB
  list --folder ID                            list authorized 115 directory
  plan --folder ID --type movie|tv --source tmdb --id ID  read-only library plan
  share-list --share-file FILE --folder ID   inspect authorized share
  share-plan --share-file FILE --folder ID --type movie|tv --id ID
  receive --share-file FILE --plan FILE --confirm   receive into final category
  apply --plan FILE --confirm                 organize authorized source files
  sync --plan FILE --output DIR --base URL    create STRM and NFO from plan
  serve --listen 127.0.0.1:8091               authenticated playback redirect
  refresh --url URL                           request Emby/Jellyfin library refresh
Environment: STRM_GO_115_TOKEN, STRM_GO_115_COOKIE, TMDB_TOKEN, STRM_GO_PLAY_SECRET, MEDIA_SERVER_TOKEN
PANSOU_URL, PANSOU_TOKEN
Category roots: STRM_GO_115_ROOT_MOVIES, STRM_GO_115_ROOT_TV, STRM_GO_115_ROOT_ANIME
`

func output(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(v)
}
func flags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(os.Stderr)
	return f
}
func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Fprint(out, usage)
		return nil
	}
	f := flags(args[0])
	p115 := drive.New115(os.Getenv("STRM_GO_115_TOKEN"))
	p115.ShareCookie = os.Getenv("STRM_GO_115_COOKIE")
	drives := map[string]drive.Provider{"115": p115}
	metas := map[string]metadata.Provider{"tmdb": tmdb.New(os.Getenv("TMDB_TOKEN"))}
	searches := map[string]search.Provider{"pansou": search.NewPanSou(os.Getenv("PANSOU_URL"), os.Getenv("PANSOU_TOKEN"))}
	secret := os.Getenv("STRM_GO_PLAY_SECRET")
	switch args[0] {
	case "search":
		q := f.String("query", "", "keyword")
		provider := f.String("provider", "115", "drive kind")
		source := f.String("source", "pansou", "search provider")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		s, ok := searches[*source]
		if !ok {
			return errors.New("unknown search provider")
		}
		result, e := s.Search(ctx, search.Query{Keyword: *q, Provider: *provider})
		if e != nil {
			return e
		}
		return output(out, result)
	case "identify":
		q := f.String("query", "", "title")
		source := f.String("source", "tmdb", "metadata provider")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if strings.TrimSpace(*q) == "" {
			return errors.New("query required")
		}
		m, ok := metas[*source]
		if !ok {
			return errors.New("unknown metadata provider")
		}
		v, e := m.Search(ctx, *q)
		if e != nil {
			return e
		}
		return output(out, v)
	case "list":
		id := f.String("folder", "", "folder id")
		driveName := f.String("drive", "115", "drive provider")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if *id == "" {
			return errors.New("folder required")
		}
		d, ok := drives[*driveName]
		if !ok {
			return errors.New("unknown drive provider")
		}
		v, e := d.List(ctx, *id)
		if e != nil {
			return e
		}
		return output(out, v)
	case "plan":
		id := f.String("folder", "", "source folder id")
		kind := f.String("type", "", "movie or tv")
		tid := f.Int("tmdb", 0, "TMDB id (compatibility shortcut)")
		metadataID := f.String("id", "", "metadata provider ID")
		source := f.String("source", "tmdb", "metadata provider")
		driveName := f.String("drive", "115", "drive provider")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if *id == "" || *id == "0" {
			return errors.New("select one work folder, not whole drive")
		}
		m, ok := metas[*source]
		if !ok {
			return errors.New("unknown metadata provider")
		}
		d, ok := drives[*driveName]
		if !ok {
			return errors.New("unknown drive provider")
		}
		if *metadataID == "" && *tid > 0 && *source == "tmdb" {
			*metadataID = strconv.Itoa(*tid)
		}
		if *metadataID == "" {
			return errors.New("metadata id required")
		}
		w, e := m.Details(ctx, *kind, *metadataID)
		if e != nil {
			return e
		}
		v, e := library.Scan(ctx, d, *id)
		if e != nil {
			return e
		}
		p, e := library.PlanWork(w, *id, v)
		if e != nil {
			return e
		}
		p.Drive = *driveName
		return output(out, p)
	case "share-list", "share-plan":
		shareFile := f.String("share-file", "", "authorized share JSON file")
		folder := f.String("folder", "0", "selected share folder id")
		driveName := f.String("drive", "115", "drive provider")
		source := f.String("source", "tmdb", "metadata provider")
		workID := f.String("id", "", "metadata id")
		kind := f.String("type", "", "movie or tv")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		ref, e := readShare(*shareFile)
		if e != nil {
			return e
		}
		d, ok := drives[*driveName]
		if !ok {
			return errors.New("unknown drive provider")
		}
		sp, ok := d.(drive.ShareProvider)
		if !ok {
			return errors.New("drive has no share capability")
		}
		if args[0] == "share-list" {
			v, e := sp.ListShare(ctx, ref, *folder)
			if e != nil {
				return e
			}
			return output(out, v)
		}
		m, ok := metas[*source]
		if !ok {
			return errors.New("unknown metadata provider")
		}
		w, e := m.Details(ctx, *kind, *workID)
		if e != nil {
			return e
		}
		files, e := library.ScanShare(ctx, sp, ref, *folder)
		if e != nil {
			return e
		}
		p, e := library.PlanShare(w, *folder, files)
		if e != nil {
			return e
		}
		p.Drive = *driveName
		return output(out, p)
	case "receive":
		shareFile := f.String("share-file", "", "authorized share JSON file")
		path := f.String("plan", "", "share plan JSON file")
		confirm := f.Bool("confirm", false, "confirm share receive")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if !*confirm || *path == "" {
			return errors.New("plan and explicit --confirm required")
		}
		ref, e := readShare(*shareFile)
		if e != nil {
			return e
		}
		b, e := os.ReadFile(*path)
		if e != nil {
			return e
		}
		var p library.Plan
		if e = json.Unmarshal(b, &p); e != nil {
			return e
		}
		d, ok := drives[p.Drive]
		if !ok {
			return errors.New("unknown drive provider")
		}
		sp, ok := d.(drive.ShareProvider)
		if !ok {
			return errors.New("drive has no share capability")
		}
		root := os.Getenv("STRM_GO_" + strings.ToUpper(p.Drive) + "_ROOT_" + strings.ToUpper(p.Category))
		result, e := library.Receive(ctx, d, sp, ref, p, root)
		if e != nil {
			return e
		}
		return output(out, result)
	case "apply":
		path := f.String("plan", "", "plan JSON file")
		confirm := f.Bool("confirm", false, "confirm cloud moves")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if !*confirm || *path == "" {
			return errors.New("plan and explicit --confirm required")
		}
		b, e := os.ReadFile(*path)
		if e != nil {
			return e
		}
		var p library.Plan
		if e = json.Unmarshal(b, &p); e != nil {
			return e
		}
		d, ok := drives[p.Drive]
		if !ok {
			return errors.New("unknown plan drive provider; regenerate plan")
		}
		root := os.Getenv("STRM_GO_" + strings.ToUpper(p.Drive) + "_ROOT_" + strings.ToUpper(p.Category))
		if e = library.Apply(ctx, d, p, root); e != nil {
			return e
		}
		return output(out, map[string]any{"status": "moved and verified", "count": len(p.Items)})
	case "sync":
		path := f.String("plan", "", "plan JSON file")
		dir := f.String("output", "", "STRM output directory")
		base := f.String("base", "", "reachable playback URL")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if *path == "" || *dir == "" || *base == "" {
			return errors.New("plan, output and base required")
		}
		b, e := os.ReadFile(*path)
		if e != nil {
			return e
		}
		var p library.Plan
		if e = json.Unmarshal(b, &p); e != nil {
			return e
		}
		if _, ok := drives[p.Drive]; !ok {
			return errors.New("unknown plan drive provider; regenerate plan")
		}
		if e = library.WriteSTRM(*dir, p, *base, secret, p.Drive); e != nil {
			return e
		}
		if p.Work.Poster != "" {
			m, ok := metas[p.Work.Source]
			if !ok {
				return errors.New("unknown metadata provider")
			}
			poster, e := m.PosterImage(ctx, p.Work.Poster)
			if e != nil {
				return fmt.Errorf("STRM/NFO written; poster failed: %w", e)
			}
			if e = library.WritePoster(*dir, p, poster); e != nil {
				return e
			}
		}
		return output(out, map[string]any{"status": "synced", "count": len(p.Items)})
	case "serve":
		listen := f.String("listen", "127.0.0.1:8091", "bind address")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if len(secret) < 32 || p115.Token == "" {
			return errors.New("STRM_GO_115_TOKEN and STRM_GO_PLAY_SECRET (32+ characters) required")
		}
		s := &http.Server{Addr: *listen, Handler: library.Handler(drives, secret), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
		return s.ListenAndServe()
	case "refresh":
		base := f.String("url", "", "Emby/Jellyfin server base URL")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		token := os.Getenv("MEDIA_SERVER_TOKEN")
		if token == "" || !strings.HasPrefix(*base, "http") {
			return errors.New("server URL and MEDIA_SERVER_TOKEN required")
		}
		r, e := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(*base, "/")+"/Library/Refresh", nil)
		if e != nil {
			return e
		}
		r.Header.Set("X-Emby-Token", token)
		c := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, e := c.Do(r)
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("media refresh HTTP %d", resp.StatusCode)
		}
		return output(out, map[string]string{"status": "refresh requested"})
	default:
		return fmt.Errorf("unknown command %q; use --help", args[0])
	}
}
func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func readShare(path string) (drive.ShareRef, error) {
	var ref drive.ShareRef
	if path == "" {
		return ref, errors.New("share-file required")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return ref, e
	}
	if e = json.Unmarshal(b, &ref); e != nil {
		return ref, errors.New("invalid share reference JSON")
	}
	if ref.URL == "" {
		return ref, errors.New("share URL required")
	}
	return ref, nil
}
