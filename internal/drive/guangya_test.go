package drive

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func guangyaFixture(t *testing.T, handler func(http.ResponseWriter, *http.Request)) *Guangya {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("x-client-id") != "test-client" {
			t.Errorf("missing expected authentication headers")
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	g := NewGuangya("test-client", "test-token")
	g.base = server.URL
	g.interval = 0
	g.pollEvery = 0
	g.pollLimit = time.Second
	return g
}

func TestGuangyaListPages(t *testing.T) {
	calls := 0
	g := guangyaFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.URL.Path != guangyaAPI+"get_file_list" || r.URL.Query().Get("parentId") != "" ||
			r.URL.Query().Get("pageSize") != "2" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Query().Get("page") {
		case "0":
			fmt.Fprintln(w, `{"code":0,"data":{"total":3,"list":[{"fileId":"9223372036854775808","fileName":"Example.mp4","resType":1,"fileSize":12345678901},{"fileId":"2","fileName":"Season 1","resType":2}]}}`)
		case "1":
			fmt.Fprintln(w, `{"code":0,"data":{"total":3,"list":[{"fileId":"3","fileName":"Other.mkv","resType":1,"fileSize":"42"}]}}`)
		default:
			t.Error("unexpected page")
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	g.pageSize = 2
	entries, err := g.List(context.Background(), "0")
	want := []Entry{
		{ID: "9223372036854775808", Name: "Example.mp4", ParentID: "0", PlayID: "9223372036854775808", Size: 12345678901},
		{ID: "2", Name: "Season 1", ParentID: "0", Directory: true},
		{ID: "3", Name: "Other.mkv", ParentID: "0", PlayID: "3", Size: 42},
	}
	if err != nil || calls != 2 || !reflect.DeepEqual(entries, want) {
		t.Fatalf("List = %#v, calls=%d, err=%v", entries, calls, err)
	}
}

func TestGuangyaListRejectsPartialOrInvalid(t *testing.T) {
	for _, tc := range []struct{ name, response string }{
		{"missingTotal", `{"code":0,"data":{"list":[]}}`},
		{"partial", `{"code":0,"data":{"total":3,"list":[{"fileId":"1","fileName":"Movie.mp4","resType":1}]}}`},
		{"duplicate", `{"code":0,"data":{"total":2,"list":[{"fileId":"1","fileName":"a.mp4","resType":1},{"fileId":"1","fileName":"b.mp4","resType":1}]}}`},
		{"invalidType", `{"code":0,"data":{"total":1,"list":[{"fileId":"1","fileName":"Movie.mp4","resType":0}]}}`},
		{"wrongParent", `{"code":0,"data":{"total":1,"list":[{"fileId":"1","fileName":"Movie.mp4","resType":1,"parentId":"4"}]}}`},
		{"missingCode", `{"data":{"total":0,"list":[]}}`},
		{"overflowSize", `{"code":0,"data":{"total":1,"list":[{"fileId":"1","fileName":"Movie.mp4","resType":1,"fileSize":9223372036854775809}]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := guangyaFixture(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintln(w, tc.response)
			})
			if entries, err := g.List(context.Background(), "2"); err == nil || entries != nil {
				t.Fatalf("accepted incomplete or invalid response: %#v, %v", entries, err)
			}
		})
	}

	g := guangyaFixture(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"code":0,"data":{"total":0,"list":[]}}`)
	})
	got, err := g.List(context.Background(), "2")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty folder result = %#v, %v", got, err)
	}
}

