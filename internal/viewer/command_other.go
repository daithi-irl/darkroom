//go:build !darwin

package viewer

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// New returns the viewer for this platform. With a command, such as "feh" or
// "mpv --pause", the tool runs it with the files added and can close it again.
// Without one it uses the desktop's default app, which it cannot close.
func New(command string) Viewer { return &external{args: strings.Fields(command)} }

type external struct {
	args []string
	mu   sync.Mutex
	runs []run
}

type run struct {
	paths []string
	cmd   *exec.Cmd
	done  chan struct{}
}

func (c *external) Open(paths ...string) error {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return err
		}
	}
	if len(paths) == 0 {
		return nil
	}
	if len(c.args) == 0 {
		for _, p := range paths {
			if out, err := exec.Command("xdg-open", p).CombinedOutput(); err != nil {
				return fmt.Errorf("xdg-open: %w: %s (set PHOTO_VIEWER to choose an app)", err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
	cmd := exec.Command(c.args[0], append(c.args[1:len(c.args):len(c.args)], paths...)...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("PHOTO_VIEWER: %w", err)
	}
	r := run{paths, cmd, make(chan struct{})}
	go func() { cmd.Wait(); close(r.done) }()
	c.mu.Lock()
	c.runs = append(c.runs, r)
	c.mu.Unlock()
	return nil
}

// Close ends each app that is showing any of the files.
func (c *external) Close(paths ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	want := map[string]bool{}
	for _, p := range paths {
		want[p] = true
	}
	var kept []run
	var errs []error
	for _, r := range c.runs {
		hit := false
		for _, p := range r.paths {
			hit = hit || want[p]
		}
		if !hit {
			kept = append(kept, r)
			continue
		}
		r.cmd.Process.Signal(os.Interrupt)
		select {
		case <-r.done:
		case <-time.After(2 * time.Second):
			if err := r.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				errs = append(errs, err)
			}
			<-r.done
		}
	}
	c.runs = kept
	return errors.Join(errs...)
}
