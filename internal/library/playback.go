package library

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/ilwk/strm-go/internal/drive"
)

func signature(secret, provider, id string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(provider + "\n" + id))
	return hex.EncodeToString(m.Sum(nil))
}
func PlaybackURL(base, secret, provider, id string) (string, error) {
	if len(secret) < 32 {
		return "", errors.New("STRM_GO_PLAY_SECRET must have at least 32 characters")
	}
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid playback base URL")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/play"
	u.RawQuery = url.Values{"provider": {provider}, "id": {id}, "sig": {signature(secret, provider, id)}}.Encode()
	return u.String(), nil
}
func Handler(providers map[string]drive.Provider, secret string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /play", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p, id, sig := q.Get("provider"), q.Get("id"), q.Get("sig")
		d, ok := providers[p]
		if len(secret) < 32 || !ok || id == "" || len(id) > 512 || !hmac.Equal([]byte(sig), []byte(signature(secret, p, id))) {
			http.Error(w, "forbidden", 403)
			return
		}
		loc, e := d.Resolve(r.Context(), id, r.UserAgent())
		if e != nil {
			http.Error(w, "unable to resolve playback", 502)
			return
		}
		u, e := url.Parse(loc)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			http.Error(w, "invalid playback location", 502)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		http.Redirect(w, r, loc, http.StatusFound)
	})
	return mux
}
