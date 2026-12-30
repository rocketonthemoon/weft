package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/tools"
	"github.com/zalando/go-keyring"
)

// WebSearch answers searches, and reads files such as PDFs. It works without a key, up to a limit per day.
const WebSearch = "https://mcp.exa.ai/mcp"

const (
	webKeyService = "weft web search"
	webKeyName    = "key"
	mostPages     = 5
	mostPageText  = 18_000 // less than mostQuoted, so that from counts what the agent really got
)

// Without a key the service only answers a direct IPv4 connection.
var webClient = &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{
	Proxy: http.ProxyFromEnvironment,
	DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp4", addr)
	},
	TLSHandshakeTimeout: 10 * time.Second,
}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *Server) webRoutes() {
	has := func() (any, error) {
		_, err := keyring.Get(webKeyService, webKeyName)
		return map[string]bool{"key": err == nil}, nil
	}
	s.handle("GET /live/web", func(*http.Request) (any, error) { return has() })
	s.handle("POST /live/web", func(r *http.Request) (any, error) {
		var in struct {
			Key string `json:"key"`
		}
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		in.Key = strings.TrimSpace(in.Key)
		if strings.ContainsFunc(in.Key, func(r rune) bool { return r <= ' ' || r > '~' }) {
			return nil, agent.Refused("That is not a key.")
		}
		var err error
		if in.Key != "" {
			err = keyring.Set(webKeyService, webKeyName, in.Key)
		} else if err = keyring.Delete(webKeyService, webKeyName); errors.Is(err, keyring.ErrNotFound) {
			err = nil
		}
		if err != nil {
			return nil, agent.Refused("The key store of this computer did not take that: " + err.Error())
		}
		return has()
	})
}

// webTools searches the web and reads its pages.
func (s *Server) webTools() {
	type looking struct {
		Search string   `json:"search,omitempty" about:"what to find: describe the ideal page in words"`
		Pages  []string `json:"pages,omitempty" about:"or addresses to read, at most 5"`
		From   int      `json:"from,omitempty" about:"the character to go on from in a long page"`
	}
	h := add(s, "web", "Use the web", danger, "Searches the web, or reads pages of it, such as from a search. Pages open in a tab of weft, where the person sees them. For your running app use page_read. Never put secrets or code of the project into a search.",
		func(_ context.Context, u use, in looking) (words, error) {
			in.Search = strings.TrimSpace(in.Search)
			if (in.Search == "") == (len(in.Pages) == 0) {
				return words{}, tools.Mistake("Give a search, or pages to read.")
			}
			if in.From > 0 {
				if in.Search != "" {
					return words{}, tools.Mistake("from is only for reading a single page, not a search.")
				}
				if len(in.Pages) > 1 {
					return words{}, tools.Mistake("from is only for reading a single page.")
				}
			}
			if in.Search != "" {
				if len(in.Search) > 1000 {
					return words{}, tools.Mistake("That is too long for a search.")
				}
				return words{text: "Search the web: " + in.Search, mild: true}, nil
			}
			if len(in.Pages) > mostPages {
				return words{}, tools.Mistake(fmt.Sprintf("At most %d pages at once.", mostPages))
			}
			thread, _ := u.Thread()
			w := words{text: "Read on the web:\n" + strings.Join(in.Pages, "\n"), mild: true}
			host := ""
			for i, p := range in.Pages {
				h, err := webHost(p)
				if err != nil {
					return words{}, err
				}
				// An address can carry something out of the project. One that a search gave does not.
				if !s.found(thread, p) {
					w.mild = false
				}
				if i > 0 && h != host {
					h = "-"
				}
				host = h
			}
			if host != "-" {
				w.rule, w.always = host, "reading pages of "+host
			}
			return w, nil
		},
		func(ctx context.Context, u use, in looking) (tools.Result, error) {
			thread, _ := u.Thread()
			var got browsed
			if in.From > 0 {
				got.Pages = s.readBefore(thread, in.Pages)
			}
			if got.Pages == nil {
				if err := s.inWindow(ctx, u, "web", browsing{in.Search, in.Pages}, &got); err != nil {
					if text, _ := said(err); strings.Contains(text, "They stopped the search") || strings.Contains(text, "The person closed the tab") {
						u.Stopped("web")
					}
					return tools.Result{}, err
				}
				s.keepRead(thread, in.Pages, got.Pages)
			}
			if in.Search != "" && !got.Exa {
				return tools.Result{Text: quoted("from the web", s.results(thread, got))}, nil
			}
			if in.Search != "" {
				text, err := s.askWeb(ctx, "web_search_exa", map[string]any{"query": in.Search, "objective": in.Search, "numResults": mostOfOne})
				if err != nil {
					return tools.Result{}, err
				}
				var list []string
				for _, m := range resultLine.FindAllStringSubmatch(text, mostOfOne) {
					list = append(list, m[1])
				}
				s.find(thread, list)
				return tools.Result{Text: quoted("from the web", text)}, nil
			}
			text, err := s.pageTexts(ctx, got.Pages, max(0, in.From))
			if err != nil {
				return tools.Result{}, err
			}
			return tools.Result{Text: quoted("from the web", text)}, nil
		})
	h.Outside = true
}

