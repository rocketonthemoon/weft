package export

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/assets"
	"github.com/rocketonthemoon/weft/internal/components"
	"github.com/rocketonthemoon/weft/internal/designsystem"
	"github.com/rocketonthemoon/weft/internal/fonts"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/htmlimport"
	"github.com/rocketonthemoon/weft/internal/icons"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/types"
)

func verifySequentialLocalHeaders(t *testing.T, data []byte) {
	t.Helper()
	o := 0
	count := 0
	for o+4 <= len(data) && binary.LittleEndian.Uint32(data[o:o+4]) == 0x04034b50 {
		flags := binary.LittleEndian.Uint16(data[o+6 : o+8])
		if flags&0x8 != 0 {
			t.Fatalf("local header bit 3 data descriptor flag set at offset %d", o)
		}
		method := binary.LittleEndian.Uint16(data[o+8 : o+10])
		size := int(binary.LittleEndian.Uint32(data[o+18 : o+22]))
		nameLen := int(binary.LittleEndian.Uint16(data[o+26 : o+28]))
		extraLen := int(binary.LittleEndian.Uint16(data[o+28 : o+30]))
		start := o + 30 + nameLen + extraLen
		if start+size > len(data) {
			t.Fatalf("sequential local header overrun at offset %d (size=%d)", o, size)
		}
		payload := data[start : start+size]
		if method == 8 {
			rc := flate.NewReader(bytes.NewReader(payload))
			if _, err := io.ReadAll(rc); err != nil {
				_ = rc.Close()
				t.Fatalf("flate.NewReader failed at offset %d: %v", o, err)
			}
			_ = rc.Close()
		}
		o = start + size
		count++
	}
	if count == 0 {
		t.Fatalf("expected at least one local file header")
	}
}

func unzipToMap(t *testing.T, data []byte) map[string]string {
	verifySequentialLocalHeaders(t, data)
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader failed: %v", err)
	}
	out := map[string]string{}
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func iconSVG(d string) string {
	return fmt.Sprintf(`<svg viewBox="0 0 24 24" width="18" height="18" fill="none"><path d="%s" stroke="#333" stroke-width="2"/></svg>`, d)
}

