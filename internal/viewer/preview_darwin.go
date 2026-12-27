package viewer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"darkroom/internal/media"
)

// New returns the viewer for this platform. command is only used on Linux.
func New(command string) Viewer { return mac{} }

// mac shows photos in Preview and videos in QuickTime Player.
type mac struct{}

func split(paths []string) (photos, videos []string) {
	for _, p := range paths {
		if media.KindOf(p) == media.Video {
			videos = append(videos, p)
		} else {
			photos = append(photos, p)
		}
	}
	return photos, videos
}

func (mac) Open(paths ...string) error {
	photos, videos := split(paths)
	return errors.Join(preview.open(photos), quicktime.open(videos))
}

func (mac) Close(paths ...string) error {
	photos, videos := split(paths)
	return errors.Join(preview.close(photos), quicktime.close(videos))
}

// app is a Mac app controlled with AppleScript. path is the AppleScript for
// the location of document d.
type app struct{ name, path string }

var (
	preview   = app{"Preview", "path of d"}
	quicktime = app{"QuickTime Player", "POSIX path of (file of d as alias)"}
)

const (
	openTimeout  = 10 * time.Second
	closeTimeout = 5 * time.Second
)

func (a app) open(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := []string{"-g", "-a", a.name} // -g leaves focus where it is
	want := map[string]bool{}
	for _, p := range paths {
		real, err := realPath(p)
		if err != nil {
			return err
		}
		want[key(real)] = true
		args = append(args, real)
	}
	if out, err := exec.Command("open", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("open %s: %w: %s", a.name, err, strings.TrimSpace(string(out)))
	}
	for deadline := time.Now().Add(openTimeout); ; time.Sleep(100 * time.Millisecond) {
		docs, err := a.documents()
		if err != nil {
			return err
		}
		shown := map[string]bool{}
		for _, d := range docs {
			if want[key(d.real)] {
				shown[key(d.real)] = true
			}
		}
		if len(shown) == len(want) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s showed %d of %d files; the rest may be unsupported", a.name, len(shown), len(want))
		}
	}
}

func (a app) close(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, p := range paths {
		want[key(lastPath(p))] = true
	}
	docs, err := a.documents()
	if err != nil {
		return err
	}
	var errs []error
	closing := map[string]bool{}
	for _, d := range docs {
		if !want[key(d.real)] {
			continue
		}
		closing[d.reported] = true
		out, err := a.script(closeScript, d.reported)
		if err != nil {
			errs = append(errs, err)
		} else if strings.TrimSpace(out) == "modified" {
			errs = append(errs, fmt.Errorf("%s has unsaved edits in %s, so it was left open", d.real, a.name))
		}
	}
	// QuickTime Player takes a moment to let go of a file.
	for deadline := time.Now().Add(closeTimeout); len(errs) == 0 && len(closing) > 0; time.Sleep(50 * time.Millisecond) {
		docs, err := a.documents()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(docs, func(d document) bool { return closing[d.reported] }) {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not close every file", a.name)
		}
	}
	return errors.Join(errs...)
}

// document pairs the path Preview reports with its resolved form. The two can
// differ: after a rename Preview says /tmp/x instead of /private/tmp/x.
type document struct{ reported, real string }

func (a app) documents() ([]document, error) {
	out, err := a.script(listScript)
	if err != nil {
		return nil, err
	}
	var docs []document
	for line := range strings.Lines(out) {
		p := strings.TrimRight(line, "\r\n")
		if p == "" {
			continue
		}
		docs = append(docs, document{p, lastPath(p)})
	}
	return docs, nil
}

// key makes paths comparable: Preview reports accents as separate characters.
func key(p string) string { return norm.NFC.String(p) }

// lastPath is realPath for a file that may have gone while its window stayed
// open, so that it can still be closed.
func lastPath(p string) string {
	if real, err := realPath(p); err == nil {
		return real
	}
	if dir, err := realPath(filepath.Dir(p)); err == nil {
		return filepath.Join(dir, filepath.Base(p))
	}
	return p
}

func realPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// The "is running" checks stop AppleScript from launching the app itself.
// APP and PATH are replaced with the app's values.
const listScript = `on run
	if application "APP" is not running then return ""
	set out to ""
	with timeout of 10 seconds
		tell application "APP"
			repeat with d in (get documents)
				try
					set out to out & (PATH as text) & linefeed
				end try
			end repeat
		end tell
	end timeout
	return out
end run`

const closeScript = `on run argv
	if application "APP" is not running then return ""
	with timeout of 10 seconds
		tell application "APP"
			repeat with d in (get documents)
				set p to ""
				try
					set p to (PATH as text)
				end try
				if p is (item 1 of argv) then
					try
						if modified of d then return "modified"
					end try
					close d saving no
					return ""
				end if
			end repeat
		end tell
	end timeout
	return ""
end run`

func (a app) script(src string, args ...string) (string, error) {
	src = strings.NewReplacer("APP", a.name, "PATH", "("+a.path+")").Replace(src)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript", append([]string{"-"}, args...)...)
	cmd.Stdin = strings.NewReader(src)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "-1743") {
			return "", fmt.Errorf("macOS blocked control of %s; allow it in System Settings > Privacy & Security > Automation", a.name)
		}
		if strings.Contains(msg, "-1712") {
			return "", fmt.Errorf("%s did not answer; macOS may be asking you to allow control of it", a.name)
		}
		return "", fmt.Errorf("control %s: %w: %s", a.name, err, msg)
	}
	return string(out), nil
}
