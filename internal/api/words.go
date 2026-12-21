package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
)

// tsquery is what a person typed to find, as Postgres takes it: every word,
// or the start of it, in any order.
func tsquery(find string) string {
	var words []string
	for _, w := range strings.Fields(find) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if w = strings.ReplaceAll(w, "\x00", ""); w != "" {
			words = append(words, "'"+strings.NewReplacer(`\`, `\\`, `'`, `''`).Replace(w)+"':*")
		}
	}
	return strings.Join(words, " & ")
}

// moment reads a date, which starts at midnight here, or a moment.
func moment(name string, text *string) (*time.Time, error) {
	if text == nil {
		return nil, nil
	}
	if at, err := time.ParseInLocation("2006-01-02", *text, time.Local); err == nil {
		return &at, nil
	}
	at, err := time.Parse(time.RFC3339, *text)
	if err != nil {
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("%s is a date, like 2026-12-21, or a moment, like 2026-12-21T18:00:00-03:00", name))
	}
	return &at, nil
}