func TestExportsShareRulesIconsComponentsAndAssets(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	fontLib := fonts.NewLibrary(tmp + "/fonts")
	_ = fontLib.Load()
	assetLib := assets.NewLibrary(tmp + "/assets")
	_ = assetLib.Load()

	doc := model.EmptyProject("p1", "Export Parity")
	tr := history.NewTracker(func() *types.Doc { return &doc })

	mutate := func(_ context.Context, source string, fn func(*types.Doc) (any, error), meta map[string]any) (any, error) {
		tk := tr.BeginTracking()
		res, err := fn(&doc)
		if err != nil {
			tr.RollbackTracking(tk)
			return nil, err
		}
		tr.EndTracking(tk)
		doc.Version++
		return res, nil
	}

	compEng := components.New(components.Deps{
		GetState:  func() *types.Doc { return &doc },
		PeekNodes: tr.PeekNodes,
		TouchNode: tr.Touch,
		GetNode: func(id string) (*types.Layer, error) {
			n := doc.Nodes[id]
			if n == nil {
				return nil, model.NewHttpError(404, "Not found")
			}
			return n, nil
		},
		IsPage:     func(id string) bool { return slices.Contains(doc.Pages, id) },
		SafePageOf: func(id string) string { return doc.RootID },
		NestError:  func(parent *types.Layer, childTag string, artboard bool) string { return "" },
		InsertChild: func(parent *types.Layer, id string, index *int) {
			tr.Touch(parent.ID)
			parent.Children = append(parent.Children, id)
		},
		NextArtboardPosition: func(pageID string) (int, int) { return 0, 0 },
		DefinedClasses:       func(list []string) ([]string, error) { return list, nil },
		Mutate:               mutate,
	})

	ds := designsystem.New(designsystem.Deps{
		GetState:        func() *types.Doc { return &doc },
		TouchNode:       tr.Touch,
		TouchIcons:      tr.TouchIcons,
		TouchComponents: tr.TouchComponents,
		Mutate:          mutate,
	})

	sv := New(Deps{
		GetState:  func() *types.Doc { return &doc },
		GetFonts:  func() *fonts.FontLibrary { return fontLib },
		PublicURL: "http://127.0.0.1:3000",
		DataDir:   tmp,
	})

	addSpec := func(parentID string, sp types.LayerSpec) string {
		sp = icons.ExpandIconSpecs([]types.LayerSpec{sp}, doc.Icons, nil)[0]
		id := model.NewID()
		styles, err := model.MergeStyles(nil, sp.Styles)
		if err != nil {
			t.Fatalf("MergeStyles: %v", err)
		}
		attrs, err := model.MergeAttrs(nil, sp.Attrs, sp.Tag)
		if err != nil {
			t.Fatalf("MergeAttrs: %v", err)
		}
		p := parentID
		doc.Nodes[id] = &types.Layer{
			ID:       id,
			Name:     model.CleanName(sp.Name, sp.Tag),
			Tag:      sp.Tag,
			ParentID: &p,
			Text:     sp.Text,
			Styles:   styles,
			Attrs:    attrs,
			Classes:  sp.Classes,
		}
		doc.Nodes[parentID].Children = append(doc.Nodes[parentID].Children, id)
		return id
	}

	var writeTree func(parentID string, specs []types.LayerSpec)
	writeTree = func(parentID string, specs []types.LayerSpec) {
		for _, sp := range specs {
			nid := addSpec(parentID, sp)
			if len(sp.Children) > 0 {
				writeTree(nid, sp.Children)
			}
		}
	}

	sidebar := fmt.Sprintf(`<aside data-name="Sidebar" style="width:200px;display:flex;flex-direction:column;gap:4px">%s%s%s</aside>`,
		fmt.Sprintf(`<div data-name="Nav item 0" style="display:flex;gap:8px;padding:8px">%s<span style="font-size:14px">Item 0</span></div>`, iconSVG("M0 0L24 24")),
		fmt.Sprintf(`<div data-name="Nav item 1" style="display:flex;gap:8px;padding:8px">%s<span style="font-size:14px">Item 1</span></div>`, iconSVG("M1 0L24 24")),
		fmt.Sprintf(`<div data-name="Nav item 2" style="display:flex;gap:8px;padding:8px">%s<span style="font-size:14px">Item 2</span></div>`, iconSVG("M2 0L24 24")),
	)

	var abIDs []string
	for _, name := range []string{"Home", "Billing"} {
		abID := model.NewID()
		p := doc.RootID
		doc.Nodes[abID] = &types.Layer{
			ID:       abID,
			Name:     name,
			Tag:      "div",
			ParentID: &p,
			Styles:   types.StyleMap{"width": "800px", "height": "600px", "position": "absolute", "left": "0px", "top": "0px"},
			Attrs:    types.StyleMap{},
		}
		doc.Nodes[doc.RootID].Children = append(doc.Nodes[doc.RootID].Children, abID)
		specs, _ := htmlimport.HTMLToSpecs(fmt.Sprintf(`%s<main data-name="Main" style="padding:24px"><h1 style="font-size:24px">%s</h1>%s</main>`,
			sidebar, name, iconSVG("M0 0L24 24")))
		writeTree(abID, specs)
		abIDs = append(abIDs, abID)
	}

	// 1. HTML export deduplicates rules & <symbol> sprites
	html, err := sv.ExportCode("html", doc.RootID)
	if err != nil {
		t.Fatalf("ExportCode html: %v", err)
	}
	navRe := regexp.MustCompile(`\{\n {2}display: flex;\n {2}gap: 8px;\n {2}padding: 8px;\n\}`)
	if got := len(navRe.FindAllString(html, -1)); got != 1 {
		t.Fatalf("expected 1 shared nav rule, got %d\n%s", got, html)
	}
	if strings.Count(html, "<symbol ") != 3 || strings.Count(html, "M0 0L24 24") != 1 {
		t.Fatalf("expected 3 symbols and M0 path once:\n%s", html)
	}
	if got := len(regexp.MustCompile(`<use href="#icon-\d+"/>`).FindAllString(html, -1)); got != 8 {
		t.Fatalf("expected 8 <use> refs, got %d", got)
	}

	// 2. Render page never uses <use> / <symbol>
	renderPage, err := sv.CachedRenderPage(abIDs[0], nil, func(bodyHTML, widthCSS string) string {
		return bodyHTML
	})
	if err != nil || strings.Contains(renderPage, "<use ") || strings.Contains(renderPage, "<symbol ") || !strings.Contains(renderPage, `data-layer="`) {
		t.Fatalf("unexpected renderPage (err=%v):\n%s", err, renderPage)
	}

	// 3. JSX export extracts shared Sidebar + Icon components and styles.navItem
	jsx, err := sv.ExportCode("jsx", doc.RootID)
	if err != nil {
		t.Fatalf("ExportCode jsx: %v", err)
	}
	if !strings.HasPrefix(jsx, "const styles = {\n") ||
		!strings.Contains(jsx, `navItem: { display: "flex", gap: "8px", padding: "8px" },`) ||
		strings.Count(jsx, "style={styles.navItem}") != 3 ||
		strings.Count(jsx, "function Sidebar()") != 1 ||
		strings.Count(jsx, "<Sidebar />") != 2 ||
		!strings.Contains(jsx, "function Icon()") ||
		!strings.Contains(jsx, "export function Home()") ||
		!strings.Contains(jsx, "export function Billing()") {
		t.Fatalf("unexpected JSX:\n%s", jsx)
	}

	// 4. ZIP bundle + registered icons + declared PromoCard component + asset rewrite
	if _, err := ds.RegisterIcons(context.Background(), designsystem.RegisterIconsOptions{
		Name: "bell",
		SVG:  `<svg viewBox="0 0 16 16" fill="none"><path d="M8 2a4 4 0 00-4 4v3l-1 2h10l-1-2V6a4 4 0 00-4-4z" stroke="#444"/></svg>`,
	}, "mcp"); err != nil {
		t.Fatalf("RegisterIcons: %v", err)
	}
	if _, err := compEng.Create(context.Background(), components.CreateOptions{
		Name: "promo-card",
		HTML: `<div style="padding:12px;border:1px solid #ddd"><h3 data-slot="title" style="margin:0">Title</h3><p data-slot="body-copy">Body text</p></div>`,
	}, "mcp"); err != nil {
		t.Fatalf("Create component: %v", err)
	}
	promoAB := model.NewID()
	pRoot := doc.RootID
	doc.Nodes[promoAB] = &types.Layer{
		ID:       promoAB,
		Name:     "Promos",
		Tag:      "div",
		ParentID: &pRoot,
		Styles:   types.StyleMap{"width": "400px", "height": "600px"},
		Attrs:    types.StyleMap{},
	}
	doc.Nodes[doc.RootID].Children = append(doc.Nodes[doc.RootID].Children, promoAB)
	for _, ov := range []components.Overrides{
		{"title": "First"},
		nil,
		{"body-copy": `Say "hi" & bye`},
		{"root": map[string]any{"styles": map[string]any{"padding": "20px"}}},
	} {
		if _, err := compEng.Instantiate(context.Background(), components.InstantiateOptions{
			Component: "promo-card",
			ParentID:  promoAB,
			Overrides: ov,
		}, "mcp"); err != nil {
			t.Fatalf("Instantiate component: %v", err)
		}
	}

	promoJSX, err := sv.ExportCode("jsx", promoAB)
	if err != nil {
		t.Fatalf("ExportCode promo jsx: %v", err)
	}
	if !strings.Contains(promoJSX, `function PromoCard({ title = "Title", bodyCopy = "Body text" })`) ||
		!strings.Contains(promoJSX, `<PromoCard title="First" />`) ||
		!strings.Contains(promoJSX, `<PromoCard />`) ||
		!strings.Contains(promoJSX, `<PromoCard bodyCopy={"Say \"hi\" & bye"} />`) ||
		strings.Count(promoJSX, "<PromoCard") != 3 {
		t.Fatalf("unexpected PromoCard JSX:\n%s", promoJSX)
	}

	// Upload used + unused assets and verify URL rewrite & asset filtering in ZIP
	asset, err := assetLib.AddUpload(assets.AddUploadOptions{
		FileName: "bg.png",
		Data:     []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a},
	})
	if err != nil {
		t.Fatalf("AddUpload asset: %v", err)
	}
	unusedAsset, err := assetLib.AddUpload(assets.AddUploadOptions{
		FileName: "other.png",
		Data:     []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0b},
	})
	if err != nil {
		t.Fatalf("AddUpload unused asset: %v", err)
	}
	addSpec(promoAB, types.LayerSpec{
		Tag:   "img",
		Attrs: map[string]any{"src": "http://127.0.0.1:3000/api/assets/" + asset.File, "alt": "full"},
	})

	zipRes, err := sv.ExportProjectZIP(ctx, doc.ID, "both")
	if err != nil {
		t.Fatalf("ExportProjectZIP: %v", err)
	}
	files := unzipToMap(t, zipRes.Buffer)
	if _, hasUnused := files["assets/"+unusedAsset.File]; hasUnused {
		t.Fatalf("ZIP included unreferenced workspace asset %q", unusedAsset.File)
	}
	if !strings.HasPrefix(files["components/Sidebar.jsx"], `import { Icon } from "./Icon.jsx";`) ||
		!strings.Contains(files["components/PromoCard.jsx"], `export function PromoCard({ title = "Title", bodyCopy = "Body text" })`) ||
		!strings.Contains(files["icons.svg"], `id="icon-bell"`) ||
		files["tokens.json"] == "" ||
		!strings.Contains(files["page-1/promos.html"], `src="../assets/`+asset.File+`"`) ||
		files["assets/"+asset.File] == "" {
		t.Fatalf("ZIP verification failed; keys=%v", func() []string {
			var ks []string
			for k := range files {
				ks = append(ks, k)
			}
			return ks
		}())
	}

	// Root CSS targeting SVG disables <use> sharing
	doc.RootCss.Rules = append(doc.RootCss.Rules, types.RootCssRule{
		Selector: ".nav:hover path",
		Styles:   map[string]string{"stroke": "red"},
	})
	doc.Version++
	htmlNoUse, err := sv.ExportCode("html", doc.RootID)
	if err != nil {
		t.Fatalf("ExportCode noUse: %v", err)
	}
	if strings.Contains(htmlNoUse, "<use ") || strings.Contains(htmlNoUse, "<symbol ") || strings.Count(htmlNoUse, "M0 0L24 24") != 4 {
		t.Fatalf("expected SVG sprite disabled when root CSS targets path")
	}
}

