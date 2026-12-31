package library

import (
	"context"
	"errors"
	"fmt"
	"github.com/ilwk/strm-go/internal/drive"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var shaPattern = regexp.MustCompile(`(?i)^[0-9a-f]{40}$`)

func sameContent(a, b drive.Entry) bool {
	return !b.Directory && a.Size > 0 && a.Size == b.Size && shaPattern.MatchString(a.SHA1) && strings.EqualFold(a.SHA1, b.SHA1) && b.PlayID != ""
}

// Receive verifies the chosen authorized share, places each selected file into its
// final category/work/season directory, and returns a plan using owned file IDs.
// Same-name same-content files are reused; conflicts stop before copying bytes.
func Receive(ctx context.Context, d drive.Provider, sp drive.ShareProvider, ref drive.ShareRef, p Plan, root string) (Plan, error) {
	if root == "" || root == "0" || p.SourceKind != "share" || p.SourceID == "" || len(p.Items) == 0 {
		return Plan{}, errors.New("a share plan and configured category root are required")
	}
	actual, e := ScanShare(ctx, sp, ref, p.SourceID)
	if e != nil {
		return Plan{}, e
	}
	fresh, e := PlanShare(p.Work, p.SourceID, actual)
	if e != nil {
		return Plan{}, e
	}
	if fresh.Category != p.Category || len(fresh.Items) != len(p.Items) {
		return Plan{}, errors.New("share changed; regenerate plan")
	}
	byID := map[string]Item{}
	for _, i := range fresh.Items {
		byID[i.File.ID] = i
	}
	used := map[string]bool{}
	groups := map[string][]int{}
	for n, i := range p.Items {
		if v, ok := byID[i.File.ID]; !ok || used[i.File.ID] || v != i {
			return Plan{}, errors.New("share or plan changed; regenerate plan")
		}
		if !shaPattern.MatchString(i.File.SHA1) || i.File.Size <= 0 {
			return Plan{}, errors.New("share lacks file hash/size; cannot verify transfer safely")
		}
		used[i.File.ID] = true
		parts := strings.Split(filepath.Dir(i.Relative), string(filepath.Separator))
		if len(parts) < 2 || parts[0] != p.Category {
			return Plan{}, errors.New("invalid category path")
		}
		key := strings.Join(parts[1:], "/")
		groups[key] = append(groups[key], n)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	type target struct {
		id      string
		missing []string
	}
	targets := map[string]target{}
	result := p
	result.Items = append([]Item(nil), p.Items...)
	for _, key := range keys {
		parent := root
		for _, part := range strings.Split(key, "/") {
			parent, e = findOrCreate(ctx, d, parent, part)
			if e != nil {
				return Plan{}, e
			}
		}
		rows, e := d.List(ctx, parent)
		if e != nil {
			return Plan{}, e
		}
		names := map[string][]drive.Entry{}
		for _, f := range rows {
			names[f.Name] = append(names[f.Name], f)
		}
		t := target{id: parent}
		selected := map[string]bool{}
		for _, n := range groups[key] {
			it := p.Items[n]
			if selected[it.File.Name] {
				return Plan{}, errors.New("duplicate source file name")
			}
			selected[it.File.Name] = true
			if old := names[it.File.Name]; len(old) > 0 {
				if len(old) != 1 || !sameContent(it.File, old[0]) {
					return Plan{}, fmt.Errorf("target conflict: %s; no transfers started", it.File.Name)
				}
				result.Items[n].File = old[0]
			} else {
				t.missing = append(t.missing, it.File.ID)
			}
		}
		targets[key] = t
	}
	for _, key := range keys {
		t := targets[key]
		if len(t.missing) > 0 {
			if e = sp.ReceiveShare(ctx, ref, t.missing, t.id); e != nil {
				return Plan{}, fmt.Errorf("share receive stopped; recheck destination before retrying: %w", e)
			}
		}
		var verified bool
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
					return Plan{}, ctx.Err()
				case <-time.After(time.Second):
				}
			}
			rows, e := d.List(ctx, t.id)
			if e != nil {
				return Plan{}, e
			}
			named := map[string][]drive.Entry{}
			for _, row := range rows {
				named[row.Name] = append(named[row.Name], row)
			}
			verified = true
			for _, n := range groups[key] {
				old := named[p.Items[n].File.Name]
				if len(old) != 1 || !sameContent(p.Items[n].File, old[0]) {
					verified = false
					break
				}
				result.Items[n].File = old[0]
			}
			if verified {
				break
			}
		}
		if !verified {
			return Plan{}, errors.New("transfer not verified; inspect destination before retrying")
		}
	}
	result.SourceKind = "received"
	result.SourceID = root
	return result, nil
}
