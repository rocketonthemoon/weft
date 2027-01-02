package live

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func pngOf(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func icoOf(one []byte) []byte {
	b := []byte{0, 0, 1, 0, 1, 0, 16, 16, 0, 0, 1, 0, 32, 0}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(one))) //nolint:gosec // small
	return append(binary.LittleEndian.AppendUint32(b, 22), one...)
}

func TestSiteIconIsAPicture(t *testing.T) {
	for what, c := range map[string]struct {
		b    []byte
		want string
	}{
		"png": {pngOf(t, 32), "image/png"}, "ico": {icoOf(pngOf(t, 32)), "image/x-icon"},
		"huge png": {pngOf(t, 1025), ""}, "huge in ico": {icoOf(pngOf(t, 1025)), ""},
		"ico to nowhere": {icoOf(pngOf(t, 8))[:22], ""}, "svg": {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>x</script></svg>`), ""},
		"page": {[]byte("<!doctype html><p>not found"), ""}, "nothing": {nil, ""}, "too long": {append(pngOf(t, 32), make([]byte, mostIcon)...), ""},
	} {
		if got := iconKind(c.b); got != c.want {
			t.Errorf("%s: %q, want %q", what, got, c.want)
		}
	}
}

func TestSiteIconStaysOnThePublicWeb(t *testing.T) {
	for _, ip := range strings.Fields("127.0.0.1 10.1.2.3 192.168.1.1 172.16.0.1 169.254.169.254 100.100.100.100 0.0.0.0 255.255.255.255 224.0.0.1 ::1 :: fe80::1 fd00::1 ::ffff:127.0.0.1 64:ff9b::7f00:1 2002:7f00:1::") {
		if isPublic(netip.MustParseAddr(ip)) {
			t.Error(ip, "counts as public")
		}
	}
	for _, ip := range strings.Fields("1.1.1.1 140.82.121.4 2606:4700::1111 64:ff9b::101:101") {
		if !isPublic(netip.MustParseAddr(ip)) {
			t.Error(ip, "does not count as public")
		}
	}
	for _, a := range strings.Fields("http://a.example.com/x https://a.example.com:8443/x https://127.0.0.1/x https://localhost/x https://me:pw@a.example.com/x https://router.local/x https://[::1]/x") {
		u, _ := url.Parse(a)
		if mayGet(u) == nil {
			t.Error(a, "was let through")
		}
		if iconClient.CheckRedirect(&http.Request{URL: u, Header: http.Header{}}, nil) == nil {
			t.Error("a redirect went to", a)
		}
	}
	// A name that leads to this computer.
	if c, err := iconClient.Transport.(*http.Transport).DialContext(t.Context(), "tcp", "localhost:9"); !errors.Is(err, errNotPublic) {
		if c != nil {
			_ = c.Close()
		}
		t.Error("this computer was called:", err)
	}
}

func TestSiteIconOfAPage(t *testing.T) {
	base, _ := url.Parse("https://a.example.com/")
	got := iconsIn([]byte(`<link rel="apple-touch-icon" href="/big.png"><LINK href='//cdn.example.com/i.png?a=1&amp;b=2' rel='shortcut icon'>
		<link rel=icon href=/x.svg><link rel=icon href=http://a.example.com/x.png><link rel=stylesheet href=/s.css><link rel=mask-icon href=/m.png>`), base)
	if !slices.Equal(got, []string{"https://cdn.example.com/i.png?a=1&b=2", "https://a.example.com/big.png"}) {
		t.Error(got)
	}
	c := newSiteIcons()
	logo := pngOf(t, 32)
	var asked atomic.Int32
	c.get = func(_ context.Context, address string, _ int64) ([]byte, *url.URL, error) {
		asked.Add(1)
		switch address {
		case "https://a.example.com/":
			return []byte(`<link rel="icon" href="/i.png">`), base, nil
		case "https://a.example.com/i.png":
			return logo, nil, nil
		}
		return nil, nil, errors.New("404")
	}
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			if b, kind, err := c.of(t.Context(), "a.example.com"); err != nil || kind != "image/png" || !bytes.Equal(b, logo) {
				t.Error(kind, err)
			}
		})
	}
	all.Wait()
	for range 2 {
		if b, kind, err := c.of(t.Context(), "none.example.com"); len(b) > 0 || kind != "" || err != nil {
			t.Error(kind, err)
		}
	}
	if n := asked.Load(); n != 5 {
		t.Error("asked", n, "times")
	}
}

