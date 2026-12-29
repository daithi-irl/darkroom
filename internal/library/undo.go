package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"darkroom/internal/inbox"
	"darkroom/internal/media"
)

// ErrNothingToUndo means the journal has no batch left to undo.
var ErrNothingToUndo = errors.New("nothing to undo")

// LostError lists originals that could not go back to the inbox, because they
// are no longer in the trash folder. Everything else was undone.
type LostError struct{ Files []string }

func (e *LostError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "undone, but these are no longer in the trash folder, so they are not back in the inbox:")
	for i, f := range e.Files {
		if i == 10 {
			fmt.Fprintf(&b, "\n  ... and %d more", len(e.Files)-i)
			break
		}
		fmt.Fprintf(&b, "\n  %s", f)
	}
	return b.String()
}

// Undo reverses the latest batch. Originals go back to the inbox and library
// copies move to the trash folder; nothing is deleted. If it is interrupted,
// running it again carries on. want, if set, must be the latest batch's ID.
// The error is a LostError, ErrPeopleEdited or both if all that could be undone was.
func Undo(library, trash, want string) (Batch, error) {
	s, err := openSession(library)
	if err != nil {
		return Batch{}, err
	}
	defer s.close()
	history, err := History(library)
	if err != nil {
		return Batch{}, err
	}
	if len(history) == 0 {
		return Batch{}, ErrNothingToUndo
	}
	b := history[len(history)-1]
	if want != "" && b.ID != want {
		return Batch{}, errors.New("something else has changed the library since; use darkroom undo")
	}
	var edited error
	for i := len(b.Records) - 1; i >= 0; i-- {
		if b.Records[i].Op == opPeople {
			if err := s.restorePeople(library, b.Records[i]); errors.Is(err, ErrPeopleEdited) {
				edited = err
			} else if err != nil {
				return b, err
			}
			continue
		}
		if err := s.reverse(b.Records[i], library, trash); err != nil {
			return b, err
		}
	}
	var lost []string
	for _, r := range b.Records {
		if r.Op != opSetAside {
			continue
		}
		if back, err := exists(r.From); err != nil {
			return b, err
		} else if !back {
			lost = append(lost, r.From)
		}
	}
	if err := s.log(opUndone, b.ID, "", ""); err != nil {
		return b, err
	}
	if len(lost) > 0 {
		return b, errors.Join(&LostError{lost}, edited)
	}
	return b, edited
}

func (s *session) reverse(r Record, library, trash string) error {
	there, err := exists(r.To)
	if err != nil {
		return err
	}
	back, err := exists(r.From)
	if err != nil {
		return err
	}
	switch r.Op {
	case opSetAside:
		if !there {
			// Already restored, or the trash was emptied. In the second case
			// the library copy, reversed later, is what goes back; Undo checks
			// at the end that something did.
			return nil
		}
		return s.putBack(r.To, r.From, back)
	case opRenamed:
		if !there {
			if back {
				return nil
			}
			return fmt.Errorf("%s is no longer there", r.To)
		}
		if err := s.putBack(r.To, r.From, back); err != nil {
			return err
		}
	case opCopied:
		if !there {
			if back {
				return nil
			}
			return fmt.Errorf("%s has been moved or renamed since, and the original is gone; nothing more was undone", r.To)
		}
		sum, err := inbox.HashFile(r.To)
		if err != nil {
			return err
		}
		if !back { // the trash was emptied, so this is the only copy left
			if err := s.putBack(r.To, r.From, false); err != nil {
				return err
			}
			break
		}
		if sum != r.SHA256 {
			return fmt.Errorf("%s has been edited since it was filed, so it was left alone", r.To)
		}
		// Only give up the library copy if the original really is back.
		if orig, err := inbox.HashFile(r.From); err != nil {
			return err
		} else if orig != r.SHA256 {
			return fmt.Errorf("cannot restore %s: a different file with that name is there now", r.From)
		}
		f, err := statFile(r.To)
		if err != nil {
			return err
		}
		if _, err := s.move(f, filepath.Join(trash, "undone", filepath.Base(r.To))); err != nil {
			return err
		}
	default:
		return fmt.Errorf("cannot undo %q; was this made by a newer version?", r.Op)
	}
	tidy(filepath.Dir(r.To), library)
	return nil
}

// tidy removes a folder in the library that was left empty, and then any above
// it. Remove refuses if anything is inside.
func tidy(dir, library string) {
	for ; dir != library && len(dir) > len(library); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
}

func (s *session) putBack(from, to string, taken bool) error {
	if taken {
		return fmt.Errorf("cannot restore %s: a file with that name is there now", to)
	}
	f, err := statFile(from)
	if err != nil {
		return err
	}
	_, err = s.move(f, to)
	return err
}

func statFile(p string) (media.File, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return media.File{}, err
	}
	return media.File{Path: p, Kind: media.KindOf(p), Size: info.Size(), ModTime: info.ModTime()}, nil
}

func exists(p string) (bool, error) {
	_, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
