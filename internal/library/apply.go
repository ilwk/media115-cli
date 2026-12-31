package library

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/ilwk/strm-go/internal/drive"
)

type batch struct {
	folder  string
	indexes []int // Positions in the reviewed plan, independent of listing order.
	pending []string
}

// Apply moves only the selected files, then checks their IDs in the destination.
func Apply(ctx context.Context, d drive.Provider, p Plan, root string) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p.SourceKind != "owned" {
		return errors.New("an owned plan is required")
	}
	if root == "" || root == "0" || p.SourceID == root {
		return errors.New("select a work folder separate from the destination")
	}
	files, err := scan(ctx, p.SourceID, func(ctx context.Context, id string) ([]drive.Entry, error) {
		if id == root {
			return nil, errors.New("destination root is inside source; choose a separate directory")
		}
		return d.List(ctx, id)
	})
	if err != nil {
		return err
	}
	_, batches, err := p.prepare(ctx, d, root, files)
	if err != nil {
		return err
	}
	for _, b := range batches {
		if len(b.pending) > 0 {
			if err := d.Move(ctx, b.pending, b.folder); err != nil {
				return fmt.Errorf("move stopped; inspect source and destination before retrying: %w", err)
			}
		}
		if err := retryRead(ctx, func() (bool, error) {
			rows, err := d.List(ctx, b.folder)
			if err != nil {
				return false, err
			}
			found := make(map[string]bool, len(rows))
			for _, row := range rows {
				found[row.ID] = true
			}
			for _, i := range b.indexes {
				if !found[p.Items[i].File.ID] {
					return false, nil
				}
			}
			return true, nil
		}); err != nil {
			return fmt.Errorf("move not verified; inspect destination before retrying: %w", err)
		}
	}
	return nil
}

// Rebuild and match every item before creating any folders. A movie uses the
// work folder itself, while TV episodes are grouped by season.
func (p Plan) matchGroups(files []drive.Entry, verifyShare bool) (map[string][]int, error) {
	share := p.SourceKind == "share"
	fresh, err := planWork(p.Work, p.SourceID, files, share)
	if err != nil {
		return nil, err
	}
	if fresh.Category != p.Category || len(fresh.Items) != len(p.Items) {
		return nil, errors.New("source changed; regenerate plan")
	}
	expected := make(map[string]Item, len(fresh.Items))
	for _, item := range fresh.Items {
		expected[item.File.ID] = item
	}
	groups := make(map[string][]int)
	for i, item := range p.Items {
		f := item.File
		if v, ok := expected[f.ID]; !ok || v != item {
			return nil, errors.New("source or plan changed; regenerate plan")
		}
		delete(expected, f.ID)
		if share && verifyShare && (!shaPattern.MatchString(f.SHA1) || f.Size <= 0) {
			return nil, errors.New("share lacks file hash/size; cannot verify transfer safely")
		}
		season := ""
		if p.Work.Type == "tv" {
			season = filepath.Base(filepath.Dir(item.Relative))
		}
		groups[season] = append(groups[season], i)
	}
	return groups, nil
}

// Prepare all destinations and check every conflict before moving or receiving files.
func (p Plan) prepare(ctx context.Context, d drive.Provider, root string, files []drive.Entry) (string, []batch, error) {
	groups, err := p.matchGroups(files, true)
	if err != nil {
		return "", nil, err
	}
	if root == "" || root == "0" {
		return "", nil, errors.New("invalid destination root")
	}
	category, err := findOrCreate(ctx, d, root, p.Category)
	if err != nil {
		return "", nil, err
	}
	if p.SourceKind != "share" && category == p.SourceID {
		return "", nil, errors.New("category folder equals source")
	}
	work, err := findOrCreate(ctx, d, category, filepath.Base(p.workDir()))
	if err != nil {
		return "", nil, err
	}
	if p.SourceKind != "share" && work == p.SourceID {
		return "", nil, errors.New("work folder equals source")
	}
	var batches []batch
	for _, season := range slices.Sorted(maps.Keys(groups)) {
		folder := work
		if season != "" {
			folder, err = findOrCreate(ctx, d, work, season)
			if err != nil {
				return "", nil, err
			}
		}
		if p.SourceKind != "share" && folder == p.SourceID {
			return "", nil, errors.New("target equals source")
		}
		rows, err := d.List(ctx, folder)
		if err != nil {
			return "", nil, err
		}
		b := batch{folder: folder, indexes: groups[season]}
		named := byName(rows)
		for _, i := range b.indexes {
			f := p.Items[i].File
			old := named[f.Name]
			if p.SourceKind == "share" {
				if len(old) == 1 && sameContent(f, old[0]) {
					continue
				}
			} else if len(old) == 1 && old[0].ID == f.ID {
				continue
			}
			if len(old) != 0 {
				return "", nil, fmt.Errorf("target conflict: %s; no files transferred", f.Name)
			}
			if p.SourceKind != "share" && f.ParentID == folder {
				continue
			}
			b.pending = append(b.pending, f.ID)
		}
		batches = append(batches, b)
	}
	return category, batches, nil
}

func byName(rows []drive.Entry) map[string][]drive.Entry {
	named := make(map[string][]drive.Entry, len(rows))
	for _, row := range rows {
		named[row.Name] = append(named[row.Name], row)
	}
	return named
}

func findOrCreate(ctx context.Context, d drive.Provider, parent, name string) (string, error) {
	rows, err := d.List(ctx, parent)
	if err != nil {
		return "", err
	}
	var id string
	for _, row := range rows {
		if row.Name == name {
			if !row.Directory || row.ID == "" || row.ID == "0" || id != "" {
				return "", fmt.Errorf("expected a single target directory named %q", name)
			}
			id = row.ID
		}
	}
	if id != "" {
		return id, nil
	}
	id, err = d.MakeDir(ctx, parent, name)
	if err == nil && (id == "" || id == "0") {
		return "", errors.New("invalid created folder ID")
	}
	return id, err
}

// Verification may lag after a successful write. Retry only listing.
func retryRead(ctx context.Context, check func() (bool, error)) error {
	var err error
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		var ok bool
		ok, err = check()
		if ok && err == nil {
			return nil
		}
	}
	if err != nil {
		return err
	}
	return errors.New("destination listing did not match expected files")
}
