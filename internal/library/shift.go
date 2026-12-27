package library

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var daysRE = regexp.MustCompile(`^([+-]?)(\d{1,5})d(.*)$`)

// ParseShift reads a Go duration with optional leading days, such as -2d3h.
func ParseShift(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	var total time.Duration
	rest, sign := s, time.Duration(1)
	if m := daysRE.FindStringSubmatch(s); m != nil {
		days, _ := strconv.Atoi(m[2])
		total = time.Duration(days) * 24 * time.Hour
		if m[1] == "-" {
			sign = -1
		}
		rest = m[3]
		if strings.HasPrefix(rest, "-") || strings.HasPrefix(rest, "+") {
			return 0, fmt.Errorf("cannot read shift %q", s)
		}
	}
	if rest != "" {
		more, err := time.ParseDuration(rest)
		if err != nil {
			return 0, fmt.Errorf("cannot read shift %q; try 1h, -30m or 365d", s)
		}
		total += more
	}
	return sign * total, nil
}
