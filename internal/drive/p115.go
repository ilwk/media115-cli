package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Open115 uses the 115 Open API and a locally supplied bearer token. It never logs credentials.
type Open115 struct {
	Token       string
	ShareCookie string
	ShareBase   string
	Base        string
	Client      *http.Client
	mu          sync.Mutex
	next        time.Time
}

func New115(token string) *Open115 {
	return &Open115{Token: token, Base: "https://proapi.115.com", ShareBase: "https://webapi.115.com", Client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type response struct {
	State bool            `json:"state"`
	Code  int64           `json:"code"`
	Data  json.RawMessage `json:"data"`
	Count int64           `json:"count"`
}

func (p *Open115) call(ctx context.Context, method, path string, form url.Values, ua string) (response, error) {
	var ret response
	if p.Token == "" {
		return ret, errors.New("STRM_GO_115_TOKEN is required")
	}
	// Serialize starts to two requests/second; do not retry writes automatically.
	if e := p.wait(ctx); e != nil {
		return ret, e
	}
	endpoint := p.Base + path
	var body io.Reader
	if method == http.MethodGet {
		endpoint += "?" + form.Encode()
	} else {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return ret, err
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := p.Client.Do(req)
	if err != nil {
		return ret, errors.New("115 HTTP request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ret, fmt.Errorf("115 HTTP %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&ret); err != nil {
		return ret, err
	}
	if !ret.State {
		return ret, fmt.Errorf("115 API rejected request (code %d)", ret.Code)
	}
	return ret, nil
}
func (p *Open115) List(ctx context.Context, id string) ([]Entry, error) {
	out := []Entry{}
	seen := map[string]bool{}
	for offset := 0; ; {
		r, e := p.call(ctx, http.MethodGet, "/open/ufile/files", url.Values{"cid": {id}, "limit": {"500"}, "offset": {strconv.Itoa(offset)}, "cur": {"1"}, "show_dir": {"1"}, "stdir": {"1"}}, "")
		if e != nil {
			return nil, e
		}
		var rows []struct {
			ID       string `json:"fid"`
			Name     string `json:"fn"`
			Parent   string `json:"pid"`
			Category string `json:"fc"`
			Pick     string `json:"pc"`
			Size     int64  `json:"fs"`
			SHA1     string `json:"sha1"`
		}
		if e = json.Unmarshal(r.Data, &rows); e != nil {
			return nil, e
		}
		for _, v := range rows {
			if v.ID == "" || seen[v.ID] {
				return nil, errors.New("invalid or repeated directory entry")
			}
			seen[v.ID] = true
			out = append(out, Entry{ID: v.ID, Name: v.Name, ParentID: v.Parent, Directory: v.Category == "0", PlayID: v.Pick, Size: v.Size, SHA1: v.SHA1})
		}
		offset += len(rows)
		if len(rows) == 0 || int64(offset) >= r.Count {
			return out, nil
		}
	}
}
func (p *Open115) MakeDir(ctx context.Context, parent, name string) (string, error) {
	r, e := p.call(ctx, http.MethodPost, "/open/folder/add", url.Values{"pid": {parent}, "file_name": {name}}, "")
	if e != nil {
		return "", e
	}
	var data struct {
		ID string `json:"file_id"`
	}
	e = json.Unmarshal(r.Data, &data)
	if e == nil && data.ID == "" {
		e = errors.New("115 did not return directory ID")
	}
	return data.ID, e
}
func (p *Open115) Move(ctx context.Context, ids []string, to string) error {
	for len(ids) > 0 {
		n := min(50, len(ids))
		_, e := p.call(ctx, http.MethodPost, "/open/ufile/move", url.Values{"file_ids": {strings.Join(ids[:n], ",")}, "to_cid": {to}}, "")
		if e != nil {
			return e
		}
		ids = ids[n:]
	}
	return nil
}
func (p *Open115) Rename(ctx context.Context, id, name string) error {
	_, e := p.call(ctx, http.MethodPost, "/open/ufile/update", url.Values{"file_id": {id}, "file_name": {name}}, "")
	return e
}
func (p *Open115) Resolve(ctx context.Context, pick, ua string) (string, error) {
	r, e := p.call(ctx, http.MethodPost, "/open/ufile/downurl", url.Values{"pick_code": {pick}}, ua)
	if e != nil {
		return "", e
	}
	var rows map[string]struct {
		Pick string `json:"pick_code"`
		URL  struct {
			Text string `json:"url"`
		} `json:"url"`
	}
	if e = json.Unmarshal(r.Data, &rows); e != nil {
		return "", e
	}
	for _, v := range rows {
		if v.Pick != pick {
			continue
		}
		u, e := url.Parse(v.URL.Text)
		if e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
			return u.String(), nil
		}
	}
	return "", errors.New("no matching HTTPS playback URL")
}

func (p *Open115) wait(ctx context.Context) error {
	p.mu.Lock()
	wait := time.Until(p.next)
	if wait < 0 {
		wait = 0
	}
	p.next = time.Now().Add(wait + 500*time.Millisecond)
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}
