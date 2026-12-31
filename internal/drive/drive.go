// Package drive isolates the storage vendor from media-library policy.
package drive

import "context"

type Entry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ParentID  string `json:"parent_id"`
	Directory bool   `json:"directory"`
	PlayID    string `json:"play_id,omitempty"`
}

// Provider operates solely on files the caller is authorized to access.
// PlayID is opaque and remains stable when supported by the provider.
type Provider interface {
	List(context.Context, string) ([]Entry, error)
	MakeDir(context.Context, string, string) (string, error)
	Move(context.Context, []string, string) error
	Rename(context.Context, string, string) error
	Resolve(context.Context, string, string) (string, error)
}
