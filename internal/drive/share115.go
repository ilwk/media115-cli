package drive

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
	"strings"
)

var shareToken = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
var numericID = regexp.MustCompile(`^[0-9]+$`)

func parseShare(ref ShareRef) (string, string, error) {
	u, e := url.Parse(ref.URL)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", "", errors.New("expected an HTTPS 115 share link")
	}
	host := strings.ToLower(u.Hostname())
	if host != "115.com" && host != "www.115.com" && host != "115cdn.com" && host != "www.115cdn.com" {
		return "", "", errors.New("unsupported share link host")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || parts[0] != "s" {
		return "", "", errors.New("expected a 115 /s/ link")
	}
	id := strings.SplitN(parts[1], "-", 2)
	pass := ref.Password
	if pass == "" {
		pass = u.Query().Get("password")
	}
	if pass == "" && len(id) == 2 {
		pass = id[1]
	}
	if !shareToken.MatchString(id[0]) || (pass != "" && !shareToken.MatchString(pass)) {
		return "", "", errors.New("invalid share code or password")
	}
	return id[0], pass, nil
}

type shareResponse struct {
	State bool            `json:"state"`
	Errno int             `json:"errno"`
	Data  json.RawMessage `json:"data"`
}

func (p *Open115) shareCall(ctx context.Context, method, path string, v url.Values) (shareResponse, error) {
	var out shareResponse
	if p.ShareCookie == "" {
		return out, errors.New("STRM_GO_115_COOKIE is required for the 115 share adapter")
	}
	if e := p.wait(ctx); e != nil {
		return out, e
	}
	endpoint := p.ShareBase + path
	var body io.Reader
	if method == http.MethodGet {
		endpoint += "?" + v.Encode()
	} else {
		body = strings.NewReader(v.Encode())
	}
	r, e := http.NewRequestWithContext(ctx, method, endpoint, body)
	if e != nil {
		return out, errors.New("invalid 115 share request")
	}
	r.Header.Set("Cookie", p.ShareCookie)
	r.Header.Set("Referer", "https://115.com/")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("User-Agent", "strm-go/0.1")
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, e := p.Client.Do(r)
	if e != nil {
		return out, errors.New("115 share request failed; check connection")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("115 share HTTP %d", resp.StatusCode)
	}
	if e = json.NewDecoder(io.LimitReader(resp.Body, 24<<20)).Decode(&out); e != nil {
		return out, errors.New("invalid 115 share response")
	}
	if !out.State || out.Errno != 0 {
		return out, fmt.Errorf("115 share rejected request (code %d)", out.Errno)
	}
	return out, nil
}

// flexible ID decodes decimal strings and JSON numbers without float conversion.
type flex string

func (f *flex) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if e := json.Unmarshal(b, &s); e != nil {
			return e
		}
		*f = flex(s)
		return nil
	}
	*f = flex(string(b))
	return nil
}
func (p *Open115) ListShare(ctx context.Context, ref ShareRef, folder string) ([]Entry, error) {
	code, pass, e := parseShare(ref)
	if e != nil {
		return nil, e
	}
	if !numericID.MatchString(folder) {
		return nil, errors.New("invalid share folder id")
	}
	out := []Entry{}
	seen := map[string]bool{}
	for offset := 0; ; {
		r, e := p.shareCall(ctx, http.MethodGet, "/share/snap", url.Values{"share_code": {code}, "receive_code": {pass}, "cid": {folder}, "limit": {"100"}, "offset": {strconv.Itoa(offset)}})
		if e != nil {
			return nil, e
		}
		var page struct {
			Count *int `json:"count"`
			List  []struct {
				Fid  flex   `json:"fid"`
				Cid  flex   `json:"cid"`
				Name string `json:"n"`
				SHA  string `json:"sha"`
				SHA1 string `json:"sha1"`
				Size flex   `json:"s"`
			} `json:"list"`
		}
		if e = json.Unmarshal(r.Data, &page); e != nil || page.Count == nil || *page.Count < 0 || page.List == nil {
			return nil, errors.New("unrecognized 115 share listing")
		}
		for _, x := range page.List {
			dir := x.Fid == ""
			id := string(x.Fid)
			if dir {
				id = string(x.Cid)
			}
			if !numericID.MatchString(id) || id == "0" || seen[id] || x.Name == "" {
				return nil, errors.New("invalid or duplicate share entry")
			}
			seen[id] = true
			sha := x.SHA
			if sha == "" {
				sha = x.SHA1
			}
			size, _ := strconv.ParseInt(string(x.Size), 10, 64)
			out = append(out, Entry{ID: id, ParentID: folder, Name: x.Name, Directory: dir, Size: size, SHA1: strings.ToLower(sha)})
		}
		offset += len(page.List)
		if offset >= *page.Count {
			return out, nil
		}
		if len(page.List) == 0 {
			return nil, errors.New("incomplete share pagination")
		}
	}
}
func (p *Open115) ReceiveShare(ctx context.Context, ref ShareRef, ids []string, dest string) error {
	code, pass, e := parseShare(ref)
	if e != nil {
		return e
	}
	if len(ids) == 0 || !numericID.MatchString(dest) || dest == "0" {
		return errors.New("explicit share files and destination required")
	}
	for _, id := range ids {
		if !numericID.MatchString(id) || id == "0" {
			return errors.New("invalid share file id")
		}
	}
	for len(ids) > 0 {
		n := min(50, len(ids))
		_, e = p.shareCall(ctx, http.MethodPost, "/share/receive", url.Values{"share_code": {code}, "receive_code": {pass}, "file_id": {strings.Join(ids[:n], ",")}, "cid": {dest}})
		if e != nil {
			return e
		}
		ids = ids[n:]
	}
	return nil
}

var _ ShareProvider = (*Open115)(nil)
