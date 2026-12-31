// Package metadata defines the storage-independent work metadata contract.
package metadata

import (
	"context"
	"strings"
)

type Work struct {
	Source    string `json:"provider"`
	ID        string `json:"id"`
	Type      string `json:"media_type"`
	Title     string `json:"title"`
	Year      string `json:"year"`
	Animation bool   `json:"animation,omitempty"`
	Overview  string `json:"overview,omitempty"`
	Poster    string `json:"poster_ref,omitempty"`
}

func (w Work) Display() string { return w.Title }
func (w Work) Category() string {
	if w.Animation {
		return "Anime"
	}
	if w.Type == "tv" {
		return "TV"
	}
	return "Movies"
}
func (w Work) Valid() bool {
	return w.Source != "" && w.ID != "" && strings.TrimSpace(w.Title) != "" && (w.Type == "movie" || w.Type == "tv")
}

type Provider interface {
	Search(context.Context, string) ([]Work, error)
	Details(context.Context, string, string) (Work, error)
	PosterImage(context.Context, string) ([]byte, error)
}
