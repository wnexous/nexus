// Package legal serves the instance's privacy policy, at /privacy, and how
// people have their data deleted, at /data-deletion: what Meta asks of an app
// before it goes Live, and what anyone who writes to an account of the
// instance may want to read. They are public, plain HTML made here (no
// JavaScript), in English or Brazilian Portuguese, and they name the operator,
// who runs the instance and answers for its data.
package legal

import (
	"embed"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Pages are the legal pages of an instance, of its operator.
type Pages struct {
	Operator string // who runs the instance: NEXUS_OPERATOR_NAME
	Email    string // where people write to them: NEXUS_OPERATOR_EMAIL
}

// The paths of the pages.
const (
	PrivacyPath  = "/privacy"
	DeletionPath = "/data-deletion"
)

// On tells whether the pages are served: only when they can say who answers.
func (p Pages) On() bool {
	return strings.TrimSpace(p.Operator) != "" && strings.Contains(p.Email, "@")
}

// Languages are those the pages are in, the first when the reader's browser
// asks for none of them.
var Languages = []string{"en", "pt-BR"}

// updated is when the pages last changed, as each language writes a date.
var updated = map[string]string{"en": "December 19, 2026", "pt-BR": "19 de dezembro de 2026"}

// subject is that of the email that asks for a deletion.
var subject = map[string]string{"en": "Data deletion", "pt-BR": "Exclusão de dados"}

//go:embed pages
var files embed.FS

// pages are the templates, by path and language.
var pages = map[string]*template.Template{}

func init() {
	for _, path := range []string{PrivacyPath, DeletionPath} {
		for _, lang := range Languages {
			name := "pages/" + strings.TrimPrefix(path, "/") + "." + lang + ".html"
			pages[path+" "+lang] = template.Must(template.ParseFS(files, "pages/layout.html", name))
		}
	}
}

// page is what a template is given.
type page struct {
	Pages
	Lang, Path, Updated string
	Mailto              template.URL // an email to the operator, asking for a deletion
	Other               []link       // the page in the other languages
	// Around the page: a proxy that hides email addresses behind a script,
	// as Cloudflare does, leaves them as they are, for readers (and Meta's
	// crawler) without JavaScript.
	EmailOff, EmailOn template.HTML
}

type link struct{ Lang, Name, Href string }

var names = map[string]string{"en": "English", "pt-BR": "Português"}

func (p Pages) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	lang := Language(r)
	t, ok := pages[path+" "+lang]
	if !ok {
		http.NotFound(w, r)
		return
	}
	p.Operator, p.Email = strings.TrimSpace(p.Operator), strings.TrimSpace(p.Email)
	data := page{Pages: p, Lang: lang, Path: path, Updated: updated[lang],
		EmailOff: "<!--email_off-->", EmailOn: "<!--/email_off-->",
		Mailto: template.URL("mailto:" + url.PathEscape(p.Email) + "?subject=" + url.PathEscape(subject[lang]))}
	for _, other := range Languages {
		if other != lang {
			data.Other = append(data.Other, link{other, names[other], path + "?lang=" + other})
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", lang)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Add("Vary", "Accept-Language")
	if err := t.ExecuteTemplate(w, "layout", data); err != nil {
		log.Printf("legal: %s: %v", path, err)
	}
}

// Language is the language a page is shown in: the one ?lang= names, or the
// first of the browser's (Accept-Language) that the pages are in, or the
// first of Languages.
func Language(r *http.Request) string {
	if lang := r.URL.Query().Get("lang"); lang != "" {
		for _, l := range Languages {
			if strings.EqualFold(l, lang) {
				return l
			}
		}
	}
	type asked struct {
		tag string
		q   float64
	}
	var all []asked
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		if tag != "" && q > 0 {
			all = append(all, asked{strings.ToLower(tag), q})
		}
	}
	slices.SortStableFunc(all, func(a, b asked) int {
		switch {
		case a.q > b.q:
			return -1
		case a.q < b.q:
			return 1
		}
		return 0
	})
	for _, a := range all {
		base, _, _ := strings.Cut(a.tag, "-")
		for _, l := range Languages {
			if mine, _, _ := strings.Cut(strings.ToLower(l), "-"); mine == base {
				return l
			}
		}
	}
	return Languages[0]
}
