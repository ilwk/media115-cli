// Package search exposes candidate references. It never transfers or reads media files.
package search

import "context"

type Query struct {
	Keyword  string
	Provider string
}
type Candidate struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
	Password string `json:"password,omitempty"`
	Note     string `json:"note,omitempty"`
	Source   string `json:"source,omitempty"`
}
type Provider interface {
	Search(context.Context, Query) ([]Candidate, error)
}
