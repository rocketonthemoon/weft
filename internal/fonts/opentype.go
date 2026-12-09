package fonts

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/rocketonthemoon/weft/internal/types"
)

//go:embed google_catalog.json
var googleCatalogJSON []byte

// GoogleCatalogAxis describes one variable axis range for a Google Fonts family.
type GoogleCatalogAxis struct {
	Min          float64 `json:"min"`
	Max          float64 `json:"max"`
	DefaultValue float64 `json:"defaultValue"`
}

// GoogleCatalogEntry describes one family in the embedded Google Fonts catalog.
type GoogleCatalogEntry struct {
	Family      string                       `json:"family"`
	Styles      []string                     `json:"styles"`
	Axes        map[string]GoogleCatalogAxis `json:"axes,omitempty"`
	HasFeatures bool                         `json:"hasFeatures,omitempty"`
}

var (
	googleCatalogOnce sync.Once
	googleCatalogList []GoogleCatalogEntry
)

// GoogleCatalog returns the embedded catalog of Google Fonts families, styles, and variable axes.
func GoogleCatalog() []GoogleCatalogEntry {
	googleCatalogOnce.Do(func() {
		var parsed []GoogleCatalogEntry
		if err := json.Unmarshal(googleCatalogJSON, &parsed); err == nil {
			googleCatalogList = parsed
		}
	})
	return googleCatalogList
}

var standardAxisNames = map[string]string{
	"wght": "Weight",
	"wdth": "Width",
	"opsz": "Optical size",
	"slnt": "Slant",
	"ital": "Italic",
	"CASL": "Casual",
	"CRSV": "Cursive",
	"FILL": "Fill",
	"FLAR": "Flare",
	"GRAD": "Grade",
	"MONO": "Monospace",
	"SOFT": "Softness",
	"WONK": "Wonky",
	"XOPQ": "Thick stroke",
	"XTRA": "Counter width",
	"YOPQ": "Thin stroke",
	"YTAS": "Ascender height",
	"YTDE": "Descender depth",
	"YTFI": "Figure height",
	"YTLC": "Lowercase height",
	"YTUC": "Uppercase height",
	"BNCE": "Bounce",
	"EHLT": "Highlight",
	"HEXP": "Expand",
	"INFM": "Informality",
	"ROND": "Roundness",
	"SHRP": "Sharpness",
	"SPAC": "Spacing",
	"VOLM": "Volume",
}

// AxisDisplayName returns a human-readable label for an OpenType variation axis tag.
func AxisDisplayName(tag string) string {
	if s, ok := standardAxisNames[tag]; ok {
		return s
	}
	return tag
}

