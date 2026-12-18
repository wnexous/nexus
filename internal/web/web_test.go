package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	base, _ := url.Parse("https://example.com/news/")
	title, text, err := Text(strings.NewReader(`<html><head><title> Notícias
	do dia </title><style>p{}</style><script>var x</script></head><body>
	<nav><a href="/">Início</a></nav>
	<h1>Manchete</h1><p>Um   texto&nbsp;com <a href="a.html">link</a> e <a href="#x">âncora</a>.</p>
	<a href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc&amp;rut=1">Go</a>
	<ul><li>um</li><li>dois</li></ul><img alt="foto do evento"><noscript>ative o js</noscript>
	</body></html>`), base)
	want := "Início (https://example.com/)\n\nManchete\n\nUm texto com link (https://example.com/news/a.html) e âncora.\n\nGo (https://go.dev/doc)\n\n- um\n\n- dois\n\n[image: foto do evento]"
	if err != nil || title != "Notícias do dia" || text != want {
		t.Errorf("title %q, err %v, text:\n%s\nwant:\n%s", title, err, text, want)
	}
}

func TestFetch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/page", http.StatusFound)
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
			w.Write([]byte("<title>P\xe1gina</title><p>Ol\xe1</p>"))
		case "/image.png":
			w.Write([]byte("\x89PNG\r\n\x1a\nxxxx"))
		}
	}))
	defer server.Close()

	// The local network is refused, also through a redirect.
	if _, err := Fetch(context.Background(), server.URL+"/page", false); !errors.Is(err, ErrPrivate) {
		t.Errorf("local: %v", err)
	}
	old := Client
	Client = server.Client()
	defer func() { Client = old }()

	p, err := Fetch(context.Background(), server.URL+"/old", false)
	if err != nil || p.URL != server.URL+"/page" || p.Title != "Página" || p.Text != "Olá" || p.Type != "text/html" || p.Status != 200 {
		t.Errorf("page = %+v, %v", p, err)
	}
	if _, err := Fetch(context.Background(), server.URL+"/image.png", false); err == nil || !strings.Contains(err.Error(), "image/png, not text") {
		t.Errorf("image as text: %v", err)
	}
	p, err = Fetch(context.Background(), server.URL+"/image.png", true)
	if err != nil || string(p.Data) != "\x89PNG\r\n\x1a\nxxxx" || p.Type != "image/png" {
		t.Errorf("raw = %+v, %v", p, err)
	}
	if _, err := Fetch(context.Background(), "file:///etc/passwd", false); err == nil || !strings.Contains(err.Error(), "invalid url") {
		t.Errorf("file: %v", err)
	}
}
