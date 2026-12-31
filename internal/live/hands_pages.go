package live

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/tools"
)

// seen is what the window gives for a page: what weft says, and what the page says.
type seen struct {
	Text   string        `json:"text"`
	Page   string        `json:"page"`
	Says   string        `json:"says"`
	PNG    []byte        `json:"png"`
	PNGs   [][]byte      `json:"pngs,omitempty"`
	JPEG   []byte        `json:"jpeg,omitempty"`
	Motion *motionReport `json:"motion,omitempty"`
	Names  []string      `json:"names"` // of the elements that were asked about, in their order
}

type onPage struct {
	Page string `json:"page,omitempty" about:"path; default: last"`
}

// step is one thing that an agent does on a page.
type step struct {
	Do       string `json:"do" one:"click|double|hover|rightClick|drag|wheel|type|add|keys|choose|scroll|expect" about:"type replaces, add appends"`
	Element  string `json:"element,omitempty" about:"id from page_read"`
	Selector string `json:"selector,omitempty" about:"CSS selector"`
	Role     string `json:"role,omitempty" about:"with text: target role"`
	Text     string `json:"text,omitempty" about:"value, keys, option, dir, or assert text"`
	To       string `json:"to,omitempty" about:"drag target"`
	Expect   string `json:"expect,omitempty" one:"visible|gone|url|count|noErrors"`
	Count    *int   `json:"count,omitempty" about:"for expect:count"`
}

const mostSteps = 30

func (p step) hasTarget() bool {
	return p.Element != "" || strings.TrimSpace(p.Selector) != "" || p.Role != ""
}

func (p step) targetLabel(name string) string {
	if name != "" {
		return name
	}
	if s := strings.TrimSpace(p.Selector); s != "" {
		return oneLine(s)
	}
	if p.Role != "" {
		if p.Text != "" {
			return oneLine(p.Role + " “" + begins(p.Text) + "”")
		}
		return oneLine(p.Role)
	}
	return oneLine(p.Element)
}

// check finds what is missing in a step before the person is asked.
func (p step) check() string {
	switch p.Do {
	case "click", "double", "hover", "rightClick":
		if !p.hasTarget() {
			return "needs an element, selector, or role"
		}
	case "drag":
		if !p.hasTarget() || strings.TrimSpace(p.To) == "" {
			return "needs an element/selector/role and a to target"
		}
	case "wheel":
		if !p.hasTarget() && strings.TrimSpace(p.Text) == "" {
			return "needs a target or a direction (up, down, left, right, or dx,dy) as text"
		}
	case "type", "add":
		if (p.Element == "" && strings.TrimSpace(p.Selector) == "") || p.Do != "type" && strings.TrimSpace(p.Text) == "" {
			return "needs an element and a text"
		}
	case "choose":
		if !p.hasTarget() || strings.TrimSpace(p.Text) == "" {
			return "needs an element and a text"
		}
	case "keys":
		if strings.TrimSpace(p.Text) == "" {
			return "needs the keys as text"
		}
	case "scroll":
		if !p.hasTarget() && p.Text != "up" && p.Text != "down" && p.Text != "top" && p.Text != "bottom" {
			return "needs an element, selector, role, or up, down, top or bottom as text"
		}
	case "expect":
		switch p.Expect {
		case "visible", "gone":
			if !p.hasTarget() && strings.TrimSpace(p.Text) == "" {
				return "needs a target or text"
			}
		case "url":
			if strings.TrimSpace(p.Text) == "" {
				return "needs url text"
			}
		case "count":
			if !p.hasTarget() || p.Count == nil || *p.Count < 0 {
				return "needs a target and a non-negative count"
			}
		case "noErrors":
		default:
			return "needs expect to be visible, gone, url, count or noErrors"
		}
	default:
		return "has an unknown action"
	}
	return ""
}

