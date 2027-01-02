package live

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"html"
	"image"
	_ "image/gif"  // the kinds of
	_ "image/jpeg" // pictures that
	_ "image/png"  // a site's logo can be
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/remote"
)

// The logos beside the sources of an answer. weft gets each from the site itself: a service for logos would learn what the
// person looks into. The site learns no more than that somebody asked for its logo.
const (
	mostIcon  = 512 << 10
	mostFront = 512 << 10 // of a site's first page, to find where its logo is
	mostSide  = 1024      // pixels. A small file can hold a picture that fills the memory
	mostIcons = 400
)

type siteIcon struct {
	data []byte // none if the site has no logo that weft shows
	kind string
	till time.Time
	done chan struct{}
}

type siteIcons struct {
	get   func(ctx context.Context, address string, most int64) ([]byte, *url.URL, error)
	slots chan struct{}

	mu    sync.Mutex
	all   map[string]*siteIcon
	known map[string]map[string]bool // the sites among the sources of a thread
}

func newSiteIcons() *siteIcons {
	return &siteIcons{get: getPublic, slots: make(chan struct{}, 6), all: map[string]*siteIcon{}, known: map[string]map[string]bool{}}
}

// notPublic are networks that the standard library does not count as private. Tailscale's is one of them.
var notPublic = func() (out []netip.Prefix) {
	for _, p := range strings.Fields("0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 " +
		"::/96 64:ff9b:1::/48 100::/64 2001::/23 2001:db8::/32 2002::/16 3fff::/20 5f00::/16 fec0::/10") {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

func isPublic(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if nat64.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var errNotPublic = errors.New("not on the public web")

// mayGet checks an address, and that of each redirect.
func mayGet(u *url.URL) error {
	if u.Scheme != "https" || u.Port() != "" && u.Port() != "443" {
		return errNotPublic
	}
	_, err := webHost(u.String())
	return err
}

// The name of a public site can lead to this computer or to its network, so what counts is the address that is really called.
var iconClient = &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{
	Proxy: http.ProxyFromEnvironment,
	DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		d := &net.Dialer{Timeout: 5 * time.Second}
		if !isProxy(addr) {
			d.Control = func(_, address string, _ syscall.RawConn) error {
				if ap, err := netip.ParseAddrPort(address); err != nil || !isPublic(ap.Addr()) {
					return errNotPublic
				}
				return nil
			}
		}
		return d.DialContext(ctx, network, addr)
	},
	TLSHandshakeTimeout: 5 * time.Second, IdleConnTimeout: 10 * time.Second, ForceAttemptHTTP2: true, MaxResponseHeaderBytes: 64 << 10,
}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 4 {
		return errors.New("too many redirects")
	}
	r.Header.Del("Referer")
	return mayGet(r.URL)
}}

// isProxy says whether this is the proxy that the person set for this computer. It can well be in their own network, and looks up the names itself.
func isProxy(addr string) bool {
	p, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "example.com"}})
	if err != nil || p == nil {
		return false
	}
	port := p.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443", "socks5": "1080", "socks5h": "1080"}[p.Scheme]
	}
	return addr == net.JoinHostPort(p.Hostname(), port)
}

func getPublic(ctx context.Context, address string, most int64) ([]byte, *url.URL, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, nil, err
	}
	if err = mayGet(u); err != nil {
		return nil, nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	r.Header.Set("User-Agent", "weft")
	res, err := iconClient.Do(r)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, nil, errors.New(res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, most))
	return b, res.Request.URL, err
}

