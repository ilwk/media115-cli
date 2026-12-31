package drive

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sampleEncoded115 = "UkqsiTUyjbAi2VSlEXj7W0mqN1vqlinbWKYBC2DRpGcbYjdfoZAIZbW0vZnMX26yi3kKZsxPOT7kK1qkO6lRyN7bzjGdnIdI01IDmqHla75ds7yea6+2oTUZYj/DCk5fJ0jziXtDWn5fxMAbwqEDWezkcOnjvseIXk/ihtW5TC8="

func TestCookie115(t *testing.T) {
	count := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "fixture=sample" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected auth")
		}
		switch r.URL.Path {
		case "/files":
			if r.URL.Query().Get("cid") != "5" {
				t.Error("wrong folder")
			}
			if r.URL.Query().Get("offset") == "0" {
				fmt.Fprint(w, `{"state":true,"count":"2","cid":"5","data":[{"fid":9007199254740993,"cid":"5","n":"example.mkv","pc":"pick123","s":"100","sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`)
			} else {
				fmt.Fprint(w, `{"state":true,"count":2,"cid":5,"data":[{"cid":12,"pid":"5","n":"Folder"}]}`)
			}
		case "/files/add":
			_ = r.ParseForm()
			if r.Form.Get("pid") != "5" || r.Form.Get("cname") != "Example" {
				t.Error("bad mkdir")
			}
			fmt.Fprint(w, `{"state":true,"cid":9007199254740994}`)
		case "/files/move":
			_ = r.ParseForm()
			if r.Form.Get("pid") != "6" || r.Form.Get("fid[0]") == "" || len(r.Form) > 51 {
				t.Error("invalid move")
			}
			count++
			fmt.Fprint(w, `{"state":true}`)
		case "/android/2.0/ufile/download":
			_ = r.ParseForm()
			if r.Form.Get("data") != sampleEncoded115 || r.Header.Get("User-Agent") != "TestPlayer/1.0" {
				t.Error("incorrect download request")
			}
			fmt.Fprint(w, `{"state":true,"data":"AAAA"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer s.Close()
	p := New115("fixture=sample")
	p.WebBase = s.URL
	p.DownloadBase = s.URL
	entries, e := p.List(context.Background(), "5")
	if e != nil || len(entries) != 2 || entries[0].PlayID != "pick123" || entries[0].ID != "9007199254740993" || entries[0].Size != 100 || !entries[1].Directory {
		t.Fatalf("list %+v %v", entries, e)
	}
	id, e := p.MakeDir(context.Background(), "5", "Example")
	if e != nil || id != "9007199254740994" {
		t.Fatalf("mkdir %s %v", id, e)
	}
	ids := make([]string, 51)
	for i := range ids {
		ids[i] = fmt.Sprint(i + 1)
	}
	if e = p.Move(context.Background(), ids, "6"); e != nil || count != 2 {
		t.Fatalf("move %v %d", e, count)
	}
	if _, e = p.Resolve(context.Background(), "pick123", "TestPlayer/1.0"); e == nil {
		t.Fatal("invalid encoded response accepted")
	}
}
func TestCookie115RejectsFallbackAndMissingAuth(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"state":true,"cid":0,"count":0,"data":[]}`)
	}))
	defer s.Close()
	p := New115("fixture=sample")
	p.WebBase = s.URL
	if _, e := p.List(context.Background(), "5"); e == nil {
		t.Fatal("accepted fallback root")
	}
	if _, e := New115("").List(context.Background(), "5"); e == nil {
		t.Fatal("accepted missing cookie")
	}
}
func Test115DownloadCodec(t *testing.T) {
	if got := encodeDownload115([]byte(`{"pick_code":"pick123"}`)); got != sampleEncoded115 {
		t.Fatalf("encoding differs from OpenStrm: %s", got)
	}
	// Public synthetic m115 vector from Mediary Scout; no user or account data.
	key, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	cipher := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAADk="
	want := "309784e32f3e127c895f21b6feddf5ed588e51b66fbb4e6b12a420c9e2dd21f5404f60ba4fac4243666c9ad8923d6ed37ca5eba46580ce876fe7225acbc909091e1da25b00a38bde08e2ab5b6def3f2a6313e34375b1804094383e72a4c2d252ea3dd4ce6696"
	plain, e := decodeDownload115(cipher, key)
	if e != nil || hex.EncodeToString(plain) != want {
		t.Fatalf("decrypt vector: %v %x", e, plain)
	}
	if _, e = decodeDownload115(strings.Repeat("A", 4), key); e == nil {
		t.Fatal("accepted truncated block")
	}
	if url, e := parseDownload115([]byte(`{"url":"https://example.test/video"}`)); e != nil || url != "https://example.test/video" {
		t.Fatalf("url %s %v", url, e)
	}
	if _, e = parseDownload115([]byte(`{"url":"http://example.test/video"}`)); e == nil {
		t.Fatal("accepted insecure URL")
	}
}
