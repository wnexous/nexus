package api

import (
	"net/http"
	"strconv"
	"time"

	"nexus/internal/index"
)

// search finds passages of the files by what they say.
func (s *Server) search(_ http.ResponseWriter, r *http.Request) (any, error) {
	if s.index == nil {
		return nil, fail(http.StatusConflict, "the files' index isn't set up")
	}
	q := r.URL.Query()
	if q.Get("q") == "" {
		// How the index is, for the page.
		return s.index.Status(r.Context())
	}
	query := index.Query{Text: q.Get("q"), Also: q["also"], Folder: q.Get("folder"), Author: q.Get("author")}
	if since := q.Get("since"); since != "" {
		at, err := time.Parse("2006-01-02", since)
		if err != nil {
			return nil, fail(http.StatusBadRequest, "since is a date, like 2026-05-01")
		}
		query.Since = &at
	}
	if limit := q.Get("limit"); limit != "" {
		n, err := strconv.Atoi(limit)
		if err != nil {
			return nil, fail(http.StatusBadRequest, "limit is a number, from 1 to 10")
		}
		query.Limit = n
	}
	return s.index.Search(r.Context(), query)
}
