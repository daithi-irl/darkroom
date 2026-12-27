package main

import (
	"os"
	"strings"
	"testing"
)

func TestConfigOnlyCreatesWhenConfirmed(t *testing.T) {
	d := t.TempDir()
	env := map[string]string{"PHOTO_INBOX": d + "/inbox", "PHOTO_TRASH": d + "/2del", "PHOTO_LIBRARY": d + "/lib"}
	var out strings.Builder
	root := newRoot(func(k string) string { return env[k] }, nil)
	root.SetArgs([]string{"config"})
	root.SetOut(&out)
	// Yes, no, then end of input, which must count as no.
	root.SetIn(strings.NewReader("y\nn\n"))
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]bool{"/inbox": true, "/2del": false, "/lib": false} {
		if _, err := os.Stat(d + dir); (err == nil) != want {
			t.Errorf("%s exists = %v, want %v\n%s", dir, err == nil, want, out.String())
		}
	}
}
