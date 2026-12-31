package library

import (
	"context"
	"errors"
	"fmt"
	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/metadata"
	"os"
	"path/filepath"
	"testing"
)

type shareFake struct {
	target *mutableDrive
	files  []drive.Entry
	calls  int
	fail   bool
}

func (s *shareFake) ListShare(_ context.Context, _ drive.ShareRef, folder string) ([]drive.Entry, error) {
	return s.files, nil
}
func (s *shareFake) ReceiveShare(_ context.Context, _ drive.ShareRef, ids []string, dest string) error {
	s.calls++
	if s.fail {
		return errors.New("simulated rejection")
	}
	for _, id := range ids {
		for _, entry := range s.files {
			if entry.ID != id {
				continue
			}
			entry.ID = "owned-" + id
			entry.PlayID = "play-" + id
			entry.ParentID = dest
			s.target.entries[dest] = append(s.target.entries[dest], entry)
		}
	}
	return nil
}
func shareFixture(t *testing.T) (Plan, *mutableDrive, *shareFake) {
	t.Helper()
	files := []drive.Entry{{ID: "1", Name: "Example.S01E01.mkv", ParentID: "0", SHA1: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Size: 100}, {ID: "2", Name: "Example.S01E02.mkv", ParentID: "0", SHA1: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Size: 200}}
	w := metadata.Work{Source: "tmdb", ID: "5", Title: "Example", Type: "tv", Year: "2020", Animation: true}
	p, e := PlanShare(w, "0", files)
	if e != nil {
		t.Fatal(e)
	}
	p.Drive = "115"
	d := &mutableDrive{entries: map[string][]drive.Entry{}}
	sp := &shareFake{target: d, files: files}
	return p, d, sp
}
func TestReceiveThenSync(t *testing.T) {
	p, d, sp := shareFixture(t)
	ctx := context.Background()
	ref := drive.ShareRef{URL: "https://115.com/s/sample"}
	if e := WriteSTRM(t.TempDir(), p, "http://localhost", secret, "115"); e == nil {
		t.Fatal("share plan incorrectly playable before receive")
	}
	dest := Destination{ID: "7"}
	result, e := Receive(ctx, d, sp, ref, p, dest)
	if e != nil || sp.calls != 1 || result.SourceKind != "received" || result.Items[0].File.PlayID != "play-1" {
		t.Fatalf("receive result %+v, calls %d, err %v", result, sp.calls, e)
	}
	if _, e = Receive(ctx, d, sp, ref, p, dest); e != nil || sp.calls != 1 {
		t.Fatalf("not idempotent %v %d", e, sp.calls)
	}
	root := t.TempDir()
	if e = WriteSTRM(root, result, "http://localhost:8091", secret, "115"); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(root, result.Items[0].Relative)); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(root, p.Category, "Example (2020) [tmdbid=5]", "tvshow.nfo")); e != nil {
		t.Fatal(e)
	}
}
func TestReceiveConflictAndFailure(t *testing.T) {
	p, d, sp := shareFixture(t)
	ctx := context.Background()
	ref := drive.ShareRef{URL: "https://115.com/s/sample"}
	dest := Destination{ID: "7"}
	d.entries["7"] = []drive.Entry{{ID: "show", Name: "Example (2020) [tmdbid=5]", Directory: true}}
	d.entries["show"] = []drive.Entry{{ID: "season", Name: "Season 01", Directory: true}}
	d.entries["season"] = []drive.Entry{{ID: "other", Name: p.Items[0].File.Name, SHA1: "cccccccccccccccccccccccccccccccccccccccc", Size: 100, PlayID: "other"}}
	if _, e := Receive(ctx, d, sp, ref, p, dest); e == nil || sp.calls != 0 {
		t.Fatal("conflict not rejected")
	}
	d.entries["season"] = nil
	sp.fail = true
	if _, e := Receive(ctx, d, sp, ref, p, dest); e == nil || sp.calls != 1 {
		t.Fatal("failed transfer retried or ignored", fmt.Sprint(e))
	}
	sp.fail = false
	sp.files[0].Size++
	if _, e := Receive(ctx, d, sp, ref, p, dest); e == nil || sp.calls != 1 {
		t.Fatal("changed share not rejected")
	}
}
