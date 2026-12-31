package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

type Work struct {
	ID       int    `json:"id"`
	Type     string `json:"media_type"`
	Title    string `json:"title"`
	Name     string `json:"name"`
	Release  string `json:"release_date"`
	FirstAir string `json:"first_air_date"`
	Genres   []int  `json:"genre_ids"`
	Overview string `json:"overview,omitempty"`
	Poster   string `json:"poster_path,omitempty"`
}

func (w Work) Display() string {
	if w.Type == "tv" {
		return w.Name
	}
	return w.Title
}
func (w Work) Year() string {
	d := w.Release
	if w.Type == "tv" {
		d = w.FirstAir
	}
	if len(d) >= 4 {
		return d[:4]
	}
	return ""
}
func (w Work) Category() string {
	for _, g := range w.Genres {
		if g == 16 {
			return "Anime"
		}
	}
	if w.Type == "tv" {
		return "TV"
	}
	return "Movies"
}

type Client struct {
	Token string
	Base  string
	HTTP  *http.Client
}

func New(token string) *Client {
	return &Client{token, "https://api.themoviedb.org/3", &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if c.Token == "" {
		return errors.New("TMDB_TOKEN is required")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path+"?"+q.Encode(), nil)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	r, e := c.HTTP.Do(req)
	if e != nil {
		return e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("TMDB HTTP %d", r.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(out)
}
func (c *Client) Search(ctx context.Context, name string) ([]Work, error) {
	var r struct {
		Results []Work `json:"results"`
	}
	e := c.get(ctx, "/search/multi", url.Values{"query": {name}, "language": {"zh-CN"}, "include_adult": {"false"}}, &r)
	if e != nil {
		return nil, e
	}
	out := []Work{}
	for _, w := range r.Results {
		if w.Type == "movie" || w.Type == "tv" {
			out = append(out, w)
		}
	}
	return out, nil
}
func (c *Client) Details(ctx context.Context, kind string, id int) (Work, error) {
	var w Work
	if kind != "movie" && kind != "tv" {
		return w, errors.New("type must be movie or tv")
	}
	if id <= 0 {
		return w, errors.New("invalid TMDB id")
	}
	var r struct {
		Work
		GenreDetails []struct {
			ID int `json:"id"`
		} `json:"genres"`
	}
	e := c.get(ctx, "/"+kind+"/"+strconv.Itoa(id), url.Values{"language": {"zh-CN"}}, &r)
	if e != nil {
		return w, e
	}
	w = r.Work
	w.Type = kind
	for _, g := range r.GenreDetails {
		w.Genres = append(w.Genres, g.ID)
	}
	return w, nil
}

var posterPath = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.jpg$`)

// PosterImage fetches only the selected work's TMDB poster, not video/audio.
func (c *Client) PosterImage(ctx context.Context, path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	if !posterPath.MatchString(path) {
		return nil, errors.New("invalid TMDB poster path")
	}
	r, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://image.tmdb.org/t/p/w500"+path, nil)
	if e != nil {
		return nil, e
	}
	res, e := c.HTTP.Do(r)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("TMDB poster HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if e != nil {
		return nil, e
	}
	if len(b) > 8<<20 || http.DetectContentType(b) != "image/jpeg" {
		return nil, errors.New("invalid poster image")
	}
	return b, nil
}
