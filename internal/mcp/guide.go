package mcp

import (
	"fmt"
	"regexp"
	"strings"
)

// ServerInstructions keeps session startup fast and low-token.
const ServerInstructions = `weft is a live HTML/CSS design canvas where layers are real DOM nodes styled by shared root CSS plus camelCase inline overrides.
Orient fast with get_basic_info (project, pages, artboards, fonts, rootCss, selection, openComments, linkedDesignDoc, designDocs). If linkedDesignDoc is present on the project, read and strictly follow that Design.md before designing anything. Use inspect_nodes() for current selection or inspect_nodes({ nodeId|nodeIds }) for layers and computed boxes; use comments to read/reply to feedback.
Style via tokens & Design.md: when linkedDesignDoc is set or when asked to design from a named Design.md, follow its palette, typography, spacing, and taste rules strictly (or call design_docs({ action: "list" | "get" | "link", name }) first). Call root_css to inspect or update shared :root variables, classes, states, and @media rules, or search_design_system({ query }) to find existing tokens, components, and icons.
Build fast: call create_artboard({ name, width, pageName?, html? }) to scaffold a page, artboard, and initial HTML in one call, or follow up with write_html one section (~10–40 layers) at a time. Call illustration_create({ ..., insert: true, parentId }) to generate and place vector SVG artwork in one step. Check visuals with get_screenshot (first section + finished screen) and audit_artboard. Batch edits via update_styles, update_node({ updates }), or manage_nodes. Finish with agent_session({ action: "finish" }); all edits support history({ action: "undo" }). See get_guide for detailed HTML/CSS rules.`

