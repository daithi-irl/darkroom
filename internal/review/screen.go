package review

import (
	"sync"

	"darkroom/internal/viewer"
)

// screen keeps the viewer app in step with the photo being reviewed. Its
// methods run in the background, so a quick "next, next" skips the middle one.
type screen struct {
	v      viewer.Viewer // nil turns viewing off
	mu     sync.Mutex
	shown  []string
	seqMu  sync.Mutex
	latest int
}

// next marks a new request, making earlier ones out of date.
func (s *screen) next() int {
	s.seqMu.Lock()
	defer s.seqMu.Unlock()
	s.latest++
	return s.latest
}

func (s *screen) stale(seq int) bool {
	s.seqMu.Lock()
	defer s.seqMu.Unlock()
	return seq != s.latest
}

// show replaces what is on screen; add keeps it and shows more.
func (s *screen) show(seq int, paths []string, add bool) error {
	if s.v == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stale(seq) {
		return nil
	}
	if !add {
		if err := s.closeAll(); err != nil {
			return err
		}
	}
	if len(paths) == 0 {
		return nil
	}
	s.shown = append(s.shown, paths...) // even if opening fails part way
	return s.v.Open(paths...)
}

func (s *screen) clear() error {
	if s.v == nil {
		return nil
	}
	s.next()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeAll()
}

func (s *screen) closeAll() error {
	if len(s.shown) == 0 {
		return nil
	}
	if err := s.v.Close(s.shown...); err != nil {
		return err
	}
	s.shown = nil
	return nil
}
