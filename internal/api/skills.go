package api

import (
	"net/http"

	"nexus/internal/skills"
)

// Skills are folders skills/<name>/ of the files, with a SKILL.md: these
// routes list, create, import and delete them; the files routes edit them.

func (s *Server) listSkills(_ http.ResponseWriter, r *http.Request) (any, error) {
	f := s.filesFor(r)
	if f.Store == nil {
		return nil, fail(http.StatusConflict, "file storage isn't set up")
	}
	list, err := skills.List(r.Context(), f.Store)
	if list == nil {
		list = []skills.Skill{}
	}
	return list, err
}

func (s *Server) createSkill(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		Instructions string `json:"instructions"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	version, err := skills.Create(r.Context(), s.filesFor(r), in.Name, in.Description, in.Instructions)
	return map[string]string{"path": skills.Path(in.Name), "version": version}, err
}

func (s *Server) importSkill(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		URL  string `json:"url"`
		Name string `json:"name"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	return skills.Import(r.Context(), s.filesFor(r), in.URL, in.Name)
}

func (s *Server) deleteSkill(_ http.ResponseWriter, r *http.Request) (any, error) {
	n, err := skills.Delete(r.Context(), s.filesFor(r), r.PathValue("name"))
	return map[string]int{"deleted": n}, err
}