// Guide is the full weft MCP reference returned by get_guide.
const Guide = `# weft MCP guide

> Pass ` + "`topic`" + ` to fetch one section (~1 KB):
> "workspace" | "root-css" | "sections" | "workflow" | "html-rules" | "styling" | "quality".


## Workspace
- Projects hold pages; pages hold artboards; artboards hold layers. Tools act on your current project and its current page (pass projectId to target another project for one call).
- projects({ action: "list" | "create" | "open" | "rename" | "duplicate" | "delete" }) manages project files.
- design_docs({ action: "list" | "get" | "create" | "update" | "delete" | "link" | "unlink", name? }) reads, stores, and project-links workspace Design.md files. Always check linkedDesignDoc returned by get_basic_info before designing inside a project!
- pages({ action: "list" | "create" | "switch" | "update" | "delete" }) manages pages. To scaffold a page + artboard + HTML in one call, pass pageName and html directly to create_artboard.
- fonts({ action: "list" | "add" | "remove" }) manages the shared font library (Geist + Geist Mono built in, uploaded font files, or Google Fonts). Use the returned cssFamily as fontFamily.
- assets({ action: "list" | "upload" | "remove" }): NEVER base64-encode local/generated images > 4 KB into upload. Pass url, server-readable filePath, or upload directly over HTTP: curl -sS -F "file=@/path/to/image.jpg" <canvas>/api/assets (returns { url } for <img src="…">).

## Root CSS (shared styles)
- Every project has one root CSS (:root variables + shared classes). root_css({ action: "get" }) reads vars, classes, css text, and usage counts.
- Set up tokens before building screens with root_css({ css: ":root { --color-primary: #0000ff; --space-4: 16px; } .card { padding: var(--space-4); }" }) or structured vars / classes ({ card: { padding: "var(--space-4)" } }; null removes a property).
- Layers share classes (<div class="card" style="gap: 8px">) and reference var(--name) rather than repeating raw values. write_html and update_styles warn when raw values duplicate a variable.
- Nested CSS, states, animations, and @media belong in root_css:
    @keyframes fadeUp { from { opacity: 0; transform: translateY(8px); } to { opacity: 1; transform: translateY(0); } }
    .card { padding: var(--space-4); transition: transform 0.2s ease, box-shadow 0.2s ease;
      animation: fadeUp 0.4s ease both;
      &:hover { box-shadow: var(--shadow-1); transform: translateY(-2px); }
      & .card-title { font-size: 20px; }
      &--featured { border-color: var(--color-primary); }
      @starting-style { opacity: 0; }
      @media (max-width: 640px) { padding: var(--space-2); }
      @media (prefers-reduced-motion: reduce) { animation: none; transition: none; }
    }
  @media, @keyframes, @property, and @starting-style at-rules are supported (no ids or [attributes]).
- Cascade: :root variables -> plain .class rules -> layer inline styles -> states / @media / nested rules.
- Design Mobile (390px) and Desktop (1280px+) from shared classes; linked artboards (linkedTo) or previewWidths reuse one tree across breakpoints.
- Cross-project tokens: root_css({ action: "import", sourceProjectId }) imports rules/vars; root_css({ action: "export_tokens" | "import_tokens", tokens }) converts W3C Design Tokens.

## Build section by section
Write screens in focused sections (~10–40 layers: nav, hero, card grid, footer) rather than huge 80+ layer dumps (write_html warns above 80 layers).
- One-call start: create_artboard({ name, width, pageName, html }) creates/switches the page, creates the artboard, and writes the first section in one round-trip.
- Optional live wireframe: agent_session({ action: "start_section", parentId, name, height }) shows a temporary placeholder before write_html (never required).
- Screenshot the first section once to verify typography/tokens, write the remaining sections back to back, then run get_screenshot + audit_artboard on the finished screen.
- Batch edits in one call: update_styles, update_node({ updates }), manage_nodes({ action: "move" | "duplicate" | "delete" | "update_matching" | "align" }).
- history({ action: "undo" | "redo" }) takes back only your latest step without overwriting user/other-agent edits. checkpoints({ action: "restore" }) rolls back the whole project.

## Workflow
1. Orient: get_basic_info({ include? }), design_docs({ action: "list" | "get", name }) (if workspace has Design.md specs), search_design_system({ query }), inspect_nodes() (selection), comments({ action: "list" }).
2. Style: inspect or update shared tokens via root_css; upload/list media via assets.
3. Scaffold & build:
   - create_artboard({ name, width, height?, pageName?, html? }) creates an artboard (default 390×844; supports height: "fit-content") and optionally writes initial HTML immediately.
   - write_html({ parentId, html }) appends sections; mode: "replace" with targetNodeId rebuilds a subtree cleanly (carrying comments over).
4. Edit & vector:
   - update_node / update_styles / manage_nodes({ action: "create" | "duplicate" | "delete" | "move" | "update_matching" | "align" }).
   - boolean_nodes({ nodeIds, op: "union" | "subtract" | "intersect" | "difference" | "flatten" | "split" }) combines/flattens/splits vector shapes.
   - edit_path({ nodeId, edits? }) reads or edits Bezier anchor points and handles.
   - Illustrations: illustration_create({ preset | svgMarkup | traceImagePath, name, insert: true, parentId, maxWidth? }) creates and places crisp SVGs in one call (pass includeSvg: true only if you need the SVG XML back). Inspect/patch/insert stored artworks via illustrations({ action: "list" | "get" | "patch" | "validate" | "compile" | "insert" }).
   - Detach component instances via update_node({ nodeId, detachComponent: true }).
5. Review & finish:
   - get_screenshot({ nodeIds, widths?, viewport? }) renders PNGs (+ summary audit by default).
   - audit_artboard({ nodeIds }) checks broken images, overflows, missing fonts/glyphs, tap targets, overlaps, stacking, and optional WCAG contrast.
   - inspect_nodes({ nodeId | nodeIds, include: ["info", "children", "computedStyles"] }) reads node metadata, paginated children, or live CSS boxes.
   - history({ action: "list" | "get_step" | "undo" | "redo" }) inspects per-node field diffs via the historyId returned by write tools.
   - comments({ action: "list" | "create" | "reply" }): reply when feedback is addressed (only the user resolves threads).
   - agent_session({ action: "set_title" | "select" | "finish" }): label runs, focus user viewport, and clear agent outlines when done.
6. Code & files: export({ format: "jsx" | "html" | "png" | "pdf" | "video", nodeId?, nodeIds?, path?, fps?, duration?, mode? }).

## HTML rules (write_html)
- class="card primary" applies root CSS classes (undefined classes warn); style="" holds overrides; <style> and scripts are stripped.
- Allowed tags: div, section, header, footer, nav, main, article, aside, h1–h6, p, span, strong, em, small, label, a, button, img, ul, ol, li, figure, figcaption, hr, br, icon, and SVG elements (svg, g, path, circle, rect, ellipse, line, polyline, polygon, defs, linearGradient, radialGradient, stop, filter, feGaussianBlur, clipPath, mask). b→strong, i→em; table/form/input→div with a warning.
- SVG shapes stay inside <svg>/<g>/<defs>/<clipPath>/<mask>; no HTML inside SVG; nothing inside <img>/<hr>/<br>.
- Use data-name="Card" to name layers.
- Components: components({ action: "create" | "instantiate" | "update" | "delete" | "list" }) or <div data-component="nf-card"> with data-slot="..." overrides.
- Icons: register reusable SVGs with icons({ action: "register", ... }) and embed <icon name="icon-name" />.
- Images: <img src="…" alt="…"> using asset URLs from assets / POST <canvas>/api/assets.
- Allowed attrs: src, href, alt, title, role, aria-*, tabindex, type (on button), target, rel. Event handlers (on*), id, and arbitrary data-* are dropped.

## Styling
- Use root CSS variables (var(--color-text)) and prefer flexbox (display: flex; flexDirection; gap; padding) over absolute positioning.
- Numeric style values in update_styles become px (except opacity, zIndex, fontWeight, lineHeight, flexGrow…). null removes a property.
- Fonts render only from fonts (built-in Geist/Geist Mono, uploaded, or Google) or system-ui/serif/monospace.
- Long text needs an explicit width or flex parent to wrap.

## Quality
- One focused idea per write_html call keeps diffs and undo steps clean.
- Give icon and trailing action slots fixed widths (flexShrink: 0) in repeated rows.
- Use height: "fit-content" on artboards when content length varies so sections never clip.
`

var (
	reGuideParens   = regexp.MustCompile(`\s*\([^)]*\)\s*`)
	reGuideNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)
)

func guideSlug(header string) string {
	s := reGuideParens.ReplaceAllString(header, "")
	s = strings.ToLower(strings.TrimSpace(s))
	s = reGuideNonAlnum.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// GetGuide returns either the full guide or a single section matching topic.
func GetGuide(topic string) (string, error) {
	if topic == "" {
		return Guide, nil
	}
	want := topic
	if topic == "sections" || topic == "few-calls" { // few-calls: the section's old name
		want = "build-section-by-section"
	}
	parts := strings.Split(Guide, "\n## ")
	if len(parts) < 2 {
		return Guide, nil
	}
	blocks := parts[1:]
	var slugs []string
	for _, b := range blocks {
		firstLine := b
		if idx := strings.IndexByte(b, '\n'); idx >= 0 {
			firstLine = b[:idx]
		}
		s := guideSlug(firstLine)
		slugs = append(slugs, s)
		if s == want {
			return "## " + b, nil
		}
	}
	return "", fmt.Errorf(`Unknown topic %q — sections: %s`, topic, strings.Join(slugs, ", "))
}
