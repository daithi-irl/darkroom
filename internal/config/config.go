// Package config is the only place that reads the tool's settings.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The environment variables that hold each directory.
const (
	InboxVar   = "PHOTO_INBOX"
	TrashVar   = "PHOTO_TRASH"
	LibraryVar = "PHOTO_LIBRARY"
)

// Vars lists every setting in display order.
var Vars = []string{InboxVar, TrashVar, LibraryVar}

// Config maps each variable that is set to an absolute path without symlinks.
type Config struct{ dirs map[string]string }

// Dir returns the directory for a variable, or "" if it is not set.
func (c Config) Dir(name string) string { return c.dirs[name] }

// Load reads and checks the settings. getenv is normally os.Getenv.
// Unset variables are allowed here; commands call Require for what they need.
func Load(getenv func(string) string) (Config, error) {
	c := Config{dirs: map[string]string{}}
	var errs []error
	for _, name := range Vars {
		raw := getenv(name)
		if strings.TrimSpace(raw) == "" {
			continue
		}
		dir, err := expand(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		if info, err := os.Stat(dir); err == nil && !info.IsDir() {
			errs = append(errs, fmt.Errorf("%s: %s is not a directory", name, dir))
			continue
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		c.dirs[name] = resolve(dir) // a folder listing does not follow a link
	}
	for i, a := range Vars {
		for _, b := range Vars[i+1:] {
			if err := checkSeparate(a, c.dirs[a], b, c.dirs[b]); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return c, errors.Join(errs...)
}

// Require reports every named variable that is not set.
func (c Config) Require(names ...string) error {
	var missing []string
	for _, n := range names {
		if c.dirs[n] == "" {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("not set: %s", strings.Join(missing, ", "))
	}
	return nil
}

// Missing returns the variables whose directory does not exist yet.
func (c Config) Missing() []string {
	var out []string
	for _, n := range Vars {
		if d := c.dirs[n]; d != "" {
			if _, err := os.Stat(d); errors.Is(err, fs.ErrNotExist) {
				out = append(out, n)
			}
		}
	}
	return out
}

// expand handles a leading ~, which shells leave alone inside quotes.
func expand(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[1:])
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("%q must be a full path, starting with / or ~/", p)
	}
	return filepath.Clean(p), nil
}

func checkSeparate(aName, a, bName, b string) error {
	if a == "" || b == "" {
		return nil
	}
	aHasB, bHasA := contains(a, b), contains(b, a)
	switch {
	case aHasB && bHasA:
		return fmt.Errorf("%s and %s are the same directory: %s", aName, bName, a)
	case aHasB:
		return fmt.Errorf("%s (%s) is inside %s (%s)", bName, b, aName, a)
	case bHasA:
		return fmt.Errorf("%s (%s) is inside %s (%s)", aName, a, bName, b)
	}
	return nil
}

// contains reports whether child is parent or lies below it. Symlinks are
// resolved, and case is ignored because macOS disks normally ignore it.
func contains(parent, child string) bool {
	parent, child = resolve(parent), resolve(child)
	for {
		if strings.EqualFold(parent, child) {
			return true
		}
		up := filepath.Dir(child)
		if up == child {
			return false
		}
		child = up
	}
}

// resolve follows symlinks in the part of the path that exists.
func resolve(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	up := filepath.Dir(p)
	if up == p {
		return p
	}
	return filepath.Join(resolve(up), filepath.Base(p))
}
