//go:build !darwin

package viewer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommandViewer(t *testing.T) {
	d := t.TempDir()
	a, script := filepath.Join(d, "a b.jpg"), filepath.Join(d, "view.sh")
	os.WriteFile(a, []byte("x"), 0o644)
	os.WriteFile(script, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755)
	v := New(script).(*external)
	if err := v.Open(a); err != nil {
		t.Fatal(err)
	}
	r := v.runs[0]
	if err := v.Close(a); err != nil || len(v.runs) != 0 {
		t.Fatal(err, v.runs)
	}
	select {
	case <-r.done:
	default:
		t.Error("viewer is still running")
	}
	if err := v.Open(filepath.Join(d, "missing.jpg")); err == nil {
		t.Error("opening a missing file should fail")
	}
}
