package live

import (
	"context"
	"fmt"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/tools"
)

// seen is what the window gives for a page: what weft says, and what the page says.
type seen struct {
	Text  string   `json:"text"`
	Page  string   `json:"page"`
	Says  string   `json:"says"`
	PNG   []byte   `json:"png"`
	Names []string `json:"names"` // of the elements that were asked about, in their order
}

type onPage struct {
	Page string `json:"page,omitempty" about:"path such as /trips; left out: the page you used last"`
}

// step is one thing that an agent does on a page.
type step struct {
	Do      string `json:"do" one:"click|double|type|add|keys|choose|scroll" about:"type replaces what is in the field, add writes behind it"`
	Element string `json:"element,omitempty" about:"its name from page_read, such as kd12"`
	Text    string `json:"text,omitempty" about:"what to type; keys such as Enter or Control+a; the option to choose; scroll: up, down, top, bottom"`
}

const mostSteps = 30

// check finds what is missing in a step before the person is asked.
func (p step) check() string {
	switch p.Do {
	case "click", "double":
		if p.Element == "" {
			return "needs an element"
		}
	case "type", "add", "choose":
		if p.Element == "" || p.Do != "type" && strings.TrimSpace(p.Text) == "" {
			return "needs an element and a text"
		}
	case "keys":
		if strings.TrimSpace(p.Text) == "" {
			return "needs the keys as text"
		}
	case "scroll":
		if p.Element == "" && p.Text != "up" && p.Text != "down" && p.Text != "top" && p.Text != "bottom" {
			return "needs an element, or up, down, top or bottom as text"
		}
	}
	return ""
}

// words says a step to the person. name is the element's.
func (p step) words(name string) string {
	switch p.Do {
	case "click":
		return "Click " + name
	case "double":
		return "Double-click " + name
	case "type":
		if p.Text == "" {
			return "Empty " + name
		}
		return "Type “" + begins(p.Text) + "” into " + name
	case "add":
		return "Add “" + begins(p.Text) + "” to " + name
	case "keys":
		return "Press " + begins(p.Text)
	case "choose":
		return "Choose “" + begins(p.Text) + "” in " + name
	}
	if p.Element != "" {
		return "Scroll to " + name
	}
	return "Scroll " + map[string]string{"up": "up", "down": "down", "top": "to the top", "bottom": "to the bottom"}[p.Text]
}

