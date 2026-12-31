package library

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// WriteSTRM refuses to overwrite unrelated files; os.Root confines paths to the output tree.
func WriteSTRM(root string, p Plan, base, secret, provider string) error {
	if e := p.ValidateSync(); e != nil {
		return e
	}
	if p.Drive != provider {
		return errors.New("plan drive mismatch; regenerate plan")
	}
	if _, e := PlaybackURL(base, secret, provider, p.Items[0].File.PlayID); e != nil {
		return e
	}
	if e := os.MkdirAll(root, 0755); e != nil {
		return e
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	for _, it := range p.Items {
		if it.File.PlayID == "" || !filepath.IsLocal(it.Relative) || filepath.Ext(it.Relative) != ".strm" {
			return errors.New("invalid relative STRM path")
		}
		link, e := PlaybackURL(base, secret, provider, it.File.PlayID)
		if e != nil {
			return e
		}
		if e = writeNew(r, it.Relative, []byte(link+"\n")); e != nil {
			return e
		}
	}
	tag := "movie"
	if p.Work.Type == "tv" {
		tag = "tvshow"
	}
	v := struct {
		XMLName xml.Name
		Title   string `xml:"title"`
		Year    string `xml:"year"`
		Plot    string `xml:"plot"`
		TMDB    string `xml:"tmdbid,omitempty"`
		Unique  struct {
			Source string `xml:"type,attr"`
			ID     string `xml:",chardata"`
		} `xml:"uniqueid"`
	}{XMLName: xml.Name{Local: tag}, Title: p.Work.Title, Year: p.Work.Year, Plot: p.Work.Overview}
	if p.Work.Source == "tmdb" {
		v.TMDB = p.Work.ID
	}
	v.Unique.Source = p.Work.Source
	v.Unique.ID = p.Work.ID
	b, e := xml.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return writeNew(r, filepath.Join(p.workDir(), tag+".nfo"), append([]byte(xml.Header), b...))
}
func writeNew(r *os.Root, path string, b []byte) error {
	if e := r.MkdirAll(filepath.Dir(path), 0755); e != nil {
		return e
	}
	if old, e := r.ReadFile(path); e == nil {
		if string(old) == string(b) {
			return nil
		}
		return fmt.Errorf("refusing to overwrite differing file: %s", path)
	} else if !errors.Is(e, fs.ErrNotExist) {
		return e
	}
	f, e := r.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if e != nil {
		return e
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil {
		_ = r.Remove(path)
		return werr
	}
	return cerr
}

// WritePoster adds a TMDB poster to the work folder without overwriting an existing poster.
func WritePoster(root string, p Plan, jpeg []byte) error {
	if len(jpeg) == 0 {
		return nil
	}
	if e := p.ValidateSync(); e != nil {
		return e
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	return writeNew(r, filepath.Join(p.workDir(), "poster.jpg"), jpeg)
}