// iconKind names a logo by what is in it, or is "" for what weft does not show: text such as SVG, and pictures that are far too large.
func iconKind(b []byte) string {
	if int64(len(b)) >= mostIcon {
		return ""
	}
	if len(b) > 22 && binary.LittleEndian.Uint32(b) == 0x10000 { // ICO: pictures of several sizes
		n := int(binary.LittleEndian.Uint16(b[4:]))
		if n == 0 || n > 64 || len(b) < 6+16*n {
			return ""
		}
		for i := range n {
			at := int64(binary.LittleEndian.Uint32(b[6+16*i+12:]))
			if at >= int64(len(b)) {
				return ""
			}
			if one := b[at:]; bytes.HasPrefix(one, []byte("\x89PNG")) {
				if c, _, err := image.DecodeConfig(bytes.NewReader(one)); err != nil || c.Width > mostSide || c.Height > mostSide {
					return ""
				}
			} else if len(one) < 12 || binary.LittleEndian.Uint32(one[4:]) > mostSide || binary.LittleEndian.Uint32(one[8:]) > 2*mostSide {
				return ""
			}
		}
		return "image/x-icon"
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width > mostSide || c.Height > mostSide {
		return ""
	}
	return "image/" + kind
}

var (
	linkTag  = regexp.MustCompile(`(?is)<link\s[^<>]{1,1000}>`)
	linkRel  = regexp.MustCompile(`(?is)\srel\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	linkHref = regexp.MustCompile(`(?is)\shref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// iconsIn finds the addresses of the logos that a page names, those for a browser's tab first.
func iconsIn(page []byte, base *url.URL) []string {
	var tab, other []string
	value := func(re *regexp.Regexp, tag []byte) string {
		if m := re.FindSubmatch(tag); m != nil {
			return html.UnescapeString(string(m[1]) + string(m[2]) + string(m[3]))
		}
		return ""
	}
	for _, tag := range linkTag.FindAll(page, 200) {
		rel := " " + strings.ToLower(value(linkRel, tag)) + " "
		u, err := base.Parse(strings.TrimSpace(value(linkHref, tag)))
		if err != nil || u.Scheme != "https" || strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
			continue
		}
		if strings.Contains(rel, " icon ") {
			tab = append(tab, u.String())
		} else if strings.Contains(rel, " apple-touch-icon") {
			other = append(other, u.String())
		}
	}
	all := append(tab, other...)
	return all[:min(len(all), 3)]
}

func (c *siteIcons) fetch(ctx context.Context, host string) ([]byte, string) {
	try := func(address string) ([]byte, string) {
		b, _, err := c.get(ctx, address, mostIcon)
		if err != nil {
			return nil, ""
		}
		kind := iconKind(b)
		if kind == "" {
			return nil, ""
		}
		return b, kind
	}
	if b, kind := try("https://" + host + "/favicon.ico"); kind != "" {
		return b, kind
	}
	page, at, err := c.get(ctx, "https://"+host+"/", mostFront)
	if err != nil {
		return nil, ""
	}
	for _, address := range iconsIn(page, at) {
		if b, kind := try(address); kind != "" {
			return b, kind
		}
	}
	return nil, ""
}

// of gives the logo of a site. Who asks at the same time waits for the same answer.
func (c *siteIcons) of(ctx context.Context, host string) ([]byte, string, error) {
	c.mu.Lock()
	it := c.all[host]
	if it == nil || !it.till.IsZero() && time.Now().After(it.till) {
		if len(c.all) >= mostIcons {
			for k, v := range c.all {
				if !v.till.IsZero() {
					delete(c.all, k)
					break
				}
			}
		}
		it = &siteIcon{done: make(chan struct{})}
		c.all[host] = it
		go func() {
			c.slots <- struct{}{}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			data, kind := c.fetch(ctx, host)
			cancel()
			<-c.slots
			c.mu.Lock()
			it.data, it.kind, it.till = data, kind, time.Now().Add(24*time.Hour)
			if kind == "" {
				it.till = time.Now().Add(time.Hour) // the site or the connection may be back by then
			}
			c.mu.Unlock()
			close(it.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-it.done:
		return it.data, it.kind, nil
	case <-time.After(3 * time.Second): // it comes the next time that it is asked for
		return nil, "", nil
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
}

var webAddress = regexp.MustCompile(`https?://[^\s"'<>()\[\]\\/?#]+`)

// odd says whether a name could carry something to the one who owns the end of it: it has a very long part, or very many.
func odd(host string) bool {
	parts := strings.Split(host, ".")
	return len(parts) > 5 || slices.ContainsFunc(parts, func(p string) bool { return len(p) > 30 })
}

// sitesOf are the sites that a step of the agent found or read.
func sitesOf(t *agent.Tool, add func(host string)) {
	if t == nil || t.Status != "completed" || t.Weft != "web" && (t.Weft != "" || t.Kind != "fetch") {
		return
	}
	var in struct {
		Search, Query, URL string
		Pages              []string
	}
	_ = json.Unmarshal(t.Input, &in)
	// All that the agent wrote, in whichever field, and without the ways in which JSON can spell a sign.
	var all any
	_ = json.Unmarshal(t.Input, &all)
	plain, _ := json.Marshal(all)
	wrote := strings.ToLower(string(plain))
	searched := strings.TrimSpace(in.Search+in.Query) != ""
	take := func(s string) {
		for _, a := range webAddress.FindAllString(s, 1000) {
			// What the agent wrote into its search is not what the search found, even if the answer repeats it: nobody was asked about that site.
			if host, err := webHost(a); err == nil && (!searched || !strings.Contains(wrote, host) && !odd(host)) {
				add(host)
			}
		}
	}
	if searched {
		take(t.Output)
		return
	}
	for _, p := range append(in.Pages, in.URL) {
		if u, err := url.Parse(p); err == nil {
			take(u.Scheme + "://" + u.Host)
		}
	}
}

// siteIcon gives the logo of a site that stands among the sources of a thread, and of no other. It is empty if the site has none.
func (s *Server) siteIcon(ctx context.Context, ss *session, thread, site string) ([]byte, string, error) {
	host, err := webHost("https://" + site)
	if err != nil || host != site {
		return nil, "", os.ErrNotExist
	}
	c, key := s.icons, strconv.FormatInt(ss.project.ID, 10)+" "+thread
	c.mu.Lock()
	ok := c.known[key][host]
	c.mu.Unlock()
	if !ok {
		_, entries, err := ss.threads.Read(ctx, thread)
		if err != nil {
			return nil, "", err
		}
		sites := map[string]bool{}
		for _, raw := range entries {
			var e agent.Entry
			if json.Unmarshal(raw, &e) == nil {
				sitesOf(e.Tool, func(h string) { sites[h] = true })
			}
		}
		c.mu.Lock()
		if len(c.known) > 50 {
			clear(c.known)
		}
		c.known[key] = sites
		c.mu.Unlock()
		if !sites[host] {
			return nil, "", os.ErrNotExist
		}
	}
	return c.of(ctx, host)
}

func (h remoteHost) SiteIcon(ctx context.Context, thread, site string) ([]byte, string, error) {
	ss, err := h.currentSession()
	if err != nil {
		return nil, "", err
	}
	return h.s.siteIcon(ctx, ss, thread, site)
}

func (s *Server) iconRoute() {
	s.mux.HandleFunc("GET /live/site-icon", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		ss := s.session
		s.mu.Unlock()
		if ss == nil {
			http.NotFound(w, r)
			return
		}
		data, kind, err := s.siteIcon(r.Context(), ss, r.URL.Query().Get("thread"), r.URL.Query().Get("site"))
		remote.ServeIcon(w, data, kind, err)
	})
}