// pageTools uses the live pages on the canvas, the ones that the person sees.
func (s *Server) pageTools() {
	add(s, "page_read", "Read a page", looks, "Reads a page of the running app: text, links, buttons and fields in order, each with a name in brackets to use in page_do.", nil,
		func(ctx context.Context, u use, in struct {
			Page   string `json:"page,omitempty" about:"path such as /trips; left out: the page you used last"`
			Within string `json:"within,omitempty" about:"only what is inside this element"`
			From   int    `json:"from,omitempty" about:"the line to go on from"`
			Mode   string `json:"mode,omitempty" one:"full|compact|interactive" about:"full by default; interactive keeps actionable elements, headings and landmarks"`
		}) (tools.Result, error) {
			return s.onPage(ctx, u, "read", in)
		})
	add(s, "page_picture", "Take a picture of a page", looks, "Gives a picture of a page as the person sees it. For an address with ?a=1 behind it, give all of it.", nil,
		func(ctx context.Context, u use, in onPage) (tools.Result, error) {
			return s.onPage(ctx, u, "picture", in)
		})
	add(s, "design_picture", "Take a picture of a design", looks, "Picture of an artboard in a .weft design file: plain HTML/CSS where each top-level <section data-board=\"Name\"> is an artboard (no scripts). Edit with file tools; weft previews live.", nil,
		func(ctx context.Context, u use, in struct {
			File     string `json:"file" about:"the design, such as design.weft"`
			Artboard string `json:"artboard,omitempty" about:"its name; left out: the first one"`
		}) (tools.Result, error) {
			return s.onPage(ctx, u, "design", in)
		})
	add(s, "page_log", "Read the log of a page", looks, "Gives the last console messages, errors and failed requests of a page.", nil,
		func(ctx context.Context, u use, in struct {
			Page   string `json:"page,omitempty" about:"path; default: last"`
			Level  string `json:"level,omitempty" one:"log|warn|error|info|debug|network"`
			Kind   string `json:"kind,omitempty" one:"console|network"`
			Since  string `json:"since,omitempty" about:"ISO/ms"`
			Limit  int    `json:"limit,omitempty"`
			Search string `json:"search,omitempty"`
			Clear  bool   `json:"clear,omitempty"`
		}) (tools.Result, error) {
			return s.onPage(ctx, u, "log", in)
		})
	add(s, "page_wait", "Wait for a page", looks, "Waits until a page has loaded, or shows a text.", nil,
		func(ctx context.Context, u use, in struct {
			Page    string `json:"page,omitempty" about:"path such as /trips; left out: the page you used last"`
			Text    string `json:"text,omitempty"`
			Gone    bool   `json:"gone,omitempty" about:"until the text is gone"`
			Seconds int    `json:"seconds,omitempty" about:"at most; 10 if left out, up to 120"`
		}) (tools.Result, error) {
			return s.onPage(ctx, u, "wait", in)
		})
	type address struct {
		Page       string `json:"page" about:"path in the app, such as /search?q=ferry"`
		Match      string `json:"match,omitempty" one:"path|exact" about:"path reuses same-path artboard; exact keeps distinct ?query slots (default with ?query)"`
		HardReload bool   `json:"hardReload,omitempty" about:"flush the browser cache before reloading"`
		Screenshot bool   `json:"screenshot,omitempty" about:"also return a picture of the page"`
		Quiet      bool   `json:"quiet,omitempty" about:"omit the page text outline; only return status, errors and any picture"`
	}
	add(s, "page_open", "Open a page", usual, "Shows a page of the app on the canvas, or loads it again. Gives what is on it, as page_read does unless quiet is true. Use hardReload to flush the cache and screenshot for a picture.",
		func(_ context.Context, _ use, in address) (words, error) {
			if in.HardReload {
				return words{text: "Hard-reload " + oneLine(in.Page)}, nil
			}
			return words{text: "Open " + oneLine(in.Page)}, nil
		},
		func(ctx context.Context, u use, in address) (tools.Result, error) {
			return s.onPage(ctx, u, "open", in)
		})
	type steps struct {
		Page       string `json:"page,omitempty" about:"path such as /trips; left out: the page you used last"`
		Steps      []step `json:"steps"`
		Screenshot bool   `json:"screenshot,omitempty" about:"also return a picture of the page after the steps"`
		Quiet      bool   `json:"quiet,omitempty" about:"omit the changed-text dump; only return status, errors and any picture"`
	}
	add(s, "page_do", "Use a page", usual, "Uses a page as the person would, with real clicks and keys. Give all steps that you know at once, such as a whole form. It stops at the first that does not work, and gives what changed on the page (or a picture when screenshot is true).",
		func(ctx context.Context, u use, in steps) (words, error) {
			if len(in.Steps) == 0 {
				return words{}, tools.Mistake("Give at least one step.")
			}
			if len(in.Steps) > mostSteps {
				return words{}, tools.Mistake(fmt.Sprintf("At most %d steps at once.", mostSteps))
			}
			for i, p := range in.Steps {
				if why := p.check(); why != "" {
					return words{}, tools.Mistake(fmt.Sprintf("Step %d (%s) %s.", i+1, p.Do, why))
				}
			}
			var is seen
			if err := s.inWindow(ctx, u, "about", in, &is); err != nil {
				return words{}, err
			}
			if len(is.Names) != len(in.Steps) {
				return words{}, badReply
			}
			var lines []string
			for i, p := range in.Steps {
				lines = append(lines, p.words(oneLine(is.Names[i])))
			}
			if len(lines) == 1 {
				return words{text: lines[0] + " on " + oneLine(is.Page)}, nil
			}
			return words{text: "On " + oneLine(is.Page) + ":\n" + strings.Join(lines, "\n")}, nil
		},
		func(ctx context.Context, u use, in steps) (tools.Result, error) { return s.onPage(ctx, u, "do", in) })
	type code struct {
		Page string `json:"page,omitempty" about:"path such as /trips; left out: the page you used last"`
		Code string `json:"code" about:"body of an async function; what it returns comes back as JSON"`
	}
	add(s, "page_run", "Run code in a page", danger, "Runs your own JavaScript in a page, for what the other tools can't do.",
		func(ctx context.Context, u use, in code) (words, error) {
			var is seen
			err := s.inWindow(ctx, u, "about", onPage{in.Page}, &is)
			return words{text: "Run this code in " + oneLine(is.Page) + ":\n" + in.Code}, err
		},
		func(ctx context.Context, u use, in code) (tools.Result, error) { return s.onPage(ctx, u, "run", in) })
}

func (s *Server) onPage(ctx context.Context, u use, what string, in any) (tools.Result, error) {
	var got seen
	if err := s.inWindow(ctx, u, what, in, &got); err != nil {
		return tools.Result{}, err
	}
	out := tools.Result{Text: got.Text, PNG: got.PNG}
	if got.Says != "" {
		out.Text = strings.TrimSpace(out.Text + "\n" + quoted("from the page "+got.Page, got.Says))
	}
	return out, nil
}

// begins is oneLine for a question: it says if there is more.
func begins(text string) string {
	all, r := strings.Join(strings.Fields(text), " "), []rune(oneLine(text))
	if more := len([]rune(all)) - len(r) + 1; more > 1 {
		return fmt.Sprintf("%s (and %d more characters)", string(r), more)
	}
	return all
}

// oneLine makes a text fit into one line without ANSI escapes, control chars, or bidi overrides.
func oneLine(text string) string {
	r := []rune(strings.Join(strings.Fields(agent.Clean(text)), " "))
	if len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return string(r)
}
