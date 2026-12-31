package drive

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func Test115ShareEndpoints(t *testing.T) {
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "fixture=sample" {
			t.Error("missing share auth")
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("leaked Open API token")
		}
		switch r.URL.Path {
		case "/share/snap":
			q := r.URL.Query()
			if q.Get("share_code") != "sample" || q.Get("receive_code") != "pass" || q.Get("cid") != "0" {
				t.Error("wrong query")
			}
			w.Write([]byte(`{"state":true,"data":{"count":2,"list":[{"fid":9007199254740993,"n":"Example.mkv","s":"100","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},{"cid":"12","n":"Folder"}]}}`))
		case "/share/receive":
			writes.Add(1)
			_ = r.ParseForm()
			if r.Form.Get("file_id") != "9007199254740993" || r.Form.Get("cid") != "99" {
				t.Error("wrong transfer params")
			}
			w.Write([]byte(`{"state":true}`))
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer server.Close()
	p := New115("open-test")
	p.ShareCookie = "fixture=sample"
	p.ShareBase = server.URL
	ref := ShareRef{URL: "https://115.com/s/sample", Password: "pass"}
	entries, e := p.ListShare(context.Background(), ref, "0")
	if e != nil || len(entries) != 2 || entries[0].ID != "9007199254740993" || entries[0].Size != 100 || !entries[1].Directory {
		t.Fatalf("listing %+v %v", entries, e)
	}
	if e = p.ReceiveShare(context.Background(), ref, []string{entries[0].ID}, "99"); e != nil || writes.Load() != 1 {
		t.Fatalf("receive %v", e)
	}
	if _, e = p.ListShare(context.Background(), ShareRef{URL: "https://other.example/s/test"}, "0"); e == nil {
		t.Fatal("accepted wrong share host")
	}
}
func TestShareRejectsInvalidAuth(t *testing.T) {
	p := New115("test")
	if _, e := p.ListShare(context.Background(), ShareRef{URL: "https://115.com/s/sample"}, "0"); e == nil {
		t.Fatal("missing cookie accepted")
	}
}
