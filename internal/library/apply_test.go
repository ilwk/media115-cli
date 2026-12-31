package library

import (
	"context"
	"fmt"
	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/metadata"
	"testing"
)

type mutableDrive struct {
	entries map[string][]drive.Entry
	moves   int
	dirs    int
}

func (d *mutableDrive) List(_ context.Context, id string) ([]drive.Entry, error) {
	return append([]drive.Entry(nil), d.entries[id]...), nil
}
func (d *mutableDrive) MakeDir(_ context.Context, parent, name string) (string, error) {
	d.dirs++
	id := fmt.Sprintf("dir-%d", d.dirs)
	d.entries[parent] = append(d.entries[parent], drive.Entry{ID: id, Name: name, Directory: true, ParentID: parent})
	return id, nil
}
func (d *mutableDrive) Move(_ context.Context, ids []string, target string) error {
	d.moves++
	for _, id := range ids {
		found := false
		for parent, rows := range d.entries {
			for i, r := range rows {
				if r.ID == id {
					d.entries[parent] = append(rows[:i:i], rows[i+1:]...)
					r.ParentID = target
					d.entries[target] = append(d.entries[target], r)
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			return fmt.Errorf("missing id %s", id)
		}
	}
	return nil
}
func (d *mutableDrive) Rename(context.Context, string, string) error { panic("unexpected rename") }
func (d *mutableDrive) Resolve(context.Context, string, string) (string, error) {
	panic("unexpected resolve")
}
func TestApplyGroupsAndConflicts(t *testing.T) {
	ctx := context.Background()
	a := drive.Entry{ID: "1", Name: "Example.S01E01.mkv", ParentID: "source", PlayID: "p1"}
	b := drive.Entry{ID: "2", Name: "Example.S01E02.mkv", ParentID: "source", PlayID: "p2"}
	work := metadata.Work{Source: "tmdb", ID: "5", Type: "tv", Title: "Example", Year: "2020"}
	files := []drive.Entry{a, b}
	p, e := PlanWork(work, "source", files)
	if e != nil {
		t.Fatal(e)
	}
	d := &mutableDrive{entries: map[string][]drive.Entry{"source": files}}
	dest := Destination{ID: "tvroot"}
	if e = Apply(ctx, d, p, dest); e != nil {
		t.Fatal(e)
	}
	if d.moves != 1 || len(d.entries["source"]) != 0 {
		t.Fatalf("not batched: %+v", d)
	}
	d = &mutableDrive{entries: map[string][]drive.Entry{"source": files, "tvroot": {{ID: "work", Name: "Example (2020) [tmdbid=5]", Directory: true}}, "work": {{ID: "season", Name: "Season 01", Directory: true}}, "season": {{ID: "other", Name: a.Name}}}}
	if e = Apply(ctx, d, p, dest); e == nil || d.moves != 0 {
		t.Fatal("did not stop on conflict", e)
	}
}
