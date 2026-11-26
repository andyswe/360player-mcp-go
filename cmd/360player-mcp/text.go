package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// truncate cuts s to at most n runes, at a word boundary when possible.
func truncate(s string, n int) (string, bool) {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s, false
	}
	r := []rune(s)[:n]
	cut := string(r)
	if i := strings.LastIndexAny(cut, " \n"); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut) + " …", true
}

// matchesQuery reports whether text matches query (case-insensitive): query is one or
// more alternatives separated by "|", and an alternative matches when all its words occur.
// "inställd|ingen lektion" matches texts with "inställd", or with both "ingen" and "lektion".
func matchesQuery(text, query string) bool {
	t := strings.ToLower(text)
	for _, alt := range strings.Split(strings.ToLower(query), "|") {
		words := strings.Fields(alt)
		if len(words) == 0 {
			continue
		}
		all := true
		for _, w := range words {
			if !strings.Contains(t, w) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// parseWhen parses a point in time given by a user or model:
// now, today, tomorrow, yesterday, relative offsets (-7d, +2w, -3mo, +1y, -12h),
// dates (2026-11-23), local date-times (2026-11-23T15:00) or RFC 3339.
// dateOnly is true when only a day was given (callers treat an end date as inclusive).
func parseWhen(s string, now time.Time, loc *time.Location) (t time.Time, dateOnly bool, err error) {
	s = strings.TrimSpace(strings.ToLower(s))
	day := func(t time.Time) time.Time {
		y, m, d := t.In(loc).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, loc)
	}
	switch s {
	case "now":
		return now, false, nil
	case "today", "idag":
		return day(now), true, nil
	case "tomorrow", "imorgon":
		return day(now).AddDate(0, 0, 1), true, nil
	case "yesterday", "igår":
		return day(now).AddDate(0, 0, -1), true, nil
	}
	if len(s) > 1 && (s[0] == '-' || s[0] == '+') {
		sign := 1
		if s[0] == '-' {
			sign = -1
		}
		body := s[1:]
		i := 0
		for i < len(body) && body[i] >= '0' && body[i] <= '9' {
			i++
		}
		n, convErr := strconv.Atoi(body[:i])
		if convErr == nil {
			n *= sign
			switch body[i:] {
			case "h":
				return now.Add(time.Duration(n) * time.Hour), false, nil
			case "d":
				return day(now).AddDate(0, 0, n), true, nil
			case "w":
				return day(now).AddDate(0, 0, 7*n), true, nil
			case "mo", "m":
				return day(now).AddDate(0, n, 0), true, nil
			case "y":
				return day(now).AddDate(n, 0, 0), true, nil
			}
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		return t, true, nil
	}
	for _, layout := range []string{"2006-01-02t15:04", "2006-01-02t15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, false, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, strings.ToUpper(s)); err == nil {
		return t, false, nil
	}
	return time.Time{}, false, fmt.Errorf("cannot read time %q: use e.g. today, -7d, +2w, 2026-11-23, 2026-11-23T15:00 or RFC 3339", s)
}
