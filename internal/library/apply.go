package library

import (
	"context"
	"errors"
	"fmt"
	"github.com/ilwk/strm-go/internal/drive"
	"path/filepath"
	"sort"
	"strings"
)

// Apply moves only the explicitly selected files. It never deletes or overwrites
// cloud files, never retries a write blindly, and preserves original filenames.
// The caller must select the configured category root and authorize execution.
func Apply(ctx context.Context, d drive.Provider, p Plan, categoryRoot string) error {
	if p.SourceKind == "share" || p.SourceKind == "received" {
		return errors.New("use receive for a share; received files are already organized")
	}
	if categoryRoot == "" || categoryRoot == "0" || p.SourceID == "" || p.SourceID == categoryRoot || len(p.Items) == 0 {
		return errors.New("a separate, non-root category folder is required")
	}
	actual, e := Scan(ctx, d, p.SourceID)
	if e != nil {
		return e
	}
	fresh, e := PlanWork(p.Work, p.SourceID, actual)
	if e != nil {
		return e
	}
	if fresh.Category != p.Category || len(fresh.Items) != len(p.Items) {
		return errors.New("source changed; regenerate plan")
	}
	byID := map[string]Item{}
	for _, x := range fresh.Items {
		byID[x.File.ID] = x
	}
	used := map[string]bool{}
	for _, it := range p.Items {
		v, ok := byID[it.File.ID]
		if !ok || used[it.File.ID] || v != it {
			return errors.New("source or plan changed; regenerate plan")
		}
		used[it.File.ID] = true
	}
	// Resolve target folders only after validating the read-only plan.
	groups := map[string][]Item{}
	for _, it := range p.Items {
		parts := strings.Split(filepath.Dir(it.Relative), string(filepath.Separator))
		if len(parts) < 2 || parts[0] != p.Category {
			return errors.New("invalid category path")
		}
		groups[strings.Join(parts[1:], "/")] = append(groups[strings.Join(parts[1:], "/")], it)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	targets := map[string]string{}
	for _, key := range keys {
		parent := categoryRoot
		for _, part := range strings.Split(key, "/") {
			id, e := findOrCreate(ctx, d, parent, part)
			if e != nil {
				return e
			}
			parent = id
		}
		if parent == p.SourceID {
			return errors.New("target equals source")
		}
		rows, e := d.List(ctx, parent)
		if e != nil {
			return e
		}
		names := map[string]string{}
		for _, x := range rows {
			names[x.Name] = x.ID
		}
		for _, it := range groups[key] {
			if id, ok := names[it.File.Name]; ok && id != it.File.ID {
				return fmt.Errorf("target already contains %s; no files moved", it.File.Name)
			}
			names[it.File.Name] = it.File.ID
		}
		targets[key] = parent
	}
	for _, key := range keys {
		parent := targets[key]
		ids := []string{}
		for _, it := range groups[key] {
			if it.File.ParentID != parent {
				ids = append(ids, it.File.ID)
			}
		}
		if len(ids) > 0 {
			if e := d.Move(ctx, ids, parent); e != nil {
				return fmt.Errorf("move stopped; inspect source and destination before retrying: %w", e)
			}
		}
		rows, e := d.List(ctx, parent)
		if e != nil {
			return e
		}
		found := map[string]bool{}
		for _, row := range rows {
			found[row.ID] = true
		}
		for _, it := range groups[key] {
			if !found[it.File.ID] {
				return errors.New("move not verified; inspect destination before retrying")
			}
		}
	}
	return nil
}
func findOrCreate(ctx context.Context, d drive.Provider, parent, name string) (string, error) {
	rows, e := d.List(ctx, parent)
	if e != nil {
		return "", e
	}
	for _, r := range rows {
		if r.Name == name {
			if !r.Directory {
				return "", fmt.Errorf("target %q is not a directory", name)
			}
			return r.ID, nil
		}
	}
	return d.MakeDir(ctx, parent, name)
}
