package drive

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpen115(t *testing.T) {
	var count int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sample" {
			t.Error("missing token")
		}
		switch r.URL.Path {
		case "/open/ufile/files":
			if r.URL.Query().Get("cid") != "5" {
				t.Error("wrong folder")
			}
			w.Write([]byte(`{"state":true,"count":1,"data":[{"fid":"11","fn":"example.mkv","pid":"5","fc":"1","pc":"pick"}]}`))
		case "/open/ufile/downurl":
			_ = r.ParseForm()
			if r.Form.Get("pick_code") != "pick" {
				t.Error("wrong play id")
			}
			w.Write([]byte(`{"state":true,"data":{"11":{"pick_code":"pick","url":{"url":"https://example.test/file"}}}}`))
		case "/open/ufile/move":
			_ = r.ParseForm()
			if r.Form.Get("to_cid") != "6" || len(strings.Split(r.Form.Get("file_ids"), ",")) > 50 {
				t.Error("invalid move batch")
			}
			count++
			w.Write([]byte(`{"state":true,"data":null}`))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer s.Close()
	p := New115("sample")
	p.Base = s.URL
	v, e := p.List(context.Background(), "5")
	if e != nil || len(v) != 1 || v[0].PlayID != "pick" {
		t.Fatalf("list: %v %v", v, e)
	}
	u, e := p.Resolve(context.Background(), "pick", "test")
	if e != nil || u != "https://example.test/file" {
		t.Fatalf("resolve: %s %v", u, e)
	}
	ids := make([]string, 51)
	for i := range ids {
		ids[i] = "11"
	}
	if e = p.Move(context.Background(), ids, "6"); e != nil || count != 2 {
		t.Fatalf("move: %v, %d", e, count)
	}
}