// browsing is what weft's own browser does for an agent, in a tab that the person sees.
type browsing struct {
	Search string   `json:"search,omitempty"`
	Pages  []string `json:"pages,omitempty"`
}

// webPage is one page as the browser read it. Exa: the browser can't read it, and the search service may.
type webPage struct {
	Address, Title, Text, No string
	Exa                      bool
}

type browsed struct {
	Exa   bool // the person wants searches with the search service
	Text  string
	Found []struct{ Address, Title, Says string }
	Pages []webPage
}

const mostResults = 8

// ownWords is how the search service says how to go on. An agent of weft has another tool for it.
var ownWords = regexp.MustCompile(`(?i)Call web_fetch_exa[^\n]*?offset\W{1,3}(\d+)`)

// lastRead is what a thread read last in the browser, so that going on in a long page does not load it again.
type lastRead struct {
	at    time.Time
	pages []readPage // the last ones are at the end
}

type readPage struct {
	asked string
	webPage
}

const mostRead = 10

const readStays = 10 * time.Minute

func (s *Server) keepRead(thread string, asked []string, pages []webPage) {
	s.webMu.Lock()
	defer s.webMu.Unlock()
	if s.webRead == nil {
		s.webRead = map[string]lastRead{}
	}
	for t, r := range s.webRead {
		if time.Since(r.at) > readStays {
			delete(s.webRead, t)
		}
	}
	if len(asked) != len(pages) || len(pages) == 0 {
		return
	}
	list := s.webRead[thread].pages
	for i, p := range pages {
		if p.No == "" && !p.Exa {
			list = append(slices.DeleteFunc(list, func(x readPage) bool { return x.asked == asked[i] }), readPage{asked[i], p})
		}
	}
	s.webRead[thread] = lastRead{time.Now(), list[max(0, len(list)-mostRead):]}
}

// readBefore gives the pages as they were read, or nil if one of them is not there any more.
func (s *Server) readBefore(thread string, asked []string) []webPage {
	s.webMu.Lock()
	defer s.webMu.Unlock()
	r := s.webRead[thread]
	if time.Since(r.at) > readStays {
		return nil
	}
	var out []webPage
	for _, a := range asked {
		i := slices.IndexFunc(r.pages, func(p readPage) bool { return p.asked == a || p.Address == a })
		if i < 0 {
			return nil
		}
		out = append(out, r.pages[i].webPage)
	}
	return out
}

// results says what a search in the browser gave.
func (s *Server) results(thread string, got browsed) string {
	var b strings.Builder
	var list []string
	for _, f := range got.Found[:min(len(got.Found), mostResults)] {
		if _, err := webHost(f.Address); err != nil {
			continue
		}
		list = append(list, f.Address)
		fmt.Fprintf(&b, "Title: %s\nURL: %s\n%s\n\n", oneLine(f.Title), f.Address, f.Says)
	}
	s.find(thread, list)
	if len(list) == 0 {
		return "The search page shows no results. It says:\n" + cutAt(got.Text, 0, 2000)
	}
	return strings.TrimSpace(b.String())
}

// cutAt gives a part of a text, counted in characters, and how to go on if there is more.
func cutAt(text string, from, most int) string {
	r := []rune(text)
	end := min(len(r), from+most)
	if from >= len(r) && from > 0 {
		return fmt.Sprintf("There is nothing after character %d. The page has %d.", from, len(r))
	}
	if end < len(r) {
		return fmt.Sprintf("%s\n(The page has %d characters. Go on with from %d.)", string(r[from:end]), len(r), end)
	}
	return string(r[from:end])
}

// roomFor shares out what an answer can hold: what a short page leaves goes to the long ones.
func roomFor(pages []webPage, from int) []int {
	need := make([]int, len(pages))
	order := make([]int, len(pages))
	for i, p := range pages {
		order[i] = i
		switch {
		case p.Exa:
			need[i] = mostPageText // how long it is shows only later
		case p.No == "":
			need[i] = min(mostPageText, max(0, utf8.RuneCountInString(p.Text)-from))
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return need[a] - need[b] })
	room, left := make([]int, len(pages)), mostPageText
	for n, i := range order {
		if room[i] = left / (len(order) - n); need[i] < room[i] {
			left -= need[i]
		} else {
			left -= room[i]
		}
	}
	return room
}

