package drive

import (
	"bytes"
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
	"unicode"
	"unicode/utf8"
)

// Guangya implements the first-party GuangYaPan OpenAPI v1.3 file operations.
// See https://github.com/guangyapan/agent-skills/tree/master/skills/guangyapan-open-api
// It uses a caller-authorized application ID and access token; credentials are
// never returned in plans or written by this client. In particular, the
// documented API does not expose a share restore or a verified share hash, so
// this provider intentionally does not implement ShareProvider.
type Guangya struct {
	clientID    string
	accessToken string
	base        string
	client      *http.Client
	pageSize    int
	interval    time.Duration
	pollEvery   time.Duration
	pollLimit   time.Duration
	mu          sync.Mutex
	next        time.Time
}

func NewGuangya(clientID, accessToken string) *Guangya {
	return &Guangya{
		clientID: strings.TrimSpace(clientID), accessToken: strings.TrimSpace(accessToken),
		base: "https://openapi.guangyapan.com",
		client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		pageSize: 100, interval: 750 * time.Millisecond, pollEvery: time.Second, pollLimit: 2 * time.Minute,
	}
}

const guangyaAPI = "/openapi/v1/file/"

func (g *Guangya) wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	timer := time.NewTimer(max(0, time.Until(g.next)))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		g.next = time.Now().Add(g.interval)
		return nil
	}
}

func (g *Guangya) call(ctx context.Context, method, path string, query url.Values, body any, result any) error {
	if g.clientID == "" || g.accessToken == "" {
		return errors.New("STRM_GO_GUANGYA_CLIENT_ID and STRM_GO_GUANGYA_TOKEN are required")
	}
	var payload io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return errors.New("invalid Guangya request")
		}
		payload = bytes.NewReader(b)
	}
	endpoint := g.base + guangyaAPI + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, payload)
	if err != nil {
		return errors.New("invalid Guangya request")
	}
	req.Header.Set("Authorization", "Bearer "+g.accessToken)
	req.Header.Set("x-client-id", g.clientID)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if err = g.wait(ctx); err != nil {
		return err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("Guangya HTTP request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return errors.New("Guangya authorization expired; update STRM_GO_GUANGYA_TOKEN")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Guangya HTTP %d; inspect before repeating a write", resp.StatusCode)
	}
	const maxResponse = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return errors.New("invalid Guangya response")
	}
	var envelope struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err = json.Unmarshal(data, &envelope); err != nil || envelope.Code == nil {
		return errors.New("invalid Guangya response")
	}
	switch *envelope.Code {
	case 0:
	case 117:
		// The refresh token may rotate. A stateless CLI cannot safely consume
		// it without a persistent, coordinated credential store.
		return errors.New("Guangya authorization expired; update STRM_GO_GUANGYA_TOKEN")
	case 123:
		return errors.New("Guangya application does not have this API capability (code 123)")
	case 430:
		return errors.New("Guangya operation requires an eligible membership (code 430)")
	default:
		// Never include messages from the server; they may echo private input.
		return fmt.Errorf("Guangya API rejected request (code %d)", *envelope.Code)
	}
	if result != nil && (len(envelope.Data) == 0 || string(envelope.Data) == "null" ||
		json.Unmarshal(envelope.Data, result) != nil) {
		return errors.New("unrecognized Guangya response data")
	}
	return nil
}

// The OpenAPI represents root by an empty parentId. The CLI represents the
// root explicitly as "0"; all non-root IDs are opaque strings.
func guangyaID(id string) bool {
	return id != "" && len(id) <= 256 && strings.TrimSpace(id) == id &&
		!strings.ContainsFunc(id, unicode.IsControl)
}

func guangyaParent(id string) string {
	if id == "0" {
		return ""
	}
	return id
}

type guangyaFile struct {
	ID       string       `json:"fileId"`
	Name     string       `json:"fileName"`
	Parent   string       `json:"parentId"`
	Type     int          `json:"resType"`
	FileSize *json.Number `json:"fileSize"`
}

func (f guangyaFile) entry(parent string) (Entry, error) {
	if !guangyaID(f.ID) || f.ID == "0" || f.Name == "" || (f.Type != 1 && f.Type != 2) ||
		(f.Parent != "" && f.Parent != guangyaParent(parent)) {
		return Entry{}, errors.New("invalid Guangya file entry")
	}
	e := Entry{ID: f.ID, Name: f.Name, ParentID: parent, Directory: f.Type == 2}
	if !e.Directory {
		e.PlayID = f.ID
		if f.FileSize != nil {
			size, err := f.FileSize.Int64()
			if err != nil || size < 0 {
				return Entry{}, errors.New("invalid Guangya file size")
			}
			e.Size = size
		}
	}
	return e, nil
}

