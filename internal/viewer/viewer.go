// Package viewer shows photos in a desktop app while the terminal keeps focus.
package viewer

// Viewer is implemented once per platform.
type Viewer interface {
	// Open shows the files and returns once they are on screen.
	Open(paths ...string) error
	// Close closes only these files. Call it before moving or renaming them.
	Close(paths ...string) error
}
