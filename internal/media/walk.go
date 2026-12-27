// Package media finds photos and videos and reads when and where they were taken.
package media

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// Kind says how a file is treated.
type Kind int

const (
	Other Kind = iota
	Photo
	Video
)

var kinds = map[string]Kind{}

func init() {
	for _, e := range strings.Fields("jpg jpeg heic heif hif avif png gif webp tif tiff bmp dng cr2 cr3 crw nef nrw arw srf sr2 raf orf rw2 pef srw") {
		kinds[e] = Photo
	}
	for _, e := range strings.Fields("mov mp4 m4v avi 3gp 3g2 mkv mts m2ts mpg mpeg wmv webm") {
		kinds[e] = Video
	}
}

// appLibraries are folders that belong to an app, which moving files would
// damage. An album such as "st. mary's library" is not one.
var appLibraries = map[string]bool{
	".photoslibrary": true, ".photolibrary": true, ".migratedphotolibrary": true,
	".aplibrary": true, ".migratedaplibrary": true, ".imovielibrary": true, ".lrlibrary": true,
}

// KindOf decides from the file extension.
func KindOf(path string) Kind {
	return kinds[strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))]
}

// File is one photo or video on disk.
type File struct {
	Path    string
	Kind    Kind
	Size    int64
	ModTime time.Time
}

// Listing is the result of Walk.
type Listing struct {
	Files    []File
	Others   []string // visible files that are not photos or videos
	Problems []string // things that were skipped and why
}

// Walk lists a directory tree. It never follows symlinks and never looks
// inside app-managed photo libraries.
func Walk(root string) (Listing, error) {
	var l Listing
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		skip := func(why string) { l.Problems = append(l.Problems, fmt.Sprintf("%s: %s", p, why)) }
		if err != nil {
			if p == root {
				return err
			}
			skip(err.Error())
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			switch {
			case p == root:
				return nil
			case strings.HasPrefix(name, "."):
				return fs.SkipDir
			case appLibraries[strings.ToLower(filepath.Ext(name))]:
				skip("app-managed library; export its photos instead")
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			if strings.HasSuffix(name, ".icloud") {
				skip("not downloaded from iCloud yet")
			}
			return nil
		}
		kind := KindOf(p)
		if !d.Type().IsRegular() {
			if kind != Other {
				skip("not a regular file (a link?)")
			}
			return nil
		}
		if kind == Other {
			l.Others = append(l.Others, p)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			skip(err.Error())
			return nil
		}
		switch {
		case info.Size() == 0:
			skip("empty file")
		case strings.ContainsAny(p, "\r\n"):
			skip("line break in its name; rename it first")
		default:
			l.Files = append(l.Files, File{p, kind, info.Size(), info.ModTime()})
		}
		return nil
	})
	return l, err
}
