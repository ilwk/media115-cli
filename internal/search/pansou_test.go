package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPanSouProvider(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/search" || r.Header.Get("Authorization") != "Bearer sample" {
			t.Error("incorrect API request")
		}
		var q map[string]string
		_ = json.NewDecoder(r.Body).Decode(&q)
		if q["kw"] != "test" || q["res"] != "merge" {
			t.Error("incorrect search query")
		}
		w.Write([]byte(`{"code":0,"data":{"merged_by_type":{"115":[{"url":"https://example.test/authorized","note":"sample"},{"url":"https://example.test/authorized"},{"url":"file:///etc/passwd"}],"quark":[{"url":"https://example.test/other"}]}}}`))
	}))
	defer s.Close()
	var p Provider = NewPanSou(s.URL, "sample")
	r, e := p.Search(context.Background(), Query{Keyword: "test", Provider: "115"})
	if e != nil || len(r) != 1 || r[0].Provider != "115" {
		t.Fatalf("unexpected results: %v %v", r, e)
	}
}