func TestExportSVGVectorAttrsAndBooleanCleanup(t *testing.T) {
	doc := model.EmptyProject("pvec", "Vector Export")
	sv := New(Deps{
		GetState: func() *types.Doc { return &doc },
	})
	pRoot := doc.RootID
	abID := "ab_vec"
	svgID := "svg_vec"
	grpID := "grp_bool"
	srcID := "rect_src"
	resID := "path_res"

	doc.Nodes[pRoot].Children = append(doc.Nodes[pRoot].Children, abID)
	doc.Nodes[abID] = &types.Layer{
		ID: abID, Name: "Board", Tag: "div", ParentID: &pRoot,
		Children: []string{svgID},
		Styles:   types.StyleMap{"width": "400px", "height": "400px"},
		Attrs:    types.StyleMap{},
	}
	doc.Nodes[svgID] = &types.Layer{
		ID: svgID, Name: "Vector", Tag: "svg", ParentID: &abID,
		Children: []string{grpID},
		Styles:   types.StyleMap{"width": "100px", "height": "100px"},
		Attrs:    types.StyleMap{"viewBox": "0 0 100 100", "fill": "none"},
	}
	doc.Nodes[grpID] = &types.Layer{
		ID: grpID, Name: "Union", Tag: "g", ParentID: &svgID,
		Children: []string{srcID, resID},
		Attrs:    types.StyleMap{"data-bool": "union"},
	}
	doc.Nodes[srcID] = &types.Layer{
		ID: srcID, Name: "Source", Tag: "rect", ParentID: &grpID,
		Styles: types.StyleMap{"display": "none"},
		Attrs:  types.StyleMap{"x": "0", "y": "0", "width": "50", "height": "50", "data-bool-role": "source"},
	}
	doc.Nodes[resID] = &types.Layer{
		ID: resID, Name: "Result", Tag: "path", ParentID: &grpID,
		Attrs: types.StyleMap{
			"d":                 "M 0 0 H 100 V 100 Z",
			"stroke":            "#0a0b0d",
			"vector-effect":     "non-scaling-stroke",
			"stroke-dashoffset": "3",
			"data-bool-role":    "result",
		},
	}

	htmlOut, err := sv.ExportCode("html", abID)
	if err != nil {
		t.Fatalf("ExportCode html: %v", err)
	}
	if strings.Contains(htmlOut, "data-bool") || strings.Contains(htmlOut, "<rect") {
		t.Fatalf("HTML export leaked internal bool attrs or source shape:\n%s", htmlOut)
	}
	if !strings.Contains(htmlOut, `vector-effect="non-scaling-stroke"`) || !strings.Contains(htmlOut, `stroke-dashoffset="3"`) {
		t.Fatalf("HTML export missing SVG vector attrs:\n%s", htmlOut)
	}

	jsxOut, err := sv.ExportCode("jsx", abID)
	if err != nil {
		t.Fatalf("ExportCode jsx: %v", err)
	}
	if strings.Contains(jsxOut, "dataBool") || strings.Contains(jsxOut, "data-bool") || strings.Contains(jsxOut, "<rect") {
		t.Fatalf("JSX export leaked internal bool attrs or source shape:\n%s", jsxOut)
	}
	if !strings.Contains(jsxOut, `vectorEffect="non-scaling-stroke"`) || !strings.Contains(jsxOut, `strokeDashoffset="3"`) {
		t.Fatalf("JSX export missing camelCased SVG vector attrs:\n%s", jsxOut)
	}

	doc.Nodes["hid-box"] = &types.Layer{
		ID: "hid-box", Name: "HiddenFx", Tag: "div", ParentID: &abID,
		Attrs: types.StyleMap{"data-weft-hidden-shadows": `[{"index":0,"item":{"inset":false,"x":"0","y":"4px","blur":"12px","spread":"0","color":"#000"}}]`},
	}
	doc.Nodes[abID].Children = append(doc.Nodes[abID].Children, "hid-box")
	sv.ClearCache()
	hidHTML, err := sv.ExportCode("html", abID)
	if err != nil || strings.Contains(hidHTML, "data-weft-hidden") {
		t.Fatalf("HTML export leaked data-weft-hidden attr: %v\n%s", err, hidHTML)
	}
	hidJSX, err := sv.ExportCode("jsx", abID)
	if err != nil || strings.Contains(hidJSX, "dataWeftHidden") || strings.Contains(hidJSX, "data-weft-hidden") {
		t.Fatalf("JSX export leaked data-weft-hidden attr: %v\n%s", err, hidJSX)
	}
}

