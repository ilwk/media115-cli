package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"media115-cli/internal/drive"
	"media115-cli/internal/library"
	"media115-cli/internal/tmdb"
	"net/http"
	"os"
	"strings"
	"time"
)

const usage = `media115 <command>
  identify --query NAME                       search TMDB
  list --folder ID                            list authorized 115 directory
  plan --folder ID --type movie|tv --tmdb ID  read-only library plan
  apply --plan FILE --confirm                 organize authorized source files
  sync --plan FILE --output DIR --base URL    create STRM and NFO from plan
  serve --listen 127.0.0.1:8091               authenticated playback redirect
  refresh --url URL                           request Emby/Jellyfin library refresh
Environment: MEDIA115_TOKEN, TMDB_TOKEN, MEDIA115_PLAY_SECRET, MEDIA_SERVER_TOKEN
Category roots: MEDIA115_ROOT_MOVIES, MEDIA115_ROOT_TV, MEDIA115_ROOT_ANIME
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
	d := drive.New115(os.Getenv("MEDIA115_TOKEN"))
	m := tmdb.New(os.Getenv("TMDB_TOKEN"))
	secret := os.Getenv("MEDIA115_PLAY_SECRET")
	switch args[0] {
	case "identify":
		q := f.String("query", "", "title")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if strings.TrimSpace(*q) == "" {
			return errors.New("query required")
		}
		v, e := m.Search(ctx, *q)
		if e != nil {
			return e
		}
		return output(out, v)
	case "list":
		id := f.String("folder", "", "folder id")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if *id == "" {
			return errors.New("folder required")
		}
		v, e := d.List(ctx, *id)
		if e != nil {
			return e
		}
		return output(out, v)
	case "plan":
		id := f.String("folder", "", "source folder id")
		kind := f.String("type", "", "movie or tv")
		tid := f.Int("tmdb", 0, "TMDB id")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if *id == "" || *id == "0" {
			return errors.New("select one work folder, not whole drive")
		}
		w, e := m.Details(ctx, *kind, *tid)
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
		return output(out, p)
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
		root := os.Getenv("MEDIA115_ROOT_" + strings.ToUpper(p.Category))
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
		if e = library.WriteSTRM(*dir, p, *base, secret, "115"); e != nil {
			return e
		}
		if p.Work.Poster != "" {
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
		if len(secret) < 32 || d.Token == "" {
			return errors.New("MEDIA115_TOKEN and MEDIA115_PLAY_SECRET (32+ characters) required")
		}
		s := &http.Server{Addr: *listen, Handler: library.Handler(map[string]drive.Provider{"115": d}, secret), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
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