var standardFeatureNames = map[string]string{
	"aalt": "Access all alternates",
	"abvf": "Above-base forms",
	"abvm": "Above-base mark positioning",
	"abvs": "Above-base substitutions",
	"afrc": "Alternative fractions",
	"akhn": "Akhand",
	"apkn": "Kerning for alternate proportional widths",
	"blwf": "Below-base forms",
	"blwm": "Below-base mark positioning",
	"blws": "Below-base substitutions",
	"calt": "Contextual alternates",
	"case": "Case-sensitive forms",
	"ccmp": "Glyph composition / decomposition",
	"cfar": "Conjunct form after Ro",
	"chws": "Contextual half-width spacing",
	"cjct": "Conjunct forms",
	"clig": "Contextual ligatures",
	"cpct": "Centered CJK punctuation",
	"cpsp": "Capital spacing",
	"cswh": "Contextual swash",
	"curs": "Cursive positioning",
	"c2pc": "Petite capitals from capitals",
	"c2sc": "Small capitals from capitals",
	"dist": "Distances",
	"dlig": "Discretionary ligatures",
	"dnom": "Denominators",
	"dtls": "Dotless forms",
	"expt": "Expert forms",
	"falt": "Final glyph on line alternates",
	"fin2": "Terminal forms #2",
	"fin3": "Terminal forms #3",
	"fina": "Terminal forms",
	"flac": "Flattened accent forms",
	"frac": "Fractions",
	"fwid": "Full widths",
	"half": "Half forms",
	"haln": "Halant forms",
	"halt": "Alternate half widths",
	"hist": "Historical forms",
	"hkna": "Horizontal kana alternates",
	"hlig": "Historical ligatures",
	"hngl": "Hangul",
	"hojo": "Hojo Kanji forms",
	"hwid": "Half widths",
	"init": "Initial forms",
	"isol": "Isolated forms",
	"ital": "Italics",
	"jalt": "Justification alternates",
	"jp78": "JIS78 forms",
	"jp83": "JIS83 forms",
	"jp90": "JIS90 forms",
	"jp04": "JIS2004 forms",
	"kern": "Kerning",
	"lfbd": "Left bounds",
	"liga": "Standard ligatures",
	"ljmo": "Leading Jamo forms",
	"lnum": "Lining figures",
	"locl": "Localized forms",
	"ltra": "Left-to-right alternates",
	"ltrm": "Left-to-right mirrored forms",
	"mark": "Mark positioning",
	"med2": "Medial forms #2",
	"medi": "Medial forms",
	"mgrk": "Mathematical Greek",
	"mkmk": "Mark-to-mark positioning",
	"mset": "Mark positioning via substitution",
	"nalt": "Alternate annotation forms",
	"nlck": "NLC Kanji forms",
	"nukt": "Nukta forms",
	"numr": "Numerators",
	"onum": "Oldstyle figures",
	"opbd": "Optical bounds",
	"ordn": "Ordinals",
	"ornm": "Ornaments",
	"palt": "Proportional alternate widths",
	"pcap": "Petite capitals",
	"pkna": "Proportional kana",
	"pnum": "Proportional figures",
	"pref": "Pre-base forms",
	"pres": "Pre-base substitutions",
	"pstf": "Post-base forms",
	"psts": "Post-base substitutions",
	"pwid": "Proportional widths",
	"qwid": "Quarter widths",
	"rand": "Randomize",
	"rclt": "Required contextual alternates",
	"rkrf": "Rakar forms",
	"rlig": "Required ligatures",
	"rphf": "Reph forms",
	"rtbd": "Right bounds",
	"rtla": "Right-to-left alternates",
	"rtlm": "Right-to-left mirrored forms",
	"ruby": "Ruby notation forms",
	"rvrn": "Required variation alternates",
	"salt": "Stylistic alternates",
	"sinf": "Scientific inferiors",
	"size": "Optical size",
	"smcp": "Small capitals",
	"smpl": "Simplified forms",
	"ssty": "Math script style alternates",
	"stch": "Stretching glyph decomposition",
	"subs": "Subscript",
	"sups": "Superscript",
	"swsh": "Swash",
	"titl": "Titling",
	"tjmo": "Trailing Jamo forms",
	"tnam": "Traditional name forms",
	"tnum": "Tabular figures",
	"trad": "Traditional forms",
	"twid": "Third widths",
	"unic": "Unicase",
	"valt": "Alternate vertical metrics",
	"vapk": "Kerning for alternate proportional vertical metrics",
	"vatu": "Vattu variants",
	"vchw": "Vertical contextual half-width spacing",
	"vert": "Vertical writing",
	"vhal": "Alternate vertical half metrics",
	"vjmo": "Vowel Jamo forms",
	"vkna": "Vertical kana alternates",
	"vkrn": "Vertical kerning",
	"vpal": "Proportional alternate vertical metrics",
	"vrt2": "Vertical alternates and rotation",
	"vrtr": "Vertical alternates for rotation",
	"zero": "Slashed zero",
}

// FeatureDisplayName returns a human-readable label for an OpenType GSUB/GPOS feature tag.
func FeatureDisplayName(tag string) string {
	if s, ok := standardFeatureNames[tag]; ok {
		return s
	}
	if strings.HasPrefix(tag, "ss") && len(tag) == 4 {
		num := strings.TrimLeft(tag[2:], "0")
		if num == "" {
			num = "0"
		}
		return "Stylistic set " + num
	}
	if strings.HasPrefix(tag, "cv") && len(tag) == 4 {
		num := strings.TrimLeft(tag[2:], "0")
		if num == "" {
			num = "0"
		}
		return "Character variant " + num
	}
	return tag
}