// Text no layer gives a font uses the default sans stack in an exported page (the canvas and preview use the same).
func TestComponentsCSSSetsDefaultFont(t *testing.T) {
	doc := model.EmptyProject("p1", "Fonts")
	css := newSharedSheet(&doc).ComponentsCSS()
	if !strings.Contains(css, "body { margin: 0; font-family: "+DefaultFontFamily+"; }") {
		t.Fatalf("components.css has no default font:\n%s", css)
	}
}

func TestExportPainterlySVGDefsHTMLAndJSX(t *testing.T) {
	doc := model.EmptyProject("p1", "Painterly")
	pageID := doc.Pages[0]
	abID := "ab1"
	svgID := "svg1"
	defsID := "defs1"
	gradID := "grad1"
	stop1ID := "stop1"
	stop2ID := "stop2"
	pathID := "path1"

	doc.Nodes[pageID].Children = []string{abID}
	doc.Nodes[abID] = &types.Layer{ID: abID, Name: "Artboard", Tag: "div", ParentID: &pageID, Children: []string{svgID}, Styles: types.StyleMap{"width": "200px", "height": "200px"}}
	doc.Nodes[svgID] = &types.Layer{ID: svgID, Name: "SVG", Tag: "svg", ParentID: &abID, Children: []string{defsID, pathID}, Attrs: types.StyleMap{"viewBox": "0 0 100 100"}}
	doc.Nodes[defsID] = &types.Layer{ID: defsID, Name: "Defs", Tag: "defs", ParentID: &svgID, Children: []string{gradID}}
	doc.Nodes[gradID] = &types.Layer{ID: gradID, Name: "Grad", Tag: "linearGradient", ParentID: &defsID, Children: []string{stop1ID, stop2ID}, Attrs: types.StyleMap{"id": "skin-tone", "x1": "0%", "y1": "0%", "x2": "100%", "y2": "100%"}}
	doc.Nodes[stop1ID] = &types.Layer{ID: stop1ID, Name: "Stop 1", Tag: "stop", ParentID: &gradID, Attrs: types.StyleMap{"offset": "0%", "stop-color": "#e5b895", "stop-opacity": "1"}}
	doc.Nodes[stop2ID] = &types.Layer{ID: stop2ID, Name: "Stop 2", Tag: "stop", ParentID: &gradID, Attrs: types.StyleMap{"offset": "100%", "stop-color": "#7b4e34", "stop-opacity": "0.85"}}
	doc.Nodes[pathID] = &types.Layer{ID: pathID, Name: "Path", Tag: "path", ParentID: &svgID, Attrs: types.StyleMap{"d": "M 0 0 H 100 V 100 Z", "fill": "url(#skin-tone)"}}

	sv := New(Deps{GetState: func() *types.Doc { return &doc }})
	htmlOut, err := sv.ExportCode("html", abID)
	if err != nil {
		t.Fatalf("ExportCode html: %v", err)
	}
	if !strings.Contains(htmlOut, `<linearGradient id="skin-tone"`) || !strings.Contains(htmlOut, `fill="url(#skin-tone)"`) {
		t.Fatalf("HTML export missing gradient defs/ref:\n%s", htmlOut)
	}
	jsxOut, err := sv.ExportCode("jsx", abID)
	if err != nil {
		t.Fatalf("ExportCode jsx: %v", err)
	}
	if !strings.Contains(jsxOut, `stopColor="#e5b895"`) || !strings.Contains(jsxOut, `stopOpacity="0.85"`) {
		t.Fatalf("JSX export missing camelCase stop attrs:\n%s", jsxOut)
	}
}

