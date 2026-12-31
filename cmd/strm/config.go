package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/ilwk/strm-go/internal/drive"
	"github.com/ilwk/strm-go/internal/search"
	"github.com/ilwk/strm-go/internal/tmdb"
)

// Each provider owns its credentials and cloud root. Local output, metadata
// and playback settings are shared. Plans record the selected drive kind.
type driveBinding struct {
	provider   drive.Provider
	root       string
	rootEnv    string
	configured bool
}

func newCLI() cli {
	cookie := strings.TrimSpace(os.Getenv("STRM_GO_115_COOKIE"))
	clientID := strings.TrimSpace(os.Getenv("STRM_GO_GUANGYA_CLIENT_ID"))
	token := strings.TrimSpace(os.Getenv("STRM_GO_GUANGYA_TOKEN"))
	drives := map[string]driveBinding{
		"115":     {drive.New115(cookie), strings.TrimSpace(os.Getenv("STRM_GO_115_ROOT")), "STRM_GO_115_ROOT", cookie != ""},
		"guangya": {drive.NewGuangya(clientID, token), strings.TrimSpace(os.Getenv("STRM_GO_GUANGYA_ROOT")), "STRM_GO_GUANGYA_ROOT", clientID != "" && token != ""},
	}
	selected := strings.TrimSpace(os.Getenv("STRM_GO_DEFAULT_DRIVE"))
	if selected == "" {
		selected = "115"
		if !drives["115"].configured && drives["guangya"].configured {
			selected = "guangya"
		}
	}
	return cli{drives: drives, defaultDrive: selected, metadata: tmdb.New(os.Getenv("TMDB_TOKEN")), search: search.NewPanSou(os.Getenv("PANSOU_URL"), os.Getenv("PANSOU_TOKEN"))}
}

func (c cli) binding(kind string) (driveBinding, error) {
	b, ok := c.drives[kind]
	if !ok {
		return b, fmt.Errorf("unknown drive %q", kind)
	}
	return b, nil
}

func (c cli) playbackProviders() map[string]drive.Provider {
	out := map[string]drive.Provider{}
	for kind, b := range c.drives {
		if b.configured {
			out[kind] = b.provider
		}
	}
	return out
}
