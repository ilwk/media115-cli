// Package drive isolates the storage vendor from media-library policy.
package drive

import "context"

type Entry struct {
	Size      int64  `json:"size,omitempty"`
	SHA1      string `json:"sha1,omitempty"`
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

// ShareRef is an explicit authorized share; credentials are not written to plans.
type ShareRef struct {
	URL      string `json:"url"`
	Password string `json:"password,omitempty"`
}

// ShareProvider is optional; a provider without this capability cannot receive shares.
type ShareProvider interface {
	ListShare(context.Context, ShareRef, string) ([]Entry, error)
	ReceiveShare(context.Context, ShareRef, []string, string) error
}