func TestExportProjectZIPExcludesOtherProjectAssets(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	assetLib := assets.NewLibrary(tmp + "/assets")
	if err := assetLib.Load(); err != nil {
		t.Fatalf("Load assetLib: %v", err)
	}

	usedA, err := assetLib.AddUpload(assets.AddUploadOptions{
		FileName: "hero-a.png",
		Data:     []byte{0x89, 0x50, 0x4e, 0x47, 0x01},
	})
	if err != nil {
		t.Fatalf("AddUpload usedA: %v", err)
	}
	usedB, err := assetLib.AddUpload(assets.AddUploadOptions{
		FileName: "hero-b.png",
		Data:     []byte{0x89, 0x50, 0x4e, 0x47, 0x02},
	})
	if err != nil {
		t.Fatalf("AddUpload usedB: %v", err)
	}

	docA := model.EmptyProject("pa", "Project A")
	pageA := docA.Pages[0]
	docA.Nodes[pageA].Children = []string{"ab_a"}
	docA.Nodes["ab_a"] = &types.Layer{
		ID: "ab_a", Name: "Board A", Tag: "div", ParentID: &pageA,
		Children: []string{"img_a"},
		Styles:   types.StyleMap{"width": "400px", "height": "300px"},
	}
	abAID := "ab_a"
	docA.Nodes["img_a"] = &types.Layer{
		ID: "img_a", Name: "Hero A", Tag: "img", ParentID: &abAID,
		Attrs: types.StyleMap{"src": "/api/assets/" + usedA.File, "alt": "A"},
	}

	docB := model.EmptyProject("pb", "Project B")
	pageB := docB.Pages[0]
	docB.Nodes[pageB].Children = []string{"ab_b"}
	docB.Nodes["ab_b"] = &types.Layer{
		ID: "ab_b", Name: "Board B", Tag: "div", ParentID: &pageB,
		Styles: types.StyleMap{"width": "400px", "height": "300px"},
	}

	sv := New(Deps{
		GetState:  func() *types.Doc { return &docA },
		ReadProject: func(_ context.Context, id string) (*types.Doc, error) {
			if id == docB.ID {
				return &docB, nil
			}
			return &docA, nil
		},
		PublicURL: "http://127.0.0.1:3000",
		DataDir:   tmp,
	})

	for _, format := range []string{"html", "jsx", "both"} {
		resA, err := sv.ExportProjectZIP(ctx, docA.ID, format)
		if err != nil {
			t.Fatalf("ExportProjectZIP(A, %s): %v", format, err)
		}
		filesA := unzipToMap(t, resA.Buffer)
		if filesA["assets/"+usedA.File] == "" {
			t.Fatalf("Project A (%s) missing its own asset %s", format, usedA.File)
		}
		if _, ok := filesA["assets/"+usedB.File]; ok {
			t.Fatalf("Project A (%s) leaked unrelated asset %s", format, usedB.File)
		}
	}

	resB, err := sv.ExportProjectZIP(ctx, docB.ID, "both")
	if err != nil {
		t.Fatalf("ExportProjectZIP(B): %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(resB.Buffer), int64(len(resB.Buffer)))
	if err != nil {
		t.Fatalf("zip.NewReader(B): %v", err)
	}
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "assets/") {
			t.Fatalf("Project B with no referenced assets should not contain %q", f.Name)
		}
	}
}

