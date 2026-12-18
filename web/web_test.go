package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	app := fstest.MapFS{
		"index.html":    {Data: []byte("the app")},
		"assets/app.js": {Data: []byte("the script")},
	}
	for _, tt := range []struct {
		files       fstest.MapFS
		path        string
		status      int
		body, cache string
	}{
		{app, "/", 200, "the app", "no-cache"},
		{app, "/eventos", 200, "the app", "no-cache"},
		{app, "/index.html", 200, "the app", "no-cache"},
		{app, "/assets/app.js", 200, "the script", "immutable"},
		{app, "/assets/old.js", 404, "not found", ""},
		{app, "/assets/", 200, "the app", "no-cache"},
		{fstest.MapFS{}, "/", 404, "isn't built", "no-cache"},
	} {
		w := httptest.NewRecorder()
		handler(tt.files).ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
		cache := w.Header().Get("Cache-Control")
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.body) ||
			!strings.Contains(cache, tt.cache) || (tt.cache == "") != (cache == "") {
			t.Errorf("%s = %d %q, cache %q; want %+v", tt.path, w.Code, w.Body, cache, tt)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("%s: no Content-Security-Policy", tt.path)
		}
	}
}