// words says a step to the person. name is the element's.
func (p step) words(name string) string {
	who := p.targetLabel(name)
	switch p.Do {
	case "click":
		return "Click " + who
	case "double":
		return "Double-click " + who
	case "hover":
		return "Hover over " + who
	case "rightClick":
		return "Right-click " + who
	case "drag":
		return "Drag " + who + " to " + oneLine(p.To)
	case "wheel":
		if who != "" {
			return "Scroll wheel on " + who
		}
		return "Scroll wheel " + begins(p.Text)
	case "type":
		if p.Text == "" {
			return "Empty " + who
		}
		return "Type “" + begins(p.Text) + "” into " + who
	case "add":
		return "Add “" + begins(p.Text) + "” to " + who
	case "keys":
		return "Press " + begins(p.Text)
	case "choose":
		return "Choose “" + begins(p.Text) + "” in " + who
	case "expect":
		switch p.Expect {
		case "visible":
			return "Expect " + p.expectWhat(who) + " visible"
		case "gone":
			return "Expect " + p.expectWhat(who) + " gone"
		case "url":
			return "Expect URL to match “" + begins(p.Text) + "”"
		case "count":
			if p.Count != nil {
				return fmt.Sprintf("Expect %d matching %s", *p.Count, who)
			}
			return "Expect count for " + who
		case "noErrors":
			return "Expect no page errors"
		}
	case "scroll":
		if p.hasTarget() {
			return "Scroll to " + who
		}
		return "Scroll " + map[string]string{"up": "up", "down": "down", "top": "to the top", "bottom": "to the bottom"}[p.Text]
	}
	return "Unknown action " + oneLine(p.Do)
}

func (p step) expectWhat(who string) string {
	if who != "" {
		return who
	}
	return "“" + begins(p.Text) + "”"
}