func TestExportShaderParity(t *testing.T) {
	ctx := context.Background()
	pageID := "page-1"
	abID := "ab-1"
	boxID := "box-1"
	doc := types.Doc{
		ID:     "shader-doc",
		Name:   "Shader Doc",
		RootID: pageID,
		Pages:  []string{pageID},
		Nodes: map[string]*types.Layer{
			pageID: {ID: pageID, Name: "Page 1", Tag: "div", ParentID: nil, Children: []string{abID}, Styles: types.StyleMap{}},
			abID: {
				ID: abID, Name: "Hero", Tag: "div", ParentID: &pageID, Children: []string{boxID},
				Styles: types.StyleMap{"width": "600px", "height": "400px"},
			},
			boxID: {
				ID: boxID, Name: "Glass Card", Tag: "div", ParentID: &abID, Children: []string{},
				Styles: types.StyleMap{"width": "240px", "height": "160px", "backgroundColor": "#1e1b4b"},
				Attrs:  types.StyleMap{"data-weft-shader": `{"preset":"fluted-glass","params":{"intensity":80,"scale":1.2,"grain":12,"refraction":68,"speed":0,"seed":4,"colorA":"#ffffff","colorB":"#60a5fa"}}`},
			},
		},
	}
	sv := New(Deps{GetState: func() *types.Doc { return &doc }})

	cleanHTML, err := sv.ExportCode("html", abID)
	if err != nil {
		t.Fatalf("ExportCode(html): %v", err)
	}
	if strings.Contains(cleanHTML, "data-weft-shader") || strings.Contains(cleanHTML, "__weftShadersReady") {
		t.Fatalf("default clean HTML export must strip data-weft-shader and shader script, got:\n%s", cleanHTML)
	}

	cleanJSX, err := sv.ExportCode("jsx", abID)
	if err != nil {
		t.Fatalf("ExportCode(jsx): %v", err)
	}
	if strings.Contains(cleanJSX, "data-weft-shader") {
		t.Fatalf("default JSX export must strip data-weft-shader, got:\n%s", cleanJSX)
	}

	withShaders, err := sv.ExportCodeWithOptions("html", abID, true)
	if err != nil {
		t.Fatalf("ExportCodeWithOptions(html, shaders=true): %v", err)
	}
	if !strings.Contains(withShaders, `data-weft-shader="`) || !strings.Contains(withShaders, `__weftShadersReady`) {
		t.Fatalf("opt-in shader HTML export missing data-weft-shader or runtime script")
	}

	renderHTML, err := sv.CachedRenderPage(abID, nil, func(bodyHTML, widthCSS string) string {
		return "<html><body>" + bodyHTML + "</body></html>"
	})
	if err != nil {
		t.Fatalf("CachedRenderPage: %v", err)
	}
	if !strings.Contains(renderHTML, `__weftShadersReady`) {
		t.Fatalf("render page for native screenshot/PDF must include shader runtime script")
	}

	zipRes, err := sv.ExportProjectZIPWithOptions(ctx, doc.ID, "html", true)
	if err != nil {
		t.Fatalf("ExportProjectZIPWithOptions: %v", err)
	}
	files := unzipToMap(t, zipRes.Buffer)
	if files["shaders.js"] == "" {
		t.Fatalf("ZIP export with shaders enabled missing shaders.js")
	}
}

