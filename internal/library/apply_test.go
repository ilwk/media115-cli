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
	p.Drive = "115"
	dest := "root"
	if e = Apply(ctx, d, p, dest); e != nil {
		t.Fatal(e)
	}
	if d.moves != 1 || len(d.entries["source"]) != 0 {
		t.Fatalf("not batched: %+v", d)
	}
	d = &mutableDrive{entries: map[string][]drive.Entry{"source": files, "root": {{ID: "tvroot", Name: "TV", Directory: true}}, "tvroot": {{ID: "work", Name: "Example (2020) [tmdbid=5]", Directory: true}}, "work": {{ID: "season", Name: "Season 01", Directory: true}}, "season": {{ID: "other", Name: a.Name}}}}
	if e = Apply(ctx, d, p, dest); e == nil || d.moves != 0 {
		t.Fatal("did not stop on conflict", e)
	}
}

func TestApplyMultiSeasonPreflight(t *testing.T) {
	ctx := context.Background()
	w := metadata.Work{Source: "tmdb", ID: "5", Type: "tv", Title: "Example", Year: "2020"}
	files := []drive.Entry{{ID: "1", Name: "Example.S01E01.mkv", PlayID: "p1", ParentID: "source"}, {ID: "2", Name: "Example.S02E01.mkv", PlayID: "p2", ParentID: "source"}}
	p, err := PlanWork(w, "source", files)
	if err != nil {
		t.Fatal(err)
	}
	p.Drive = "115"
	d := &mutableDrive{entries: map[string][]drive.Entry{
		"source": {files[1], files[0]},
		"root":   {{ID: "tv", Name: "TV", Directory: true}},
		"tv":     {{ID: "work", Name: "Example (2020) [tmdbid=5]", Directory: true}},
		"work":   {{ID: "s1", Name: "Season 01", Directory: true}, {ID: "s2", Name: "Season 02", Directory: true}},
		"s2":     {{ID: "other", Name: files[1].Name}},
	}}
	if e := Apply(ctx, d, p, "root"); e == nil || d.moves != 0 {
		t.Fatalf("partial move: %v, %d", e, d.moves)
	}
	d.entries["s2"] = nil
	if e := Apply(ctx, d, p, "root"); e != nil || d.moves != 2 {
		t.Fatalf("reordered valid plan failed: %v, %d", e, d.moves)
	}
	if len(d.entries["s1"]) != 1 || len(d.entries["s2"]) != 1 || d.dirs != 0 {
		t.Fatalf("unexpected directories %+v", d)
	}
}

func TestApplyRejectsChangedPlanBeforeDirectories(t *testing.T) {
	files := []drive.Entry{{ID: "1", Name: "Example.S01E01.mkv", PlayID: "p1", ParentID: "source"}}
	w := metadata.Work{Source: "tmdb", ID: "5", Type: "tv", Title: "Example", Year: "2020"}
	p, err := PlanWork(w, "source", files)
	if err != nil {
		t.Fatal(err)
	}
	p.Drive = "115"
	d := &mutableDrive{entries: map[string][]drive.Entry{"source": {{ID: "1", Name: files[0].Name, PlayID: "changed", ParentID: "source"}}}}
	if e := Apply(context.Background(), d, p, "root"); e == nil || d.dirs+d.moves != 0 {
		t.Fatalf("changed file accepted %v", e)
	}
	for _, root := range []string{"", "0", "source"} {
		if e := Apply(context.Background(), d, p, root); e == nil || d.dirs+d.moves != 0 {
			t.Fatalf("bad root accepted %q: %v", root, e)
		}
	}
}

func TestApplyRejectsDestinationInsideSource(t *testing.T) {
	w := metadata.Work{Source: "tmdb", ID: "5", Type: "movie", Title: "Example", Year: "2020"}
	file := drive.Entry{ID: "file", Name: "Example.mkv", PlayID: "pick", ParentID: "source"}
	p, err := PlanWork(w, "source", []drive.Entry{file})
	if err != nil {
		t.Fatal(err)
	}
	p.Drive = "115"
	d := &mutableDrive{entries: map[string][]drive.Entry{"source": {file, {ID: "child", Name: "target", Directory: true, ParentID: "source"}}}}
	if err = Apply(context.Background(), d, p, "child"); err == nil || d.moves+d.dirs != 0 {
		t.Fatalf("nested destination accepted: %v", err)
	}
}
