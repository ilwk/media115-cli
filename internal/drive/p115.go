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

// Cookie115 uses the user's own App session for all 115 operations.
// Requests are paced, never automatically reissued after a write failure,
// and credentials are never sent in a URL or to a redirect target.
type Cookie115 struct {
	Cookie       string
	WebBase      string
	DownloadBase string
	Client       *http.Client
	mu           sync.Mutex
	next         time.Time
}

func New115(cookie string) *Cookie115 {
	return &Cookie115{Cookie: strings.TrimSpace(cookie), WebBase: "https://webapi.115.com", DownloadBase: "https://proapi.115.com", Client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type response115 struct {
	State  bool            `json:"state"`
	Errno  flex            `json:"errno"`
	Code   flex            `json:"code"`
	Data   json.RawMessage `json:"data"`
	Count  flex            `json:"count"`
	CID    flex            `json:"cid"`
	FileID flex            `json:"file_id"`
}

func (p *Cookie115) call(ctx context.Context, method, base, path string, form url.Values, ua string) (response115, error) {
	var out response115
	if p.Cookie == "" {
		return out, errors.New("STRM_GO_115_COOKIE is required")
	}
	if err := p.wait(ctx); err != nil {
		return out, err
	}
	endpoint := base + path
	var body io.Reader
	if method == http.MethodGet {
		endpoint += "?" + form.Encode()
	} else {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return out, errors.New("invalid 115 request")
	}
	req.Header.Set("Cookie", p.Cookie)
	req.Header.Set("Referer", "https://115.com/")
	req.Header.Set("Accept", "application/json")
	if ua == "" {
		ua = "strm-go/0.1"
	}
	req.Header.Set("User-Agent", ua)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return out, errors.New("115 HTTP request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("115 HTTP %d; check session or retry later", resp.StatusCode)
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out); err != nil {
		return out, errors.New("invalid 115 response")
	}
	if !out.State || out.Errno != "" && out.Errno != "0" {
		code := out.Errno
		if code == "" {
			code = out.Code
		}
		if !numericID.MatchString(string(code)) {
			code = "unknown"
		}
		return out, fmt.Errorf("115 API rejected request (code %s); check session or retry later", code)
	}
	return out, nil
}

// The cookie API uses fid for files, cid for directories; IDs can exceed
// JavaScript-safe integer range. A mismatched echoed cid means the server
// returned another folder (e.g. root after deletion), not the requested one.
func (p *Cookie115) List(ctx context.Context, id string) ([]Entry, error) {
	if !numericID.MatchString(id) {
		return nil, errors.New("invalid folder ID")
	}
	out := []Entry{}
	seen := map[string]bool{}
	expectedTotal := -1
	for offset := 0; ; {
		r, e := p.call(ctx, http.MethodGet, p.WebBase, "/files", url.Values{"cid": {id}, "aid": {"1"}, "limit": {"1000"}, "offset": {strconv.Itoa(offset)}, "show_dir": {"1"}, "cur": {"1"}, "format": {"json"}, "o": {"file_name"}, "asc": {"1"}}, "")
		if e != nil {
			return nil, e
		}
		if string(r.CID) != id && (id != "0" || r.CID != "") {
			return nil, errors.New("115 returned a different directory; refusing fallback")
		}
		total, e := strconv.Atoi(string(r.Count))
		if e != nil || total < 0 || (expectedTotal >= 0 && total != expectedTotal) {
			return nil, errors.New("invalid 115 directory count")
		}
		expectedTotal = total
		var rows []struct {
			FID  flex   `json:"fid"`
			CID  flex   `json:"cid"`
			Name string `json:"n"`
			Pick string `json:"pc"`
			SHA  string `json:"sha"`
			Size flex   `json:"s"`
		}
		if e = json.Unmarshal(r.Data, &rows); e != nil {
			return nil, errors.New("invalid 115 directory listing")
		}
		for _, v := range rows {
			dir := v.FID == ""
			key := string(v.FID)
			if dir {
				key = string(v.CID)
			}
			if !numericID.MatchString(key) || key == "0" || seen[key] || v.Name == "" {
				return nil, errors.New("invalid or repeated directory entry")
			}
			if !dir && v.CID != "" && string(v.CID) != id {
				return nil, errors.New("115 listing contains a file outside requested directory")
			}
			seen[key] = true
			size, _ := strconv.ParseInt(string(v.Size), 10, 64)
			out = append(out, Entry{ID: key, Name: v.Name, ParentID: id, Directory: dir, PlayID: v.Pick, Size: size, SHA1: strings.ToLower(v.SHA)})
		}
		offset += len(rows)
		if offset > total {
			return nil, errors.New("inconsistent 115 directory count")
		}
		if offset == total {
			return out, nil
		}
		if len(rows) == 0 {
			return nil, errors.New("incomplete 115 directory pagination")
		}
	}
}

func (p *Cookie115) MakeDir(ctx context.Context, parent, name string) (string, error) {
	if !numericID.MatchString(parent) || parent == "0" || strings.TrimSpace(name) == "" {
		return "", errors.New("valid parent and directory name required")
	}
	r, e := p.call(ctx, http.MethodPost, p.WebBase, "/files/add", url.Values{"pid": {parent}, "cname": {name}}, "")
	if e != nil {
		return "", e
	}
	id := r.CID
	if id == "" {
		id = r.FileID
	}
	if id == "" {
		var data struct {
			CID    flex `json:"cid"`
			FileID flex `json:"file_id"`
		}
		if json.Unmarshal(r.Data, &data) == nil {
			id = data.CID
			if id == "" {
				id = data.FileID
			}
		}
	}
	if !numericID.MatchString(string(id)) || id == "0" {
		return "", errors.New("115 did not return directory ID")
	}
	return string(id), nil
}

func (p *Cookie115) Move(ctx context.Context, ids []string, to string) error {
	if !numericID.MatchString(to) || to == "0" || len(ids) == 0 {
		return errors.New("explicit files and destination required")
	}
	for _, id := range ids {
		if !numericID.MatchString(id) || id == "0" {
			return errors.New("invalid file ID")
		}
	}
	for len(ids) > 0 {
		n := min(50, len(ids))
		form := url.Values{"pid": {to}}
		for i, id := range ids[:n] {
			form.Set(fmt.Sprintf("fid[%d]", i), id)
		}
		if _, e := p.call(ctx, http.MethodPost, p.WebBase, "/files/move", form, ""); e != nil {
			return e
		}
		ids = ids[n:]
	}
	return nil
}

// Resolve uses the 115 playback download endpoint and the actual player's UA.
// The encoded payload is the service's request format, not an authorization
// mechanism; the user must supply a valid logged-in session.
func (p *Cookie115) Resolve(ctx context.Context, pick, ua string) (string, error) {
	if !shareToken.MatchString(pick) || len(pick) > 128 {
		return "", errors.New("invalid 115 playback ID")
	}
	if strings.TrimSpace(ua) == "" {
		return "", errors.New("115 playback requires the player User-Agent")
	}
	formData, _ := json.Marshal(map[string]string{"pick_code": pick})
	r, e := p.call(ctx, http.MethodPost, p.DownloadBase, "/android/2.0/ufile/download", url.Values{"data": {encodeDownload115(formData)}}, ua)
	if e != nil {
		return "", e
	}
	var encoded string
	if e = json.Unmarshal(r.Data, &encoded); e != nil || encoded == "" {
		return "", errors.New("115 returned no encoded playback response")
	}
	decoded, e := decodeDownload115(encoded, make([]byte, 16))
	if e != nil {
		return "", e
	}
	return parseDownload115(decoded)
}

func parseDownload115(decoded []byte) (string, error) {
	var result struct {
		URL string `json:"url"`
	}
	if e := json.Unmarshal(decoded, &result); e != nil {
		return "", errors.New("invalid 115 playback response")
	}
	u, e := url.Parse(result.URL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", errors.New("no matching HTTPS playback URL")
	}
	return u.String(), nil
}

func (p *Cookie115) wait(ctx context.Context) error {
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

var _ Provider = (*Cookie115)(nil)
