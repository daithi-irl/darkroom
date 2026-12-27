// Package place turns coordinates into place names without going online.
//
// The data is a trimmed copy of cities1000 from GeoNames (geonames.org),
// licensed under CC BY 4.0: https://creativecommons.org/licenses/by/4.0/
package place

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"darkroom/internal/filename"
)

//go:embed places.tsv.gz
var packed []byte

// Place is a town or city.
type Place struct {
	Name, Country string // Country is a two-letter code
	Lat, Lon      float64
	Population    int
}

// maxKm is how far away the nearest town may be and still be suggested.
const maxKm = 30

var load = sync.OnceValue(func() []Place {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		panic("damaged place list: " + err.Error()) // built in, so a build error
	}
	var out []Place
	in := bufio.NewScanner(z)
	for in.Scan() {
		f := strings.Split(in.Text(), "\t")
		if len(f) != 5 {
			continue
		}
		p := Place{Name: f[0], Country: f[3]}
		p.Lat, _ = strconv.ParseFloat(f[1], 64)
		p.Lon, _ = strconv.ParseFloat(f[2], 64)
		p.Population, _ = strconv.Atoi(f[4])
		out = append(out, p)
	}
	return out
})

var cache sync.Map // of [2]float64 to nearby

type nearby struct {
	p  Place
	ok bool
}

// Nearest returns the closest town, if there is one nearby. Answers are
// remembered, because the review screen asks each time it redraws.
func Nearest(lat, lon float64) (Place, bool) {
	at := [2]float64{lat, lon}
	if n, ok := cache.Load(at); ok {
		return n.(nearby).p, n.(nearby).ok
	}
	p, ok := nearest(lat, lon)
	cache.Store(at, nearby{p, ok})
	return p, ok
}

func nearest(lat, lon float64) (Place, bool) {
	var best Place
	bestKm := math.Inf(1)
	for _, p := range load() {
		if math.Abs(p.Lat-lat) > 0.5 { // about 55 km
			continue
		}
		if km := Distance(lat, lon, p.Lat, p.Lon); km < bestKm {
			best, bestKm = p, km
		}
	}
	return best, bestKm <= maxKm
}

// Find returns the largest place with this name. A country may follow a
// comma: "naples, italy".
func Find(name string) (Place, bool) {
	town, country, _ := strings.Cut(name, ",")
	want, err := filename.CleanWord("place", town)
	if err != nil {
		return Place{}, false
	}
	var land string
	if strings.TrimSpace(country) != "" {
		if land, err = filename.CleanWord("country", country); err != nil {
			return Place{}, false
		}
	}
	var best Place
	found := false
	for _, p := range load() {
		if found && p.Population <= best.Population {
			continue
		}
		if w, err := filename.CleanWord("place", p.Name); err != nil || w != want {
			continue
		}
		if land != "" && land != CountryTag(p.Country) && land != strings.ToLower(p.Country) {
			continue
		}
		best, found = p, true
	}
	return best, found
}

// Tags returns the place as suggested tags, such as pompei and italy.
func (p Place) Tags() []string {
	var out []string
	if w, err := filename.CleanWord("place", p.Name); err == nil {
		out = append(out, w)
	}
	if c := CountryTag(p.Country); c != "" && (len(out) == 0 || out[0] != c) {
		out = append(out, c)
	}
	return out
}

// Everyday names where the official one makes an awkward tag.
var short = map[string]string{
	"HK": "hong-kong", "MO": "macau", "MM": "myanmar", "PS": "palestine", "US": "usa", "GB": "uk",
	"CD": "dr-congo", "CG": "congo", "BA": "bosnia-and-herzegovina", "TR": "turkey",
}

// CountryTag returns a country code's name as a tag.
func CountryTag(code string) string {
	if s := short[code]; s != "" {
		return s
	}
	r, err := language.ParseRegion(code)
	if err != nil {
		return ""
	}
	w, err := filename.CleanWord("country", strings.NewReplacer("&", "and", "(", "", ")", "").Replace(display.English.Regions().Name(r)))
	if err != nil {
		return ""
	}
	return w
}

// Distance returns kilometres between two points.
func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	a := math.Pow(math.Sin(rad(lat2-lat1)/2), 2) +
		math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Pow(math.Sin(rad(lon2-lon1)/2), 2)
	return 2 * 6371 * math.Asin(math.Min(1, math.Sqrt(a)))
}
