package inbox

import (
	"slices"
	"time"

	"darkroom/internal/filename"
	"darkroom/internal/place"
)

// DefaultGap is the quiet time that separates two events.
const DefaultGap = 6 * time.Hour

// maxJump is the distance, in km, that separates two events.
const maxJump = 50

// Group is a set of photos that look like one event.
type Group struct {
	Units       []*Unit
	Uncertain   bool // the dates are weak guesses
	HasLocation bool
	Lat, Lon    float64 // of the first located photo
}

// First and Last give the date range.
func (g *Group) First() filename.Date { return g.Units[0].Taken.Date }
func (g *Group) Last() filename.Date {
	last := g.First()
	for _, u := range g.Units { // day-only photos may follow the timed ones
		if u.Taken.Date.HasTime == last.HasTime {
			last = u.Taken.Date
		}
	}
	return last
}

// GroupUnits splits units, already in date order, into likely events.
func GroupUnits(units []*Unit, gap time.Duration) []*Group {
	var timed, dated, unsure []*Unit
	for _, u := range units {
		switch {
		case u.Taken.Confirm: // often the day of a bulk copy, so kept apart
			unsure = append(unsure, u)
		case u.Taken.Date.HasTime:
			timed = append(timed, u)
		default:
			dated = append(dated, u)
		}
	}
	groups := split(timed, gap)

	// Photos with only a day join an event on that day, if there is one.
	for _, u := range dated {
		d := u.Taken.Date
		i := slices.IndexFunc(groups, func(g *Group) bool {
			if !g.First().HasTime { // a group made just for this date
				return g.First() == d
			}
			return d.Day != 0 && slices.ContainsFunc(g.Units, func(o *Unit) bool {
				od := o.Taken.Date
				return od.Year == d.Year && od.Month == d.Month && od.Day == d.Day
			})
		})
		if i >= 0 {
			groups[i].Units = append(groups[i].Units, u)
		} else {
			groups = append(groups, &Group{Units: []*Unit{u}})
		}
	}
	for _, g := range split(unsure, gap) {
		g.Uncertain = true
		groups = append(groups, g)
	}
	for _, g := range groups {
		for _, u := range g.Units {
			if lat, lon, ok := u.Location(); ok {
				g.HasLocation, g.Lat, g.Lon = true, lat, lon
				break
			}
		}
	}
	slices.SortStableFunc(groups, func(a, b *Group) int {
		return a.First().Wall().Compare(b.First().Wall())
	})
	return groups
}

func split(units []*Unit, gap time.Duration) []*Group {
	var groups []*Group
	var prev time.Time
	var lat, lon float64
	located := false
	for _, u := range units {
		at := u.Taken.Date.Wall()
		la, lo, ok := u.Location()
		jumped := ok && located && place.Distance(lat, lon, la, lo) > maxJump
		if len(groups) == 0 || at.Sub(prev) > gap || jumped {
			groups = append(groups, &Group{})
			located = false
		}
		g := groups[len(groups)-1]
		g.Units = append(g.Units, u)
		prev = at
		if ok {
			lat, lon, located = la, lo, true
		}
	}
	return groups
}
