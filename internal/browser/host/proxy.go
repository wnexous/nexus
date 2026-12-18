package host

import (
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"nexus/internal/web"
)

// proxy is the browsers' only way out, and it leads only to the internet:
// Chrome resolves no name and opens no connection itself, so a name that
// points to the local network, a redirect there, or a page that asks for an
// address of it all end here, as web_fetch's do.
func proxy() http.Handler {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: web.Public}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: time.Minute,
		MaxIdleConns:          20,
		IdleConnTimeout:       time.Minute,
		Proxy:                 nil,
	}
	refuse := func(w http.ResponseWriter, err error) {
		status := http.StatusBadGateway
		if errors.Is(err, web.ErrPrivate) {
			status = http.StatusForbidden
		}
		http.Error(w, "Nexus: "+err.Error(), status)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			there, err := dialer.DialContext(r.Context(), "tcp", r.Host)
			if err != nil {
				refuse(w, err)
				return
			}
			defer there.Close()
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "no tunnel", http.StatusInternalServerError)
				return
			}
			here, buf, err := hj.Hijack()
			if err != nil {
				return
			}
			defer here.Close()
			here.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
			done := make(chan struct{}, 2)
			go func() { io.Copy(there, buf); done <- struct{}{} }()
			go func() { io.Copy(here, there); done <- struct{}{} }()
			<-done
			return
		}
		if !r.URL.IsAbs() || r.URL.Scheme != "http" {
			http.Error(w, "Nexus: this is a proxy", http.StatusBadRequest)
			return
		}
		out := r.Clone(r.Context())
		out.RequestURI = ""
		for _, name := range hopHeaders {
			out.Header.Del(name)
		}
		resp, err := transport.RoundTrip(out)
		if err != nil {
			refuse(w, err)
			return
		}
		defer resp.Body.Close()
		for _, name := range hopHeaders {
			resp.Header.Del(name)
		}
		for name, values := range resp.Header {
			w.Header()[name] = values
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	})
}

// hopHeaders are for one connection, not for the one after it.
var hopHeaders = []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}
