package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"nexus/internal/agent"
	"nexus/internal/caller"
	"nexus/internal/db"
	"nexus/internal/files"
	"nexus/internal/index"
)

// PublicURL is the address of Nexus that people outside open, like
// https://nexus.example.com, for the links of public files. Without it, a
// link is only its path.
type PublicURL string

type publicView struct {
	db.PublicFile
	URL    string `json:"url"`
	Exists bool   `json:"exists"` // false if the file was deleted or moved by other means
}

func (s *Server) publicLink(p db.PublicFile) string {
	return strings.TrimRight(string(s.publicURL), "/") + "/p/" + p.Token + "/" + url.PathEscape(path.Base(p.Path))
}

// listPublic lists the public files, the newest first.
func (s *Server) listPublic(_ http.ResponseWriter, r *http.Request) (any, error) {
	list, err := s.q.ListPublic(r.Context())
	if err != nil {
		return nil, err
	}
	out := make([]publicView, 0, len(list))
	for _, p := range list {
		out = append(out, publicView{p, s.publicLink(p), s.exists(r.Context(), p.Path)})
	}
	return out, nil
}

func (s *Server) exists(ctx context.Context, name string) bool {
	if s.files.Store == nil {
		return false
	}
	list, err := s.files.Store.List(ctx, name, 1)
	return err == nil && len(list) == 1 && list[0].Path == name
}

// makePublic gives a file of Arquivos a link that anyone opens, without
// logging in. A file already public keeps its link.
func (s *Server) makePublic(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	name := strings.TrimPrefix(strings.TrimSpace(in.Path), "/")
	base := strings.ToLower(path.Base(name))
	switch {
	case name == "" || path.Clean(name) != name || strings.HasPrefix(name, ".."):
		return nil, fail(http.StatusBadRequest, fmt.Sprintf("%q isn't a path of the files", in.Path))
	case strings.HasPrefix(name, files.MemoryDir):
		return nil, fail(http.StatusBadRequest, "memory is never public. Copy what you want to share to files/, the folder of Arquivos")
	case !strings.HasPrefix(name, files.WorkDir):
		return nil, fail(http.StatusBadRequest, "only a file of files/, the folder of Arquivos, is made public")
	case index.Skip(name, 0, nil) == "its name looks like a secret's":
		return nil, fail(http.StatusBadRequest, base+" looks like a secret: it isn't made public")
	case !s.exists(r.Context(), name):
		return nil, fail(http.StatusNotFound, "there is no file at "+name)
	}
	p, err := s.q.MakePublic(r.Context(), db.MakePublicParams{Token: rand.Text(), Path: name, MadeBy: s.whoCalls(r)})
	if err != nil {
		return nil, err
	}
	return publicView{p, s.publicLink(p), true}, nil
}

// stopSharing stops sharing a file: its link no longer opens.
func (s *Server) stopSharing(_ http.ResponseWriter, r *http.Request) (any, error) {
	return nil, found(s.q.Unpublish(r.Context(), r.PathValue("token")))
}

// whoCalls is the agent, or the person's handle, or "token" for an API
// token, which is nobody in particular.
func (s *Server) whoCalls(r *http.Request) string {
	if agent := caller.Agent(r.Context()); agent != "" {
		return agent
	}
	if user, err := s.q.UserBySession(r.Context(), sessionHash(r)); err == nil {
		return user.Handle
	}
	return "token"
}

// publicFile serves a public file to anyone, by the token in its link. It
// is only shown: a page in it can't act as Nexus, and what a browser would
// run is downloaded instead.
func (s *Server) publicFile(w http.ResponseWriter, r *http.Request) {
	refuse := func(why agent.Words, status int) { http.Error(w, why.In(agent.Language(r.Context(), s.q)), status) }
	gone := func() {
		refuse(agent.Words{EN: "This link no longer exists.", PT: "Este link não existe mais."}, http.StatusNotFound)
	}
	p, err := s.q.PublicByToken(r.Context(), r.PathValue("token"))
	if err != nil || s.files.Store == nil {
		gone()
		return
	}
	f, err := s.files.Open(r.Context(), p.Path)
	if errors.Is(err, files.ErrNotFound) {
		gone()
		return
	} else if err != nil {
		refuse(agent.Words{EN: "The file can't be opened right now.", PT: "Não deu pra abrir o arquivo agora."}, http.StatusInternalServerError)
		return
	}
	media, _, _ := mime.ParseMediaType(f.Type)
	disposition := "inline"
	if media == "text/html" || strings.Contains(media, "xml") || strings.Contains(media, "javascript") {
		disposition = "attachment" // not opened as a page of this address
	}
	h := w.Header()
	h.Set("Content-Type", f.Type)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": path.Base(p.Path)}))
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "public, max-age=60")
	serve(w, r, f)
}

// serve sends a file as it comes. One that can be held whole is served with
// its ranges, as a video player asks; a bigger one goes from its start.
func serve(w http.ResponseWriter, r *http.Request, f files.Reader) {
	defer f.Close()
	if f.Size <= files.MaxMedia {
		content, err := io.ReadAll(io.LimitReader(f, files.MaxMedia+1))
		if err == nil {
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
		}
		return
	}
	w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	if r.Method != http.MethodHead {
		io.Copy(w, f)
	}
}
