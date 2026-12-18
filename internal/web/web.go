// Package web is how agents reach the internet: they open pages, as text or
// as files. It doesn't reach the local network, where the database and the
// other services are, as the sentinels' sandbox doesn't.
package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	MaxText  = 5 << 20  // bytes of a page read as text
	MaxFile  = 20 << 20 // bytes of a page saved as a file
	Timeout  = 30 * time.Second
	maxHops  = 10 // redirects
	agentUA  = "Mozilla/5.0 (compatible; web-reader/0.1)"
	privateE = "it is in the local network, which agents don't reach"
)

// ErrPrivate is an address of the local network.
var ErrPrivate = errors.New(privateE)

// Public refuses to connect to addresses that aren't on the internet. It
// checks the address connected to, so a name or a redirect can't get around
// it.
func Public(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if !Internet(net.ParseIP(host)) {
		return fmt.Errorf("%s: %w", host, ErrPrivate)
	}
	return nil
}

// Internet tells whether an address is on the internet: not this machine,
// its local network or a special one.
func Internet(ip net.IP) bool {
	return ip != nil && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
		!ip.IsUnspecified() && !ip.IsMulticast() && !special(ip)
}

// Outside tells whether a URL's host is on the internet, by every address
// its name has now; false for one it can't tell.
func Outside(ctx context.Context, raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		return Internet(ip)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", u.Hostname())
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !Internet(ip) {
			return false
		}
	}
	return true
}

// notInternet are the other networks that aren't the internet: shared
// address space (CGNAT), IETF protocol assignments, benchmarking, reserved,
// and the NAT64 prefixes, which lead to any IPv4 address, private ones too.
var notInternet = func() (out []*net.IPNet) {
	for _, cidr := range []string{"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48"} {
		_, n, _ := net.ParseCIDR(cidr)
		out = append(out, n)
	}
	return out
}()

func special(ip net.IP) bool {
	for _, n := range notInternet {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// Client reaches only the internet. Tests may replace it.
var Client = &http.Client{
	Timeout: Timeout,
	Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, Control: Public}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConns:        10,
		IdleConnTimeout:     time.Minute,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxHops {
			return fmt.Errorf("more than %d redirects", maxHops)
		}
		return nil
	},
}

// Page is what a URL answered.
type Page struct {
	URL    string // after the redirects
	Status int
	Type   string // the media type, without parameters
	Title  string
	Text   string // for HTML, its text, with the links
	Data   []byte // as it came, when asked for raw
}

// Fetch opens a URL. Raw keeps the answer as it came, up to MaxFile;
// otherwise, it is read as text, up to MaxText.
func Fetch(ctx context.Context, rawURL string, raw bool) (Page, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Page{}, fmt.Errorf("invalid url %q: it starts with http:// or https://", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Page{}, err
	}
	req.Header.Set("User-Agent", agentUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain,application/json,*/*;q=0.8")
	req.Header.Set("Accept-Language", "pt-BR,pt;q=0.9,en;q=0.8")
	resp, err := Client.Do(req)
	if err != nil {
		return Page{}, err
	}
	defer resp.Body.Close()
	contentType := resp.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	p := Page{URL: resp.Request.URL.String(), Status: resp.StatusCode, Type: mediaType}
	limit := int64(MaxText)
	if raw {
		limit = MaxFile
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return p, err
	}
	if int64(len(data)) > limit {
		return p, fmt.Errorf("the answer has more than %d bytes", limit)
	}
	if p.Type == "" {
		p.Type, _, _ = mime.ParseMediaType(http.DetectContentType(data))
	}
	if raw {
		p.Data = data
		return p, nil
	}
	if !textual(p.Type) {
		return p, fmt.Errorf("it is %s, not text: save it to the files instead", p.Type)
	}
	reader, err := charset.NewReader(strings.NewReader(string(data)), contentType)
	if err != nil {
		reader = strings.NewReader(string(data))
	}
	if p.Type == "text/html" || p.Type == "application/xhtml+xml" {
		p.Title, p.Text, err = Text(reader, resp.Request.URL)
		return p, err
	}
	b, _ := io.ReadAll(reader)
	p.Text = strings.ToValidUTF8(string(b), "")
	return p, nil
}

func textual(mediaType string) bool {
	return strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || mediaType == "application/xml" ||
		mediaType == "application/xhtml+xml" || strings.HasSuffix(mediaType, "+json") || strings.HasSuffix(mediaType, "+xml") ||
		mediaType == "application/javascript"
}

// skipped are elements without text for a reader.
var skipped = map[string]bool{
	"script": true, "style": true, "noscript": true, "svg": true, "template": true, "iframe": true, "title": true,
	"canvas": true, "select": true,
}

// blocks start on a new line.
var blocks = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "tr": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "section": true, "article": true, "header": true, "footer": true, "nav": true,
	"ul": true, "ol": true, "table": true, "blockquote": true, "pre": true, "hr": true, "main": true, "aside": true,
	"form": true, "dt": true, "dd": true, "figcaption": true,
}

var (
	spaces = regexp.MustCompile(`[ \t\r\f\v\x{a0}]+`)
	lines  = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// Text is the title and the text of an HTML page, with each link's URL after
// its text, made absolute from base.
func Text(r io.Reader, base *url.URL) (title, text string, err error) {
	doc, err := html.Parse(r)
	if err != nil {
		return "", "", err
	}
	var sb strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "title" && title == "" && n.FirstChild != nil {
				title = strings.Join(strings.Fields(n.FirstChild.Data), " ")
			}
			if skipped[n.Data] {
				return
			}
			if blocks[n.Data] {
				sb.WriteString("\n")
			}
			if n.Data == "li" {
				sb.WriteString("- ")
			}
			if n.Data == "img" {
				if alt := attr(n, "alt"); strings.TrimSpace(alt) != "" {
					sb.WriteString("[image: " + strings.TrimSpace(alt) + "]")
				}
			}
		}
		if n.Type == html.TextNode {
			sb.WriteString(spaces.ReplaceAllString(n.Data, " "))
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode && n.Data == "a" {
			if link := absolute(base, attr(n, "href")); link != "" {
				sb.WriteString(" (" + link + ")")
			}
		}
		if n.Type == html.ElementNode && blocks[n.Data] {
			sb.WriteString("\n")
		}
	}
	walk(doc)
	var out []string
	for _, line := range strings.Split(sb.String(), "\n") {
		out = append(out, strings.TrimSpace(line))
	}
	text = strings.TrimSpace(lines.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
	return title, strings.ToValidUTF8(text, ""), nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func absolute(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "mailto:") {
		return ""
	}
	u, err := base.Parse(href)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	// DuckDuckGo's results go through a redirect: the link is its target.
	if strings.HasSuffix(u.Host, "duckduckgo.com") && u.Path == "/l/" {
		if target := u.Query().Get("uddg"); strings.HasPrefix(target, "http") {
			return target
		}
	}
	return u.String()
}