// relevantFeatures are the OpenType layout features exposed in the typography inspector (matches GWe groups).
var relevantFeatures = func() map[string]bool {
	m := map[string]bool{}
	tags := []string{
		// Numbers
		"tnum", "pnum", "lnum", "onum",
		// Stylistic sets
		"salt",
		// Character variants + others
		"zero", "calt",
		// Case and position
		"case", "smcp", "c2sc", "pcap", "c2pc", "unic", "subs", "sups", "ordn", "numr", "dnom", "sinf", "ital",
		// Ligatures
		"liga", "clig", "dlig", "hlig", "rlig",
		// Fractions
		"frac", "afrc",
		// Spacing
		"kern", "apkn", "chws", "cpct", "cpsp", "fwid", "halt", "hwid", "lfbd", "opbd", "palt", "pwid", "qwid", "rtbd", "size", "twid",
		// Decoration
		"cswh", "falt", "hist", "jalt", "ornm", "rand", "swsh", "titl",
		// Language-specific forms
		"expt", "hkna", "hngl", "hojo", "jp04", "jp78", "jp83", "jp90", "mgrk", "nalt", "nlck", "pkna", "ruby", "smpl", "tnam", "trad",
		// Vertical typography
		"vkrn", "vapk", "valt", "vchw", "vert", "vhal", "vkna", "vpal", "vrt2", "vrtr",
	}
	for _, t := range tags {
		m[t] = true
	}
	for i := 1; i <= 20; i++ {
		m[fmtTwo("ss", i)] = true
	}
	for i := 1; i <= 99; i++ {
		m[fmtTwo("cv", i)] = true
	}
	return m
}()

func fmtTwo(prefix string, n int) string {
	return prefix + string([]byte{'0' + byte(n/10), '0' + byte(n%10)})
}

func fixed1616(b []byte) float64 {
	v := float64(int32(binary.BigEndian.Uint32(b))) / 65536.0
	return math.Round(v*1000) / 1000
}

func parseFvarAxes(fvar []byte, nameTbl []byte) ([]types.FontAxis, []int) {
	if len(fvar) < 16 {
		return nil, nil
	}
	axesOff := int(binary.BigEndian.Uint16(fvar[4:6]))
	axesCount := int(binary.BigEndian.Uint16(fvar[8:10]))
	axisSize := int(binary.BigEndian.Uint16(fvar[10:12]))
	if axesCount <= 0 || axisSize < 16 || axesOff < 16 {
		return nil, nil
	}
	var axes []types.FontAxis
	var weightRange []int
	for i := 0; i < axesCount; i++ {
		a := axesOff + i*axisSize
		if a+16 > len(fvar) {
			break
		}
		tag := string(fvar[a : a+4])
		minV := fixed1616(fvar[a+4 : a+8])
		defV := fixed1616(fvar[a+8 : a+12])
		maxV := fixed1616(fvar[a+12 : a+16])
		label := ""
		if a+20 <= len(fvar) && len(nameTbl) >= 6 {
			nameID := int(binary.BigEndian.Uint16(fvar[a+18 : a+20]))
			if nameID >= 256 {
				label = nameString(nameTbl, []int{nameID})
			}
		}
		if label == "" {
			label = AxisDisplayName(tag)
		}
		if maxV > minV {
			axes = append(axes, types.FontAxis{
				Tag:     tag,
				Name:    label,
				Min:     minV,
				Max:     maxV,
				Default: defV,
			})
		}
		if tag == "wght" {
			minW := int(math.Round(minV))
			maxW := int(math.Round(maxV))
			if minW > 0 && maxW >= minW {
				weightRange = []int{minW, maxW}
			}
		}
	}
	return axes, weightRange
}

func parseLayoutFeatures(tbl []byte, nameTbl []byte, seen map[string]types.FontFeature) {
	if len(tbl) < 10 {
		return
	}
	featListOff := int(binary.BigEndian.Uint16(tbl[6:8]))
	if featListOff <= 0 || featListOff+2 > len(tbl) {
		return
	}
	count := int(binary.BigEndian.Uint16(tbl[featListOff : featListOff+2]))
	if count <= 0 || count > 4096 {
		return
	}
	for i := 0; i < count; i++ {
		rec := featListOff + 2 + i*6
		if rec+6 > len(tbl) {
			break
		}
		tag := string(tbl[rec : rec+4])
		if !relevantFeatures[tag] {
			continue
		}
		label := ""
		featOff := featListOff + int(binary.BigEndian.Uint16(tbl[rec+4:rec+6]))
		if featOff >= 0 && featOff+4 <= len(tbl) {
			paramsOff := int(binary.BigEndian.Uint16(tbl[featOff : featOff+2]))
			if paramsOff > 0 && featOff+paramsOff+4 <= len(tbl) {
				p := featOff + paramsOff
				// FeatureParams for ss01..ss20: uint16 version, uint16 uiNameID
				// FeatureParams for cv01..cv99: uint16 format, uint16 featUiLabelNameId
				if (strings.HasPrefix(tag, "ss") || strings.HasPrefix(tag, "cv")) && len(nameTbl) >= 6 {
					nameID := int(binary.BigEndian.Uint16(tbl[p+2 : p+4]))
					if nameID >= 256 {
						label = nameString(nameTbl, []int{nameID})
					}
				}
			}
		}
		if label == "" {
			label = FeatureDisplayName(tag)
		}
		if prev, ok := seen[tag]; !ok || (prev.Name == FeatureDisplayName(tag) && label != prev.Name) {
			seen[tag] = types.FontFeature{Tag: tag, Name: label}
		}
	}
}

