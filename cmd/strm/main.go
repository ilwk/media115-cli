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
	"time"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/library"
	"github.com/ilwk/strm-go/internal/metadata"
	"github.com/ilwk/strm-go/internal/search"
	"github.com/ilwk/strm-go/internal/tmdb"
)

const defaultListen = "127.0.0.1:8091"
const driveKind = "115"
const metadataKind = "tmdb"

const usage = `strm <command>

  search [--provider KIND] TITLE        find resource candidates
  identify TITLE                        identify a work
  list [--share-file FILE] FOLDER_ID     inspect an owned or share folder
  import --work movie:ID|tv:ID [--share-file FILE] FOLDER_ID
  import --confirm [--share-file FILE] PLAN
  sync [--output DIR] [--base URL] [--no-refresh] PLAN
  serve [--listen ADDRESS]               run playback redirect service
  refresh [--url URL]                    refresh media library

Use strm <command> --help for options. Flags precede positional arguments.
`

type cli struct {
	drive    drive.Provider
	metadata metadata.Provider
	search   search.Provider
}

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
	c := cli{drive: p115, metadata: tmdb.New(os.Getenv("TMDB_TOKEN")), search: search.NewPanSou(os.Getenv("PANSOU_URL"), os.Getenv("PANSOU_TOKEN"))}
	return c.run(ctx, args, out)
}

func (c cli) run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || len(args) == 1 && args[0] == "--help" {
		fmt.Fprint(out, usage)
		return nil
	}
	f := flags(args[0])
	syntax := map[string]string{
		"search":   "[--provider KIND] TITLE",
		"identify": "TITLE",
		"list":     "[--share-file FILE] FOLDER_ID",
		"sync":     "[--output DIR] [--base URL] [--no-refresh] PLAN",
		"serve":    "[--listen ADDRESS]",
		"refresh":  "[--url URL]",
	}
	f.Usage = func() {
		fmt.Fprintf(f.Output(), "Usage: strm %s %s\n", f.Name(), syntax[f.Name()])
		f.PrintDefaults()
	}
	switch args[0] {
	case "import":
		return c.runImport(ctx, f, args[1:], out)
	case "search":
		provider := f.String("provider", "115", "drive kind")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		title, e := positional(f, "title")
		if e != nil {
			return e
		}
		result, e := c.search.Search(ctx, search.Query{Keyword: title, Provider: *provider})
		if e != nil {
			return e
		}
		return output(out, result)
	case "identify":
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		title, e := positional(f, "title")
		if e != nil {
			return e
		}
		result, e := c.metadata.Search(ctx, title)
		if e != nil {
			return e
		}
		return output(out, result)
	case "list":
		share := f.String("share-file", "", "authorized share JSON file")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		id, e := positional(f, "folder ID")
		if e != nil {
			return e
		}
		list, e := c.folderList(*share)
		if e != nil {
			return e
		}
		result, e := list(ctx, id)
		if e != nil {
			return e
		}
		return output(out, result)
	case "sync":
		return c.runSync(ctx, f, args[1:], out)
	case "serve":
		listen := f.String("listen", defaultListen, "bind address")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if e := noPositionals(f); e != nil {
			return e
		}
		secret := os.Getenv("STRM_GO_PLAY_SECRET")
		if len(secret) < 32 || os.Getenv("STRM_GO_115_TOKEN") == "" {
			return errors.New("STRM_GO_115_TOKEN and STRM_GO_PLAY_SECRET (32+ characters) required")
		}
		s := &http.Server{Addr: *listen, Handler: library.Handler(map[string]drive.Provider{driveKind: c.drive}, secret), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
		return s.ListenAndServe()
	case "refresh":
		base := f.String("url", os.Getenv("MEDIA_SERVER_URL"), "Emby/Jellyfin server base URL")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if e := noPositionals(f); e != nil {
			return e
		}
		token := os.Getenv("MEDIA_SERVER_TOKEN")
		endpoint, e := serverRefreshURL(*base, token)
		if e != nil {
			return e
		}
		if e = refreshMedia(ctx, endpoint, token); e != nil {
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
