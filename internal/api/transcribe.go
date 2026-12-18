package api

import (
	"errors"
	"net/http"
	"path"
	"strings"

	"nexus/internal/files"
	"nexus/internal/provider"
)

// transcribe says what an audio of the files says, with the provider that
// transcribes (the setting audio_transcription, or the first of a kind that
// does): the chat sends a voice message with what it says, and anyone may
// ask for any audio of the files.
func (s *Server) transcribe(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Path) == "" {
		return nil, fail(http.StatusBadRequest, "path is required: an audio of the files")
	}
	f, err := s.files.Media(r.Context(), in.Path)
	if errors.Is(err, files.ErrNotFound) {
		return nil, fail(http.StatusNotFound, in.Path+" isn't in the files")
	} else if err != nil {
		return nil, err
	}
	p, model, err := provider.Transcriber(r.Context(), s.q)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, fail(http.StatusConflict, "no provider transcribes audio: add one of the kind Groq")
	}
	text, err := provider.Transcribe(r.Context(), *p, model, path.Base(in.Path), f.Content)
	if err != nil {
		return nil, fail(http.StatusBadGateway, err.Error())
	}
	return map[string]string{"text": text}, nil
}