func TestExportKeyframesTreeShaking(t *testing.T) {
	doc := model.EmptyProject("pkf", "Keyframes Export")
	parsed, err := model.MergeRootCss(nil, model.RootCssPatch{
		CSS: strPtr(`
			@property --spin { syntax: "<angle>"; inherits: false; initial-value: 0deg; }
			:root { --kf-shift: 10px; --unused-var: 99px; }
			@keyframes usedSlide { from { transform: translateX(var(--kf-shift)); } to { transform: translateX(0); } }
			@keyframes unusedFade { from { opacity: 0; } to { opacity: 1; } }
			.animated { animation: usedSlide 0.3s ease both; }
		`),
	}, false)
	if err != nil {
		t.Fatalf("MergeRootCss: %v", err)
	}
	doc.RootCss = parsed
	pRoot := doc.RootID
	abID := "ab_kf"
	boxID := "box_kf"
	doc.Nodes[pRoot].Children = append(doc.Nodes[pRoot].Children, abID)
	doc.Nodes[abID] = &types.Layer{
		ID: abID, Name: "Board", Tag: "div", ParentID: &pRoot,
		Children: []string{boxID},
		Styles:   types.StyleMap{"width": "400px", "height": "400px"},
		Attrs:    types.StyleMap{},
	}
	doc.Nodes[boxID] = &types.Layer{
		ID: boxID, Name: "Animated", Tag: "div", ParentID: &abID,
		Classes: []string{"animated"},
		Styles:  types.StyleMap{"width": "100px", "height": "40px"},
		Attrs:   types.StyleMap{},
	}

	sv := New(Deps{GetState: func() *types.Doc { return &doc }})
	htmlOut, err := sv.ExportCode("html", abID)
	if err != nil {
		t.Fatalf("ExportCode(html): %v", err)
	}
	if !strings.Contains(htmlOut, "@keyframes usedSlide") || !strings.Contains(htmlOut, "--kf-shift: 10px") {
		t.Fatalf("expected usedSlide and --kf-shift in export:\n%s", htmlOut)
	}
	if strings.Contains(htmlOut, "unusedFade") || strings.Contains(htmlOut, "--unused-var") || strings.Contains(htmlOut, "@property --spin") {
		t.Fatalf("expected unused keyframes/vars/properties pruned from export:\n%s", htmlOut)
	}
}

func strPtr(s string) *string { return &s }
