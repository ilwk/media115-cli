package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type PanSou struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func NewPanSou(base, token string) *PanSou {
	return &PanSou{base, token, &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (p *PanSou) Search(ctx context.Context, q Query) ([]Candidate, error) {
	u, e := url.Parse(p.Base)
	if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("PANSOU_URL must point to your configured instance")
	}
	if strings.TrimSpace(q.Keyword) == "" {
		return nil, errors.New("keyword required")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/api") {
		u.Path += "/api"
	}
	u.Path += "/search"
	body, _ := json.Marshal(map[string]string{"kw": q.Keyword, "src": "all", "res": "merge"})
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	if p.Token != "" {
		req.Header.Set("Authorization", "Bearer "+p.Token)
	}
	r, e := p.HTTP.Do(req)
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("PanSou HTTP %d", r.StatusCode)
	}
	type link struct {
		URL      string `json:"url"`
		Password string `json:"password"`
		Note     string `json:"note"`
		Source   string `json:"source"`
	}
	var value struct {
		Code int `json:"code"`
		Data struct {
			Merged map[string][]link `json:"merged_by_type"`
		} `json:"data"`
	}
	if e = json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&value); e != nil {
		return nil, e
	}
	if value.Code != 0 && value.Code != 200 {
		return nil, fmt.Errorf("PanSou rejected request (%d)", value.Code)
	}
	out := []Candidate{}
	seen := map[string]bool{}
	for provider, links := range value.Data.Merged {
		if q.Provider != "" && provider != q.Provider {
			continue
		}
		for _, l := range links {
			ref, e := url.Parse(l.URL)
			if e != nil || ref.Host == "" || (ref.Scheme != "https" && ref.Scheme != "http") || ref.User != nil || seen[l.URL] {
				continue
			}
			seen[l.URL] = true
			out = append(out, Candidate{Provider: provider, URL: l.URL, Password: l.Password, Note: l.Note, Source: l.Source})
		}
	}
	return out, nil
}

var _ Provider = (*PanSou)(nil)
