package api

import (
	"math"
	"net/http"
	"regexp"

	"nexus/internal/db"
)

// A piece of the map, by the name the map gives it.
var mapItem = regexp.MustCompile(`^(agent|engine|provider|memory|browser|env|hub):[^\x00-\x1f]{1,250}$`)

// listPlaces is where the pieces that were moved stand on the map.
func (s *Server) listPlaces(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.q.ListMapPlaces(r.Context())
}

// savePlaces keeps where pieces were put, and forgets where others were, so
// that the map places those itself again; all or none.
func (s *Server) savePlaces(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Places []struct {
			Item string  `json:"item"`
			X    float64 `json:"x"`
			Z    float64 `json:"z"`
		} `json:"places"`
		Forget []string `json:"forget"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if len(in.Places)+len(in.Forget) > 500 {
		return nil, fail(http.StatusBadRequest, "at most 500 pieces at a time")
	}
	for _, p := range in.Places {
		if !mapItem.MatchString(p.Item) {
			return nil, fail(http.StatusBadRequest, "a piece is agent:, engine:, provider:, memory:, browser:, env: or hub: and its name: "+p.Item)
		}
		if math.IsNaN(p.X) || math.IsNaN(p.Z) || math.Abs(p.X) > 10000 || math.Abs(p.Z) > 10000 {
			return nil, fail(http.StatusBadRequest, "x and z are from -10000 to 10000")
		}
	}
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		for _, item := range in.Forget {
			if err := q.ForgetMapPlace(r.Context(), item); err != nil {
				return err
			}
		}
		for _, p := range in.Places {
			if err := q.SetMapPlace(r.Context(), db.SetMapPlaceParams{Item: p.Item, X: p.X, Z: p.Z}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.listPlaces(w, r)
}

// forgetPlaces puts every piece back where the map places it itself.
func (s *Server) forgetPlaces(w http.ResponseWriter, r *http.Request) (any, error) {
	if err := s.q.ForgetMapPlaces(r.Context()); err != nil {
		return nil, err
	}
	return s.listPlaces(w, r)
}
