package library

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ilwk/strm-go/internal/drive"
)

var shaPattern = regexp.MustCompile(`(?i)^[0-9a-f]{40}$`)

func sameContent(a, b drive.Entry) bool {
	return !b.Directory && a.Size > 0 && a.Size == b.Size && shaPattern.MatchString(a.SHA1) && strings.EqualFold(a.SHA1, b.SHA1) && b.PlayID != ""
}

// Receive reuses verified copies and returns a plan containing owned file IDs.
func Receive(ctx context.Context, d drive.Provider, sp drive.ShareProvider, ref drive.ShareRef, p Plan, dest Destination) (Plan, error) {
	if p.SourceKind != "share" || p.SourceID == "" || len(p.Items) == 0 {
		return Plan{}, errors.New("a share plan is required")
	}
	files, err := ScanShare(ctx, sp, ref, p.SourceID)
	if err != nil {
		return Plan{}, err
	}
	category, batches, err := p.prepare(ctx, d, dest, files)
	if err != nil {
		return Plan{}, err
	}
	result := p
	result.Items = slices.Clone(p.Items)
	for _, b := range batches {
		if len(b.pending) > 0 {
			if err := sp.ReceiveShare(ctx, ref, b.pending, b.folder); err != nil {
				return Plan{}, fmt.Errorf("share receive stopped; recheck destination before retrying: %w", err)
			}
		}
		if err := b.verifyReceived(ctx, d, p.Items, result.Items); err != nil {
			return Plan{}, err
		}
	}
	result.SourceKind = "received"
	result.SourceID = category
	return result, nil
}

// The listing can lag behind a successful transfer. Retry only reads.
func (b batch) verifyReceived(ctx context.Context, d drive.Provider, source, result []Item) error {
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		rows, err := d.List(ctx, b.folder)
		if err != nil {
			return err
		}
		named := byName(rows)
		verified := true
		for _, i := range b.indexes {
			f := source[i].File
			old := named[f.Name]
			if len(old) != 1 || !sameContent(f, old[0]) {
				verified = false
				break
			}
			result[i].File = old[0]
		}
		if verified {
			return nil
		}
	}
	return errors.New("transfer not verified; inspect destination before retrying")
}
