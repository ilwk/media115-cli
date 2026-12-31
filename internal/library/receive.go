package library

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ilwk/strm-go/internal/drive"
)

var shaPattern = regexp.MustCompile(`(?i)^[0-9a-f]{40}$`)

func validShareContent(f drive.Entry) bool { return shaPattern.MatchString(f.SHA1) && f.Size > 0 }

// ValidateShareTransfer checks the reviewed plan before exposing a confirm action.
func (p Plan) ValidateShareTransfer() error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p.SourceKind != "share" {
		return errors.New("a share plan is required")
	}
	for _, item := range p.Items {
		if !validShareContent(item.File) {
			return errors.New("share lacks file hash/size; cannot verify transfer safely")
		}
	}
	return nil
}

func sameContent(a, b drive.Entry) bool {
	return !b.Directory && b.ID != "" && validShareContent(a) && a.Size == b.Size && strings.EqualFold(a.SHA1, b.SHA1) && b.PlayID != ""
}

// Receive reuses verified copies and returns a plan containing owned file IDs.
func Receive(ctx context.Context, d drive.Provider, sp drive.ShareProvider, ref drive.ShareRef, p Plan, root string) (Plan, error) {
	if err := p.Validate(); err != nil {
		return Plan{}, err
	}
	if p.SourceKind != "share" {
		return Plan{}, errors.New("a share plan is required")
	}
	if root == "" || root == "0" {
		return Plan{}, errors.New("invalid destination root")
	}
	files, err := ScanShare(ctx, sp, ref, p.SourceID)
	if err != nil {
		return Plan{}, err
	}
	category, batches, err := p.prepare(ctx, d, root, files)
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
	err := retryRead(ctx, func() (bool, error) {
		rows, err := d.List(ctx, b.folder)
		if err != nil {
			return false, err
		}
		named := byName(rows)
		for _, i := range b.indexes {
			f := source[i].File
			old := named[f.Name]
			if len(old) != 1 || !sameContent(f, old[0]) {
				return false, nil
			}
			result[i].File = old[0]
		}
		return true, nil
	})
	if err != nil {
		return fmt.Errorf("transfer not verified; inspect destination before retrying: %w", err)
	}
	return nil
}
