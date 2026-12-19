package legal

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, h http.Handler, path, accept string) (int, http.Header, string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if accept != "" {
		r.Header.Set("Accept-Language", accept)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	b, _ := io.ReadAll(w.Result().Body)
	return w.Code, w.Result().Header, string(b)
}

// Each page is whole HTML, without JavaScript, that names the operator and
// how to reach them, in the reader's language.
func TestPages(t *testing.T) {
	p := Pages{Operator: "Lumen <Studio>", Email: " privacy@lumen.example "}
	if !p.On() || (Pages{Operator: "x"}).On() || (Pages{Email: "a@b"}).On() || (Pages{Operator: "x", Email: "nobody"}).On() {
		t.Error("On is wrong")
	}
	mux := http.NewServeMux()
	mux.Handle("GET "+PrivacyPath, p)
	mux.Handle("GET "+DeletionPath, p)
	for _, c := range []struct{ path, accept, lang, says string }{
		{"/privacy", "", "en", "Privacy policy"},
		{"/privacy", "pt-BR,pt;q=0.9,en;q=0.8", "pt-BR", "Política de privacidade"},
		{"/privacy?lang=en", "pt-BR", "en", "Anthropic or OpenAI"},
		{"/privacy?lang=pt-br", "", "pt-BR", "LGPD"},
		{"/data-deletion", "fr-FR,pt;q=0.5,en;q=0.4", "pt-BR", "Exclusão de dados"},
		{"/data-deletion", "en-GB", "en", "Data deletion"},
		{"/data-deletion?lang=xx", "", "en", "Data deletion"},
	} {
		code, header, body := get(t, mux, c.path, c.accept)
		if code != 200 || header.Get("Content-Type") != "text/html; charset=utf-8" || header.Get("Content-Language") != c.lang {
			t.Errorf("%s %q: %d %v", c.path, c.accept, code, header)
		}
		for _, want := range []string{"<!doctype html>", "<body>\n<!--email_off-->", "<!--/email_off-->\n</body>", `<html lang="` + c.lang + `">`, c.says, "Lumen &lt;Studio&gt;", "privacy@lumen.example</a>"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s %q hasn't %q", c.path, c.accept, want)
			}
		}
		if strings.Contains(body, "<script") || strings.Contains(body, "Lumen <Studio>") {
			t.Errorf("%s has a script or the name unescaped", c.path)
		}
	}
	// The deletion is asked by an email with its subject.
	if _, _, body := get(t, mux, "/data-deletion?lang=pt-BR", ""); !strings.Contains(body, `href="mailto:privacy@lumen.example?subject=Exclus%C3%A3o%20de%20dados"`) {
		t.Errorf("the email to ask for a deletion: %s", body)
	}
	if code, _, _ := get(t, p, "/elsewhere", ""); code != http.StatusNotFound {
		t.Errorf("another path: %d", code)
	}
}
