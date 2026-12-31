package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/library"
	"github.com/ilwk/strm-go/internal/metadata"
	"github.com/ilwk/strm-go/internal/search"
	"github.com/ilwk/strm-go/internal/tmdb"
)

const defaultListen = "127.0.0.1:8091"

const usage = `strm <command>

  search TITLE              find authorized resource candidates
  import [options]          preview or apply an import
  sync PLAN                 generate STRM/NFO and refresh media server
  serve                     run the playback redirect service

Use strm <command> --help for options.
Use strm help --all for advanced commands.
`

const advancedUsage = `strm <command>
  search TITLE                              query configured authorized index
  import --work tv:ID FOLDER_ID             preview owned import
  import --work tv:ID --share-file FILE FOLDER_ID  preview share import
  import --confirm [--share-file FILE] PLAN  execute reviewed import
  identify TITLE                             search metadata
  list --folder ID                            list authorized 115 directory
  plan --folder ID --type movie|tv --source tmdb --id ID  read-only library plan
  share-list --share-file FILE --folder ID   inspect authorized share
  share-plan --share-file FILE --folder ID --type movie|tv --id ID
  receive --share-file FILE --plan FILE --confirm   receive into final category
  apply --plan FILE --confirm                 organize authorized source files
  sync [--output DIR] [--base URL] PLAN      create STRM/NFO; optional media refresh
  serve [--listen ADDRESS]                   authenticated playback redirect
  refresh --url URL                           request Emby/Jellyfin library refresh
Local library: STRM_GO_115_TOKEN, TMDB_TOKEN, STRM_GO_PLAY_SECRET, STRM_GO_LIBRARY_DIR
Cloud organization: STRM_GO_115_ROOT (overrides: STRM_GO_115_ROOT_MOVIES, STRM_GO_115_ROOT_TV, STRM_GO_115_ROOT_ANIME)
Optional: STRM_GO_115_COOKIE, STRM_GO_PLAY_URL, PANSOU_URL, PANSOU_TOKEN, MEDIA_SERVER_URL, MEDIA_SERVER_TOKEN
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
	p115 := drive.New115(os.Getenv("STRM_GO_115_TOKEN"))
	p115.ShareCookie = os.Getenv("STRM_GO_115_COOKIE")
	drives := map[string]drive.Provider{"115": p115}
	metas := map[string]metadata.Provider{"tmdb": tmdb.New(os.Getenv("TMDB_TOKEN"))}
	searches := map[string]search.Provider{"pansou": search.NewPanSou(os.Getenv("PANSOU_URL"), os.Getenv("PANSOU_TOKEN"))}
	return runWithProviders(ctx, args, out, drives, metas, searches)
}

func runWithProviders(ctx context.Context, args []string, out io.Writer, drives map[string]drive.Provider, metas map[string]metadata.Provider, searches map[string]search.Provider) error {
	if len(args) == 0 || args[0] == "--help" {
		fmt.Fprint(out, usage)
		return nil
	}
	if args[0] == "help" {
		if len(args) == 2 && args[1] == "--all" {
			fmt.Fprint(out, advancedUsage)
			return nil
		}
		if len(args) == 2 {
			return runWithProviders(ctx, []string{args[1], "--help"}, out, drives, metas, searches)
		}
		fmt.Fprint(out, usage)
		return nil
	}
	f := flags(args[0])
	secret := os.Getenv("STRM_GO_PLAY_SECRET")
	switch args[0] {
	case "import":
		return runImport(ctx, f, args[1:], out, drives, metas)
	case "search":
		q := f.String("query", "", "keyword")
		provider := f.String("provider", "115", "drive kind")
		source := f.String("source", "pansou", "search provider")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		title, e := positional(f, *q, "title")
		if e != nil {
			return e
		}
		s, ok := searches[*source]
		if !ok {
			return errors.New("unknown search provider")
		}
		result, e := s.Search(ctx, search.Query{Keyword: title, Provider: *provider})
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
		title, e := positional(f, *q, "title")
		if e != nil {
			return e
		}
		m, ok := metas[*source]
		if !ok {
			return errors.New("unknown metadata provider")
		}
		v, e := m.Search(ctx, title)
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
		if *metadataID == "" && *tid > 0 && *source == "tmdb" {
			*metadataID = strconv.Itoa(*tid)
		}
		p, e := previewImport(ctx, drives, metas, *driveName, *source, *id, *kind, *metadataID, "")
		if e != nil {
			return e
		}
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
		if *shareFile == "" {
			return errors.New("share-file required")
		}
		if args[0] == "share-plan" {
			p, e := previewImport(ctx, drives, metas, *driveName, *source, *folder, *kind, *workID, *shareFile)
			if e != nil {
				return e
			}
			return output(out, p)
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
		v, e := sp.ListShare(ctx, ref, *folder)
		if e != nil {
			return e
		}
		return output(out, v)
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
		p, e := readPlan(*path)
		if e != nil {
			return e
		}
		if p.SourceKind != "share" {
			return errors.New("a share plan is required")
		}
		result, e := executeImport(ctx, drives, p, *shareFile)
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
		p, e := readPlan(*path)
		if e != nil {
			return e
		}
		if p.SourceKind == "share" || p.SourceKind == "received" {
			return errors.New("use receive for a share; received files are already organized")
		}
		if _, e = executeImport(ctx, drives, p, ""); e != nil {
			return e
		}
		return output(out, map[string]any{"status": "moved and verified", "count": len(p.Items)})
	case "sync":
		return runSync(ctx, f, args[1:], out, drives, metas, secret)
	case "serve":
		listen := f.String("listen", defaultListen, "bind address")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if len(secret) < 32 || os.Getenv("STRM_GO_115_TOKEN") == "" {
			return errors.New("STRM_GO_115_TOKEN and STRM_GO_PLAY_SECRET (32+ characters) required")
		}
		s := &http.Server{Addr: *listen, Handler: library.Handler(drives, secret), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
		return s.ListenAndServe()
	case "refresh":
		base := f.String("url", os.Getenv("MEDIA_SERVER_URL"), "Emby/Jellyfin server base URL")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if e := refreshMedia(ctx, *base, os.Getenv("MEDIA_SERVER_TOKEN")); e != nil {
			return e
		}
		return output(out, map[string]string{"status": "refresh requested"})
	default:
		return fmt.Errorf("unknown command %q; use --help", args[0])
	}
}
func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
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