// pageTools uses the live pages on the canvas, the ones that the person sees.
func (s *Server) pageTools() {
	add(s, "page_read", "Read a page", looks, "Reads app page text, links, buttons and fields with [id] tags for page_do.", nil,
		func(ctx context.Context, u use, in struct {
			Page   string `json:"page,omitempty" about:"path; default: last"`
			Within string `json:"within,omitempty" about:"id or selector"`
			From   int    `json:"from,omitempty" about:"start line"`
			Mode   string `json:"mode,omitempty" one:"full|compact|interactive" about:"interactive: controls, headings, landmarks"`
		}) (tools.Result, error) {
			return s.onPage(ctx, u, "read", in)
		}).alwaysLoad()
	add(s, "page_picture", "Take a picture of a page", looks, "PNG of a page (viewport, fullPage, element, scale, diff).", nil,
		func(ctx context.Context, u use, in struct {
			Page      string `json:"page,omitempty" about:"path; default: last"`
			Viewport  string `json:"viewport,omitempty" about:"WxH, e.g. 390x844"`
			FullPage  bool   `json:"fullPage,omitempty"`
			Element   string `json:"element,omitempty" about:"id or selector"`
			Scale     int    `json:"scale,omitempty" about:"1 or 2"`
			Baseline  string `json:"baseline,omitempty" one:"save|compare"`
			CompareTo string `json:"compareTo,omitempty" about:"slot or file.weft#board"`
		}) (tools.Result, error) {
			if in.Scale != 0 && in.Scale != 1 && in.Scale != 2 {
				return tools.Result{}, tools.Mistake("scale has to be 1 or 2.")
			}
			if _, _, err := parseViewport(in.Viewport); err != nil {
				return tools.Result{}, err
			}
			return s.onPage(ctx, u, "picture", in)
		}).alwaysLoad()
	add(s, "page_audit", "Audit a page", looks, "Layout, img, a11y, contrast checks.", nil,
		func(ctx context.Context, u use, in onPage) (tools.Result, error) {
			return s.onPage(ctx, u, "audit", in)
		})
	add(s, "design_list", "List designs", looks, "Lists .weft files, or artboard metadata (name, size, count) in file.", nil,
		func(ctx context.Context, u use, in struct {
			File string `json:"file,omitempty" about:"design.weft"`
		}) (tools.Result, error) {
			return s.onPage(ctx, u, "design_list", in)
		})
	add(s, "design_picture", "Picture a design", looks, "PNG of .weft artboard(s) (<section data-board=\"Name\">, no scripts).", nil,
		func(ctx context.Context, u use, in struct {
			File      string   `json:"file" about:"design.weft"`
			Artboard  string   `json:"artboard,omitempty" about:"default: first"`
			Artboards []string `json:"artboards,omitempty" about:"batch names"`
			Scale     int      `json:"scale,omitempty" about:"1 or 2"`
		}) (tools.Result, error) {
			if in.Scale != 0 && in.Scale != 1 && in.Scale != 2 {
				return tools.Result{}, tools.Mistake("scale has to be 1 or 2.")
			}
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
	add(s, "page_wait", "Wait for a page", looks, "Waits until a page loads or shows text.", nil,
		func(ctx context.Context, u use, in struct {
			Page    string `json:"page,omitempty" about:"path; default: last"`
			Text    string `json:"text,omitempty"`
			Gone    bool   `json:"gone,omitempty" about:"until text is gone"`
			Seconds int    `json:"seconds,omitempty" about:"max wait (default 10, max 120)"`
		}) (tools.Result, error) {
			return s.onPage(ctx, u, "wait", in)
		})
	type address struct {
		Page       string `json:"page" about:"app path, e.g. /search?q=ferry"`
		Match      string `json:"match,omitempty" one:"path|exact" about:"exact keeps ?query (default w/ ?query)"`
		HardReload bool   `json:"hardReload,omitempty" about:"flush cache"`
		Screenshot bool   `json:"screenshot,omitempty" about:"also return picture"`
		Quiet      bool   `json:"quiet,omitempty" about:"omit outline"`
	}
	add(s, "page_open", "Open a page", usual, "Opens or reloads an app page on the canvas and reads it unless quiet.",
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
		Page       string `json:"page,omitempty" about:"path; default: last"`
		Steps      []step `json:"steps"`
		Screenshot bool   `json:"screenshot,omitempty" about:"return picture"`
		Quiet      bool   `json:"quiet,omitempty" about:"omit diff"`
	}
	add(s, "page_do", "Use a page", usual, "Acts on a page with real clicks and keys. Stops at first failure; returns diff (or picture).",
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
		func(ctx context.Context, u use, in steps) (tools.Result, error) { return s.onPage(ctx, u, "do", in) }).alwaysLoad()
	type code struct {
		Page string `json:"page,omitempty" about:"path; default: last"`
		Code string `json:"code" about:"async fn body; returns JSON"`
	}
	add(s, "page_run", "Run code in a page", danger, "Runs JS in a page for what other tools can't do.",
		func(ctx context.Context, u use, in code) (words, error) {
			var is seen
			err := s.inWindow(ctx, u, "about", onPage{in.Page}, &is)
			return words{text: "Run this code in " + oneLine(is.Page) + ":\n" + in.Code}, err
		},
		func(ctx context.Context, u use, in code) (tools.Result, error) { return s.onPage(ctx, u, "run", in) })
	s.variationTools()
}

func parseViewport(raw string) (int, int, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 0, 0, nil
	}
	ws, hs, ok := strings.Cut(strings.ToLower(v), "x")
	if !ok {
		return 0, 0, tools.Mistake("viewport has to be WxH, e.g. 390x844.")
	}
	w, wErr := strconv.Atoi(strings.TrimSpace(ws))
	h, hErr := strconv.Atoi(strings.TrimSpace(hs))
	if wErr != nil || hErr != nil || w < 200 || w > 4000 || h < 200 || h > 4000 {
		return 0, 0, tools.Mistake("viewport has to be WxH with width and height between 200 and 4000.")
	}
	return w, h, nil
}

func (s *Server) onPage(ctx context.Context, u use, what string, in any) (tools.Result, error) {
	var got seen
	if err := s.inWindow(ctx, u, what, in, &got); err != nil {
		return tools.Result{}, err
	}
	out := tools.Result{Text: got.Text, PNG: got.PNG, PNGs: got.PNGs}
	if len(out.PNG) == 0 && len(got.JPEG) > 0 {
		out.PNG = got.JPEG
	}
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
