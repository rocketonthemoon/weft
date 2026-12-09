package fonts

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/rocketonthemoon/weft/internal/types"
)

// SystemFontEntry describes one installed OS font family with its available styles, variable axes, and OpenType features.
type SystemFontEntry struct {
	Family   string              `json:"family"`
	Styles   []string            `json:"styles"`
	Axes     []types.FontAxis    `json:"axes,omitempty"`
	Features []types.FontFeature `json:"features,omitempty"`
}

// FontCatalog is returned by GET /api/fonts/catalog.
type FontCatalog struct {
	Google []GoogleCatalogEntry `json:"google"`
	System []SystemFontEntry    `json:"system"`
}

var (
	sysFontsMu     sync.Mutex
	sysFontsCached []SystemFontEntry
	sysFontsLoaded bool
)

func systemFontDirs() []string {
	var dirs []string
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		winDir := os.Getenv("WINDIR")
		if winDir == "" {
			winDir = `C:\Windows`
		}
		dirs = append(dirs, filepath.Join(winDir, "Fonts"))
		localApp := os.Getenv("LOCALAPPDATA")
		if localApp == "" && home != "" {
			localApp = filepath.Join(home, "AppData", "Local")
		}
		if localApp != "" {
			dirs = append(dirs, filepath.Join(localApp, "Microsoft", "Windows", "Fonts"))
		}
	case "darwin":
		dirs = append(dirs, "/System/Library/Fonts", "/Library/Fonts")
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "Library", "Fonts"))
		}
	default:
		dirs = append(dirs, "/usr/share/fonts", "/usr/local/share/fonts")
		if home != "" {
			dirs = append(dirs, filepath.Join(home, ".local", "share", "fonts"), filepath.Join(home, ".fonts"))
		}
	}
	return dirs
}

func isFontFileExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ttf", ".otf", ".ttc", ".woff", ".woff2":
		return true
	}
	return false
}

// SystemFonts scans OS font directories once and caches the discovered families with styles, axes, and features.
func SystemFonts() []SystemFontEntry {
	sysFontsMu.Lock()
	if sysFontsLoaded {
		out := sysFontsCached
		sysFontsMu.Unlock()
		return out
	}
	sysFontsMu.Unlock()

	list := scanSystemFonts()

	sysFontsMu.Lock()
	sysFontsCached = list
	sysFontsLoaded = true
	sysFontsMu.Unlock()
	return list
}

// RefreshSystemFonts clears the system font cache and rescans OS font directories.
func RefreshSystemFonts() []SystemFontEntry {
	list := scanSystemFonts()
	sysFontsMu.Lock()
	sysFontsCached = list
	sysFontsLoaded = true
	sysFontsMu.Unlock()
	return list
}

func scanSystemFonts() []SystemFontEntry {
	type accum struct {
		family   string
		styles   map[string]bool
		axes     []types.FontAxis
		features []types.FontFeature
	}
	byKey := map[string]*accum{}

	addMeta := func(m *FontMeta) {
		if m == nil || m.Family == "" || strings.HasPrefix(m.Family, ".") {
			return
		}
		key := strings.ToLower(m.Family)
		acc := byKey[key]
		if acc == nil {
			acc = &accum{family: m.Family, styles: map[string]bool{}}
			byKey[key] = acc
		}
		acc.axes = mergeAxes(acc.axes, m.Axes)
		acc.features = mergeFeatures(acc.features, m.Features)

		italic := m.Style == "italic"
		suffix := ""
		if italic {
			suffix = "i"
		}
		if len(m.WeightRange) == 2 && m.WeightRange[1] > m.WeightRange[0] {
			minW := ((m.WeightRange[0] + 99) / 100) * 100
			if minW < 100 {
				minW = 100
			}
			maxW := (m.WeightRange[1] / 100) * 100
			if maxW > 900 {
				maxW = 900
			}
			for w := minW; w <= maxW; w += 100 {
				acc.styles[fmt.Sprintf("%d%s", w, suffix)] = true
			}
		} else {
			w := 400
			if m.Weight != nil && *m.Weight > 0 {
				w = *m.Weight
			}
			acc.styles[fmt.Sprintf("%d%s", w, suffix)] = true
		}
	}

	seenPaths := map[string]bool{}
	for _, root := range systemFontDirs() {
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if !isFontFileExt(d.Name()) || seenPaths[p] {
				return nil
			}
			seenPaths[p] = true
			for _, m := range ReadFontMetaFromFile(p) {
				addMeta(m)
			}
			return nil
		})
	}

	out := make([]SystemFontEntry, 0, len(byKey))
	for _, acc := range byKey {
		styles := make([]string, 0, len(acc.styles))
		for s := range acc.styles {
			styles = append(styles, s)
		}
		sort.Slice(styles, func(i, j int) bool {
			ai := strings.TrimSuffix(styles[i], "i")
			aj := strings.TrimSuffix(styles[j], "i")
			ii := strings.HasSuffix(styles[i], "i")
			ij := strings.HasSuffix(styles[j], "i")
			if ii != ij {
				return !ii
			}
			if len(ai) != len(aj) {
				return len(ai) < len(aj)
			}
			return ai < aj
		})
		out = append(out, SystemFontEntry{
			Family:   acc.family,
			Styles:   styles,
			Axes:     acc.axes,
			Features: acc.features,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Family) < strings.ToLower(out[j].Family)
	})
	return out
}

// Catalog returns both the embedded Google Fonts catalog and scanned OS system fonts.
func Catalog() FontCatalog {
	return FontCatalog{
		Google: GoogleCatalog(),
		System: SystemFonts(),
	}
}
