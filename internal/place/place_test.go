package place

import (
	"strings"
	"testing"
)

func TestNearest(t *testing.T) {
	for want, at := range map[string][2]float64{
		"pompei italy":      {40.7497, 14.4869},
		"reykjavík iceland": {64.1466, -21.9426},
		"singapore":         {1.2897, 103.8501},
		"":                  {0, -30}, // mid-Atlantic
	} {
		p, ok := Nearest(at[0], at[1])
		got := ""
		if ok {
			got = strings.Join(p.Tags(), " ")
		}
		if got != want {
			t.Errorf("Nearest(%v) = %q, want %q", at, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	for name, country := range map[string]string{"London": "GB", "london, canada": "CA", "new york city": "US", "Dublin": "IE"} {
		if p, ok := Find(name); !ok || p.Country != country {
			t.Errorf("Find(%q) = %+v, %v", name, p, ok)
		}
	}
	if p, ok := Find("nowhere at all"); ok {
		t.Errorf("found %+v", p)
	}
}

func TestEveryCountryHasATag(t *testing.T) {
	for _, p := range load() {
		if tag := CountryTag(p.Country); tag == "" || strings.ContainsAny(tag, "() ") {
			t.Fatalf("%s: %q", p.Country, tag)
		}
	}
}

func BenchmarkNearest(b *testing.B) {
	load()
	for b.Loop() {
		nearest(40.7497, 14.4869)
	}
}