func TestGuangyaCreateAndMove(t *testing.T) {
	var calls []string
	polls := 0
	g := guangyaFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Error("wrong mutation method or content type")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("invalid request JSON: %v", err)
		}
		switch r.URL.Path {
		case guangyaAPI + "create_dir":
			if body["parentId"] != "4" || body["dirName"] != "Movies" || body["failIfNameExist"] != true {
				t.Errorf("unexpected directory body %#v", body)
			}
			fmt.Fprintln(w, `{"code":0,"data":{"fileId":"5","fileName":"Movies","resType":2,"parentId":"4"}}`)
		case guangyaAPI + "move_file":
			if body["parentId"] != "5" || !reflect.DeepEqual(body["fileIds"], []any{"6", "7"}) {
				t.Errorf("unexpected move body %#v", body)
			}
			fmt.Fprintln(w, `{"code":0,"data":{"taskId":"10"}}`)
		case guangyaAPI + "get_task_status":
			polls++
			if body["taskId"] != "10" {
				t.Errorf("unexpected task body %#v", body)
			}
			fmt.Fprintf(w, `{"code":0,"data":{"status":%d}}`+"\n", polls)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	ctx := context.Background()
	id, err := g.MakeDir(ctx, "4", "Movies")
	if err != nil || id != "5" {
		t.Fatalf("MakeDir = %q, %v", id, err)
	}
	if err := g.Move(ctx, []string{"6", "7"}, id); err != nil {
		t.Fatal(err)
	}
	if want := []string{guangyaAPI + "create_dir", guangyaAPI + "move_file", guangyaAPI + "get_task_status", guangyaAPI + "get_task_status"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestGuangyaWriteNotRetried(t *testing.T) {
	for _, tc := range []struct {
		name, moveResponse, pollResponse string
	}{
		{"authExpired", `{"code":117,"msg":"do not expose test-token"}`, ""},
		{"missingTask", `{"code":0,"data":{}}`, ""},
		{"failedTask", `{"code":0,"data":{"taskId":"x"}}`, `{"code":0,"data":{"status":3}}`},
		{"missingStatus", `{"code":0,"data":{"taskId":"x"}}`, `{"code":0,"data":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			moves, polls := 0, 0
			g := guangyaFixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case guangyaAPI + "move_file":
					moves++
					fmt.Fprintln(w, tc.moveResponse)
				case guangyaAPI + "get_task_status":
					polls++
					fmt.Fprintln(w, tc.pollResponse)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			})
			err := g.Move(context.Background(), []string{"1"}, "2")
			if err == nil || strings.Contains(err.Error(), "test-token") || moves != 1 || polls > 1 {
				t.Fatalf("write result %v; moves=%d; polls=%d", err, moves, polls)
			}
		})
	}
}

func TestGuangyaResolve(t *testing.T) {
	for _, tc := range []struct {
		name, link string
		allowed    bool
	}{
		{"valid", "https://hwbj01-httpdown.guangyacdn.com/download/?signature=fake", true},
		{"http", "http://guangyacdn.com/", false},
		{"unrelated", "https://example.com/", false},
		{"suffixConfusion", "https://guangyacdn.com.example.com/", false},
		{"embeddedCredentials", "https://user:secret@guangyacdn.com/", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := guangyaFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != guangyaAPI+"get_res_download_url" || r.URL.Query().Get("fileId") != "123" {
					t.Error("wrong resolution request")
				}
				json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]string{"signedURL": tc.link}})
			})
			link, err := g.Resolve(context.Background(), "123", "example-client")
			if tc.allowed && (err != nil || link != tc.link) || !tc.allowed && (err == nil || link != "") {
				t.Fatalf("Resolve returned link=%q err=%v", link, err)
			}
		})
	}
}

func TestGuangyaNoShareOrImplicitRootWrite(t *testing.T) {
	g := guangyaFixture(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("rejected request still made HTTP call")
	})
	if _, supportsShares := any(g).(ShareProvider); supportsShares {
		t.Fatal("unverified share capability must remain unavailable")
	}
	for _, ids := range [][]string{nil, {"1", "1"}, {"1", "2"}, {"0"}} {
		if err := g.Move(context.Background(), ids, "2"); err == nil {
			t.Fatalf("unsafe move accepted: %#v", ids)
		}
	}
	if err := g.Move(context.Background(), []string{"1"}, "0"); err == nil {
		t.Fatal("unsafe root move accepted")
	}
	if _, err := g.MakeDir(context.Background(), "2", "../escape"); err == nil {
		t.Fatal("invalid directory name accepted")
	}
}