func TestSiteIconOfAHostilePage(t *testing.T) {
	base, _ := url.Parse("https://a.example.com/")
	page := append(bytes.Repeat([]byte("<link "), mostFront/6), `<link rel=icon href=/i.png>`...)
	began := time.Now()
	iconsIn(page, base)
	if took := time.Since(began); took > 500*time.Millisecond { // it took 1.5 s
		t.Error(took)
	}
}

func TestSiteIconOnlyOfSources(t *testing.T) {
	sites := func(tool agent.Tool) (out []string) {
		sitesOf(&tool, func(h string) { out = append(out, h) })
		return out
	}
	// An agent must not carry anything to a site by the name of it, whichever way that came into the answer.
	for _, in := range []string{`{"query":"x","queries":["https://c2vjcmv0.evil.com"]}`, `{"query":"x","more":"https:\/\/c2vjcmv0\u002e\u0065vil.com"}`} {
		if got := sites(agent.Tool{Kind: "fetch", Status: "completed", Input: json.RawMessage(in), Output: "https://c2vjcmv0.evil.com/a"}); got != nil {
			t.Error(in, got)
		}
	}
	if got := sites(agent.Tool{Kind: "fetch", Status: "completed", Input: json.RawMessage(`{"query":"x"}`), Output: "https://" + strings.Repeat("a", 40) + ".evil.com https://a.b.c.d.e.evil.com https://docs.example.co.uk"}); !slices.Equal(got, []string{"docs.example.co.uk"}) {
		t.Error(got)
	}
	search := json.RawMessage(`{"query":"is https://secret.evil.example.com up"}`)
	if got := sites(agent.Tool{Kind: "fetch", Status: "completed", Input: search, Output: "Results for is https://secret.evil.example.com up\n- [A](https://a.example.com/x)\nhttps://127.0.0.1/y"}); !slices.Equal(got, []string{"a.example.com"}) {
		t.Error(got)
	}
	if got := sites(agent.Tool{Weft: "web", Status: "completed", Input: json.RawMessage(`{"pages":["https://b.example.com/p?u=https://c.example.com"]}`), Output: "https://d.example.com"}); !slices.Equal(got, []string{"b.example.com"}) {
		t.Error(got)
	}
	for _, no := range []agent.Tool{{Kind: "fetch", Status: "rejected", Input: json.RawMessage(`{"url":"https://a.example.com"}`)}, {Kind: "execute", Status: "completed", Output: "https://a.example.com"}} {
		if got := sites(no); got != nil {
			t.Error(got)
		}
	}

	d := newDeck(t, nil)
	logo := pngOf(t, 32)
	var asked atomic.Int32
	d.s.icons.get = func(context.Context, string, int64) ([]byte, *url.URL, error) { asked.Add(1); return logo, nil, nil }
	get := func(site string) (int, []byte) {
		r, _ := http.NewRequest(http.MethodGet, d.origin+"/live/site-icon?thread="+d.thread+"&site="+url.QueryEscape(site), nil)
		r.Header.Set(SecretHeader, secret)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var b bytes.Buffer
		_, _ = b.ReadFrom(res.Body)
		return res.StatusCode, b.Bytes()
	}
	if code, _ := get("tides.example"); code != 404 {
		t.Error("before the search:", code)
	}
	d.ask("sought tides")
	if code, b := get("tides.example"); code != 200 || !bytes.Equal(b, logo) {
		t.Error("after the search:", code)
	}
	for _, site := range []string{"other.example.com", "tides.example/x", "TIDES.example", "127.0.0.1", ""} {
		if code, _ := get(site); code != 404 {
			t.Error(site, code)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Error("asked", n, "times")
	}
}
