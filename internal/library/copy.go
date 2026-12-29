package library

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"darkroom/internal/inbox"
	"darkroom/internal/media"
)

// Importer carries out a plan.
type Importer struct {
	Inbox, Trash, Library string
	Report                func(Entry) // called after each unit is done
	Stop                  func() bool // checked between units; may be nil
	Batch                 string      // set by Run; identifies the work for Undo
	People                PeopleEdit  // made by Run once something is filed; may be nil

	*session
	// tamper lets tests damage a copy before it is checked.
	tamper func(path string)
}

// start opens the library for changes; the caller must close the session.
func (im *Importer) start() error {
	root, err := filepath.EvalSymlinks(im.Inbox)
	if err != nil {
		return err
	}
	im.Inbox = root
	im.session, err = openSession(im.Library)
	if err != nil {
		return err
	}
	im.Batch = im.batch
	return nil
}

// Run files each entry in turn and stops at the first problem. Every step can
// be repeated safely: if a run is cut short after a copy was filed, the next
// one sees the original is already in the library and just sets it aside.
func (im *Importer) Run(plan []Entry) (done int, err error) {
	if err := im.start(); err != nil {
		return 0, err
	}
	defer im.close()
	for _, e := range plan {
		if im.Stop != nil && im.Stop() {
			break
		}
		if err := im.file(e); err != nil {
			return done, fmt.Errorf("%s: %w", filepath.Base(e.Unit.Items[0].Path), err)
		}
		done++
		if im.Report != nil {
			im.Report(e)
		}
		if done == 1 && im.People != nil {
			if err := im.editPeople(im.Library, im.People); err != nil {
				return done, err
			}
		}
	}
	return done, nil
}

// Reject sets units aside without filing them.
func (im *Importer) Reject(units []*inbox.Unit) (done int, err error) {
	if err := im.start(); err != nil {
		return 0, err
	}
	defer im.close()
	for _, u := range units {
		for _, it := range u.Items {
			for _, f := range append([]media.File{it.File}, it.Dups...) {
				if err := im.setAside(f); err != nil {
					return done, err
				}
			}
		}
		done++
	}
	return done, nil
}

// file handles one unit: copy and check every part, put them all in place,
// and only then move the originals.
func (im *Importer) file(e Entry) error {
	type copied struct{ tmp, sum string }
	copies := make([]copied, len(e.Unit.Items))
	defer func() {
		for _, c := range copies {
			if c.tmp != "" {
				os.Remove(c.tmp)
			}
		}
	}()
	for i, it := range e.Unit.Items {
		if e.Dst[i] == "" {
			continue
		}
		tmp, sum, err := copyChecked(it.File, im.tmpDir, im.tamper)
		if err != nil {
			return err
		}
		copies[i] = copied{tmp, sum}
	}
	for i, it := range e.Unit.Items {
		if e.Dst[i] == "" {
			continue
		}
		if err := publish(copies[i].tmp, e.Dst[i]); err != nil {
			return err
		}
		it.InLibrary = append([]string{e.Dst[i]}, it.InLibrary...) // so that planning again does not file it twice
		if err := im.log("copied", it.Path, e.Dst[i], copies[i].sum); err != nil {
			return err
		}
	}
	for i, it := range e.Unit.Items {
		kept := it.InLibrary
		if e.Dst[i] != "" {
			kept = []string{e.Dst[i]}
		}
		if !slices.ContainsFunc(kept, func(p string) bool {
			info, err := os.Stat(p)
			return err == nil && info.Size() == it.Size
		}) {
			return fmt.Errorf("the library copy %s is missing or changed, so the original was left alone", strings.Join(kept, " or "))
		}
		for _, f := range append([]media.File{it.File}, it.Dups...) {
			if err := im.setAside(f); err != nil {
				return err
			}
		}
	}
	return nil
}

func unchanged(f media.File) error {
	info, err := os.Lstat(f.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != f.Size || !info.ModTime().Equal(f.ModTime) {
		return fmt.Errorf("%s changed while importing; run the command again", f.Path)
	}
	return nil
}

// copyChecked copies a file next to the library, then reads the copy back
// from disk and compares it with what was read from the original. The copy is
// no more widely readable than the original.
func copyChecked(f media.File, tmpDir string, tamper func(string)) (tmp, sum string, err error) {
	if err := unchanged(f); err != nil {
		return "", "", err
	}
	src, err := os.Open(f.Path)
	if err != nil {
		return "", "", err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return "", "", err
	}
	dst, err := os.CreateTemp(tmpDir, ".copy-*")
	if err != nil {
		return "", "", err
	}
	tmp = dst.Name()
	defer func() {
		dst.Close()
		if err != nil {
			os.Remove(tmp)
		}
	}()
	noCache(dst)
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, h), src); err != nil {
		return "", "", err
	}
	if err := errors.Join(dst.Chmod(info.Mode().Perm()|0o600), dst.Sync(), dst.Close()); err != nil {
		return "", "", err
	}
	if tamper != nil {
		tamper(tmp)
	}
	sum = hex.EncodeToString(h.Sum(nil))
	back, err := os.Open(tmp)
	if err != nil {
		return "", "", err
	}
	defer back.Close()
	noCache(back)
	check := sha256.New()
	if _, err := io.Copy(check, back); err != nil {
		return "", "", err
	}
	if hex.EncodeToString(check.Sum(nil)) != sum {
		return "", "", errors.New("the copy does not match the original, so it was discarded")
	}
	if err := os.Chtimes(tmp, f.ModTime, f.ModTime); err != nil {
		return "", "", err
	}
	return tmp, sum, unchanged(f)
}

// publish gives a checked copy its final name and never replaces a file.
func publish(tmp, dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// A hard link fails if the name exists, with no gap for a race.
	err := os.Link(tmp, dst)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", dst)
	}
	if err != nil { // exFAT and some network drives have no hard links
		if err := moveNew(tmp, dst); err != nil {
			return err
		}
	}
	// Record the new name on disk before the original moves.
	if d, err := os.Open(dir); err == nil {
		d.Sync() // not supported everywhere; the file itself is already synced
		d.Close()
	}
	return nil
}

// moveNew renames without replacing an existing file.
func moveNew(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("%s already exists", to)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(from, to)
}

// setAside moves an inbox file to the trash folder, keeping its subfolder.
func (im *Importer) setAside(f media.File) error {
	if err := unchanged(f); err != nil {
		return err
	}
	rel, err := filepath.Rel(im.Inbox, f.Path)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("%s is not in the inbox", f.Path)
	}
	to, err := im.move(f, filepath.Join(im.Trash, rel))
	if err != nil {
		return err
	}
	return im.log("set-aside", f.Path, to, "")
}

// move moves a file, adding a number if the name is taken, and returns where
// it went. It works between disks.
func (s *session) move(f media.File, to string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(to)
	for n, base := 2, strings.TrimSuffix(to, ext); ; n++ {
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
		to = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	err := moveNew(f.Path, to)
	if errors.Is(err, syscall.EXDEV) {
		err = s.moveAcross(f, to)
	}
	return to, err
}

// moveAcross moves a file to another disk: copy, check, then remove.
func (s *session) moveAcross(f media.File, to string) error {
	tmp, _, err := copyChecked(f, filepath.Dir(to), nil)
	if err != nil {
		return err
	}
	if err := publish(tmp, to); err != nil {
		os.Remove(tmp)
		return err
	}
	os.Remove(tmp) // already gone if it was renamed
	return os.Remove(f.Path)
}
