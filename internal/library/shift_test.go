package library

import (
	"testing"
	"time"
)

func TestParseShift(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"": 0, "1h": time.Hour, "-30m": -30 * time.Minute, "2d": 48 * time.Hour, "-2d3h": -51 * time.Hour, "+1d": 24 * time.Hour,
	} {
		if got, err := ParseShift(in); err != nil || got != want {
			t.Errorf("ParseShift(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"soon", "1d-2h", "5", "1y"} {
		if got, err := ParseShift(bad); err == nil {
			t.Errorf("ParseShift(%q) = %v, want an error", bad, got)
		}
	}
}