func (g *Guangya) List(ctx context.Context, id string) ([]Entry, error) {
	if !guangyaID(id) {
		return nil, errors.New("explicit Guangya directory ID required")
	}
	entries := []Entry{}
	seen := map[string]bool{}
	var total int64 = -1
	for page := 0; ; page++ {
		var data struct {
			Total *json.Number  `json:"total"`
			List  []guangyaFile `json:"list"`
		}
		q := url.Values{"parentId": {guangyaParent(id)}, "page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(g.pageSize)}, "orderBy": {"0"}, "sortType": {"0"}}
		if err := g.call(ctx, http.MethodGet, "get_file_list", q, nil, &data); err != nil {
			return nil, err
		}
		if data.Total == nil {
			return nil, errors.New("Guangya listing missing total")
		}
		count, err := data.Total.Int64()
		if err != nil || count < 0 || (total >= 0 && count != total) || len(data.List) > g.pageSize {
			return nil, errors.New("Guangya listing changed; retry read")
		}
		total = count
		for _, f := range data.List {
			e, err := f.entry(id)
			if err != nil || seen[e.ID] {
				return nil, errors.New("invalid or repeated Guangya directory entry")
			}
			seen[e.ID] = true
			entries = append(entries, e)
		}
		if int64(len(entries)) > total {
			return nil, errors.New("inconsistent Guangya listing count")
		}
		if int64(len(entries)) == total {
			return entries, nil
		}
		if len(data.List) != g.pageSize {
			return nil, errors.New("incomplete Guangya listing")
		}
	}
}

func (g *Guangya) MakeDir(ctx context.Context, parent, name string) (string, error) {
	if !guangyaID(parent) || name == "" || utf8.RuneCountInString(name) > 255 ||
		strings.ContainsAny(name, `<>:"/\|?*`) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", errors.New("invalid Guangya directory parent or name")
	}
	var result guangyaFile
	req := map[string]any{"parentId": guangyaParent(parent), "dirName": name, "failIfNameExist": true}
	if err := g.call(ctx, http.MethodPost, "create_dir", nil, req, &result); err != nil {
		return "", err
	}
	e, err := result.entry(parent)
	if err != nil || !e.Directory || e.Name != name {
		return "", errors.New("Guangya did not return the requested directory")
	}
	return e.ID, nil
}

func (g *Guangya) Move(ctx context.Context, ids []string, to string) error {
	if len(ids) == 0 || !guangyaID(to) || to == "0" {
		return errors.New("explicit Guangya files and non-root destination required")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !guangyaID(id) || id == "0" || id == to || seen[id] {
			return errors.New("invalid or duplicate Guangya move ID")
		}
		seen[id] = true
	}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		var task struct {
			ID string `json:"taskId"`
		}
		req := map[string]any{"fileIds": ids[:n], "parentId": to}
		if err := g.call(ctx, http.MethodPost, "move_file", nil, req, &task); err != nil {
			return err
		}
		if !guangyaID(task.ID) {
			return errors.New("Guangya did not return a move task; inspect destination")
		}
		if err := g.pollMove(ctx, task.ID); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

func (g *Guangya) pollMove(ctx context.Context, taskID string) error {
	ctx, cancel := context.WithTimeout(ctx, g.pollLimit)
	defer cancel()
	for {
		timer := time.NewTimer(g.pollEvery)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.New("Guangya move status not confirmed; inspect destination")
		case <-timer.C:
		}
		var result struct {
			Status *int `json:"status"`
		}
		err := g.call(ctx, http.MethodPost, "get_task_status", nil, map[string]string{"taskId": taskID}, &result)
		if err != nil {
			return fmt.Errorf("Guangya move status not confirmed; inspect destination: %w", err)
		}
		if result.Status == nil {
			return errors.New("Guangya move status missing; inspect destination")
		}
		switch *result.Status {
		case 0, 1:
			continue
		case 2:
			return nil
		case 3:
			return errors.New("Guangya move task failed; inspect destination")
		default:
			return errors.New("unknown Guangya move status; inspect destination")
		}
	}
}

func (g *Guangya) Resolve(ctx context.Context, id, _ string) (string, error) {
	if !guangyaID(id) || id == "0" {
		return "", errors.New("invalid Guangya file ID")
	}
	var result struct {
		URL string `json:"signedURL"`
	}
	if err := g.call(ctx, http.MethodGet, "get_res_download_url", url.Values{"fileId": {id}}, nil, &result); err != nil {
		return "", err
	}
	u, err := url.Parse(result.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return "", errors.New("Guangya did not return a valid HTTPS download URL")
	}
	host := strings.ToLower(u.Hostname())
	if host != "guangyacdn.com" && !strings.HasSuffix(host, ".guangyacdn.com") &&
		host != "guangyapan.com" && !strings.HasSuffix(host, ".guangyapan.com") {
		return "", errors.New("unexpected Guangya download host")
	}
	return u.String(), nil
}

var _ Provider = (*Guangya)(nil)