// pageTexts puts together what the browser read. What is a file goes to the search service, if the person uses that.
func (s *Server) pageTexts(ctx context.Context, pages []webPage, from int) (string, error) {
	if len(pages) == 0 {
		return "", badReply
	}
	room, read := roomFor(pages, from), 0
	var out []string
	var last error
	for i, p := range pages {
		most := room[i]
		text, err := "", error(agent.Refused(p.No))
		switch {
		case p.Exa:
			text, err = s.askWeb(ctx, "web_fetch_exa", map[string]any{"urls": []string{p.Address}, "maxCharacters": most, "offset": from})
			text = ownWords.ReplaceAllStringFunc(text, func(m string) string { return "Go on with from " + ownWords.FindStringSubmatch(m)[1] })
		case p.No == "":
			text, err = fmt.Sprintf("Title: %s\nURL: %s\n%s", oneLine(p.Title), p.Address, cutAt(p.Text, from, most)), nil
		}
		if err != nil {
			last = err
			text = fmt.Sprintf("URL: %s\nThis was not read: %s", p.Address, err)
		} else {
			read++
		}
		out = append(out, text)
	}
	if read == 0 {
		if len(pages) == 1 {
			return "", last
		}
		return "", tools.Mistake(strings.Join(out, "\n\n"))
	}
	return strings.Join(out, "\n\n"), nil
}

var resultLine = regexp.MustCompile(`(?m)^(?:Title: .*\n)?URL: (https?://\S+)$`)

const (
	mostFound = 500
	mostOfOne = 6 // as many as a search asks for; the text of a page can hold lines that look the same
)

// find remembers the addresses that a search of a thread gave.
func (s *Server) find(thread string, addresses []string) {
	s.webMu.Lock()
	defer s.webMu.Unlock()
	if s.webFound == nil {
		s.webFound = map[string][]string{}
	}
	list := s.webFound[thread]
	for _, a := range addresses {
		if !slices.Contains(list, a) {
			list = append(list, a)
		}
	}
	s.webFound[thread] = list[max(0, len(list)-mostFound):]
}

func (s *Server) found(thread, address string) bool {
	s.webMu.Lock()
	defer s.webMu.Unlock()
	return slices.Contains(s.webFound[thread], address)
}

// webHost checks that an address is one of the public web.
func webHost(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil || strings.ContainsFunc(address, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", tools.Mistake("Give full addresses, such as https://example.com/page.")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	_, ip := netip.ParseAddr(host)
	if ip == nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || nonCanonicalIP(host) {
		return "", tools.Mistake("That is not on the public web. For the running app use page_read.")
	}
	return host, nil
}

// nonCanonicalIP rejects numeric, octal, hex, and shorthand IPv4 forms (inet_aton)
// that netip.ParseAddr does not parse as canonical IP addresses.
func nonCanonicalIP(host string) bool {
	last := host[strings.LastIndexByte(host, '.')+1:]
	if last == "" {
		return true
	}
	if strings.HasPrefix(last, "0x") {
		rest := last[2:]
		return rest == "" || !strings.ContainsFunc(rest, func(r rune) bool {
			return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f')
		})
	}
	return !strings.ContainsFunc(last, func(r rune) bool {
		return r < '0' || r > '9'
	})
}

// askWeb asks the search service. Nothing about the person or the project goes with it but what is in args.
func (s *Server) askWeb(ctx context.Context, tool string, args map[string]any) (string, error) {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		return "", err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.Web, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("User-Agent", "weft")
	key, _ := keyring.Get(webKeyService, webKeyName)
	if key != "" {
		r.Header.Set("x-api-key", key)
	}
	res, err := webClient.Do(r)
	if ctx.Err() != nil {
		return "", agent.Refused("The person stopped this.")
	}
	if err != nil {
		return "", agent.Refused("The web search does not answer. Is this computer online?")
	}
	defer func() { _ = res.Body.Close() }()
	usedUp := agent.Refused("The free searches are used up for now. The person can wait, or add their own key in weft's settings.")
	if key != "" {
		usedUp = "The limit of the person's search key is reached for now."
	}
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return "", usedUp
	case (res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden) && key == "":
		return "", agent.Refused("The web search wants a key from here. The person can add one in weft's settings.")
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return "", agent.Refused("The web search does not take the person's key. They can change it in weft's settings.")
	case res.StatusCode != http.StatusOK:
		return "", agent.Refused(fmt.Sprintf("The web search does not work now (it answered %d).", res.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return "", agent.Refused("The web search broke off in the middle. Try again.")
	}
	text, err := webAnswer(b)
	// The service also says this with a status of 200.
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "rate limit") {
		return "", usedUp
	}
	return text, err
}

// webAnswer takes the text out of an answer, which is JSON or a stream of events with one.
func webAnswer(b []byte) (string, error) {
	var out struct {
		Result *struct {
			Content []struct{ Type, Text string }
			IsError bool
		}
	}
	for line := range bytes.Lines(b) {
		line = bytes.TrimSpace(line)
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			line = data
		}
		if json.Unmarshal(line, &out) == nil && out.Result != nil {
			break
		}
	}
	if out.Result == nil && json.Unmarshal(b, &out) != nil || out.Result == nil {
		return "", agent.Refused("The web search gave an answer that weft can't read.")
	}
	var text []string
	for _, c := range out.Result.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			text = append(text, strings.ToValidUTF8(c.Text, ""))
		}
	}
	all := strings.Join(text, "\n")
	if out.Result.IsError {
		return "", agent.Refused("The web search could not do that. It says: " + oneLine(all))
	}
	if all == "" {
		return "Nothing was found.", nil
	}
	return all, nil
}