func extractFeaturesFromTables(t map[string][]byte) []types.FontFeature {
	seen := map[string]types.FontFeature{}
	nameTbl := t["name"]
	if gsub, ok := t["GSUB"]; ok {
		parseLayoutFeatures(gsub, nameTbl, seen)
	}
	if gpos, ok := t["GPOS"]; ok {
		parseLayoutFeatures(gpos, nameTbl, seen)
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]types.FontFeature, 0, len(seen))
	for _, f := range seen {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tag < out[j].Tag })
	return out
}

// ReadFontMetaFromFile reads just the needed metadata tables from a TTF/OTF/TTC/WOFF/WOFF2 file on disk.
func ReadFontMetaFromFile(filePath string) []*FontMeta {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filePath), "."))
	if ext == "woff" || ext == "woff2" {
		info, err := os.Stat(filePath)
		if err != nil || info.Size() > MaxBytes*2 {
			return nil
		}
		buf, err := os.ReadFile(filePath)
		if err != nil {
			return nil
		}
		if m := ReadFontMeta(buf, ext); m != nil {
			return []*FontMeta{m}
		}
		return nil
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	var hdr [12]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return nil
	}
	if string(hdr[:4]) == "ttcf" {
		numFonts := int(binary.BigEndian.Uint32(hdr[8:12]))
		if numFonts <= 0 || numFonts > 64 {
			return nil
		}
		offs := make([]byte, numFonts*4)
		if _, err := io.ReadFull(f, offs); err != nil {
			return nil
		}
		var out []*FontMeta
		for i := 0; i < numFonts; i++ {
			off := int64(binary.BigEndian.Uint32(offs[i*4 : i*4+4]))
			if m := readSFNTMetaAt(f, off); m != nil {
				out = append(out, m)
			}
		}
		return out
	}
	if m := readSFNTMetaAt(f, 0); m != nil {
		return []*FontMeta{m}
	}
	return nil
}

func readSFNTMetaAt(r io.ReaderAt, baseOff int64) *FontMeta {
	var hdr [12]byte
	if _, err := r.ReadAt(hdr[:], baseOff); err != nil {
		return nil
	}
	sig := string(hdr[:4])
	if sig != "OTTO" && sig != "true" && binary.BigEndian.Uint32(hdr[:4]) != 0x00010000 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(hdr[4:6]))
	if n <= 0 || n > 128 {
		return nil
	}
	dir := make([]byte, n*16)
	if _, err := r.ReadAt(dir, baseOff+12); err != nil {
		return nil
	}
	tables := map[string][]byte{}
	for i := 0; i < n; i++ {
		rec := dir[i*16 : i*16+16]
		tag := string(rec[0:4])
		if !wantedTables[tag] {
			continue
		}
		off := int64(binary.BigEndian.Uint32(rec[8:12]))
		ln := int(binary.BigEndian.Uint32(rec[12:16]))
		if off < 0 || ln <= 0 || ln > maxWoffTableBytes {
			continue
		}
		buf := make([]byte, ln)
		if _, err := r.ReadAt(buf, off); err == nil {
			tables[tag] = buf
		}
	}
	return metaFromTables(tables)
}

func mergeAxes(dst, src []types.FontAxis) []types.FontAxis {
	if len(src) == 0 {
		return dst
	}
	seen := map[string]bool{}
	for _, a := range dst {
		seen[a.Tag] = true
	}
	for _, a := range src {
		if !seen[a.Tag] {
			seen[a.Tag] = true
			dst = append(dst, a)
		}
	}
	return dst
}

func mergeFeatures(dst, src []types.FontFeature) []types.FontFeature {
	if len(src) == 0 {
		return dst
	}
	seen := map[string]types.FontFeature{}
	for _, f := range dst {
		seen[f.Tag] = f
	}
	for _, f := range src {
		if cur, ok := seen[f.Tag]; !ok || (cur.Name == FeatureDisplayName(f.Tag) && f.Name != cur.Name) {
			seen[f.Tag] = f
		}
	}
	out := make([]types.FontFeature, 0, len(seen))
	for _, f := range seen {
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b types.FontFeature) int {
		return strings.Compare(a.Tag, b.Tag)
	})
	return out
}
