package runplan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"
)

// lifecycleScripts are the package.json scripts whose contents are hash-pinned on a Plan.
var lifecycleScripts = []string{
	"dev", "predev", "postdev",
	"start", "prestart", "poststart",
	"install", "preinstall", "postinstall",
	"prepare",
}

const maxConsecutiveWS = 8

// SanitizeDisplay escapes dangerous Unicode characters (bidi overrides/isolates/marks,
// zero-width characters, C0/C1 control characters except \n and \t, other unicode.C
// characters, and replacement chars) and collapses suspiciously long runs (>8) of spaces
// or tabs into a visible marker so trailing flags cannot be pushed out of view.
func SanitizeDisplay(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	var wsBuf []byte
	flushWS := func() {
		n := len(wsBuf)
		if n == 0 {
			return
		}
		if n > maxConsecutiveWS {
			hasSpace, hasTab := false, false
			for _, b := range wsBuf {
				if b == ' ' {
					hasSpace = true
				} else {
					hasTab = true
				}
			}
			kind := "spaces/tabs"
			switch {
			case hasSpace && !hasTab:
				kind = "spaces"
			case hasTab && !hasSpace:
				kind = "tabs"
			}
			fmt.Fprintf(&out, " [%d %s] ", n, kind)
		} else {
			out.Write(wsBuf)
		}
		wsBuf = wsBuf[:0]
	}
	for _, r := range s {
		switch {
		case r == ' ' || r == '\t':
			wsBuf = append(wsBuf, byte(r))
		case r == '\n':
			flushWS()
			out.WriteByte('\n')
		case isDangerousRune(r):
			flushWS()
			fmt.Fprintf(&out, "<U+%04X>", r)
		default:
			flushWS()
			out.WriteRune(r)
		}
	}
	flushWS()
	return out.String()
}

func isDangerousRune(r rune) bool {
	if r == '\n' || r == '\t' {
		return false
	}
	// Bidi overrides, isolates, and directional marks.
	if (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C {
		return true
	}
	// Zero-width characters and BOM.
	if (r >= 0x200B && r <= 0x200D) || r == 0xFEFF {
		return true
	}
	// C0/C1 control characters (except \n and \t handled above).
	if r < 0x20 || (r >= 0x7F && r <= 0x9F) {
		return true
	}
	return unicode.Is(unicode.C, r) || r == unicode.ReplacementChar
}

// ScriptHashes computes SHA-256 hex digests for lifecycle scripts in package.json files
// referenced by p (plus the project root) under os.OpenRoot(dir) confinement.
func ScriptHashes(dir string, p Plan) map[string]string {
	fsys, done := inside(dir)
	defer done()
	return scriptHashes(fsys, p)
}

func scriptHashes(fsys fs.FS, p Plan) map[string]string {
	d := detector{fsys: fsys}
	dirs := []string{"."}
	addDir := func(at string) {
		at = path.Clean("./" + at)
		if !fs.ValidPath(at) || slices.Contains(dirs, at) {
			return
		}
		dirs = append(dirs, at)
	}
	for _, proc := range p.Processes {
		if proc.Dir != "" {
			addDir(proc.Dir)
		}
		if proc.FoundIn != "" && path.Base(proc.FoundIn) == "package.json" {
			addDir(path.Dir(proc.FoundIn))
		}
	}
	var out map[string]string
	for _, at := range dirs {
		raw := d.read(at, "package.json")
		if raw == "" {
			continue
		}
		var pkg packageJSON
		if json.Unmarshal([]byte(raw), &pkg) != nil {
			continue
		}
		for _, name := range lifecycleScripts {
			val := pkg.Scripts[name]
			if val == "" {
				continue
			}
			sum := sha256.Sum256([]byte(val))
			key := name
			if at != "." && at != "" {
				key = at + ":" + name
			}
			if out == nil {
				out = map[string]string{}
			}
			out[key] = hex.EncodeToString(sum[:])
		}
	}
	return out
}

// ChangedScripts returns the sorted names of lifecycle scripts whose hashes differ
// between approved plan p and now (added, modified, or removed).
func (p Plan) ChangedScripts(now Plan) []string {
	if maps.Equal(p.Scripts, now.Scripts) {
		return nil
	}
	var changed []string
	for k, v := range now.Scripts {
		if p.Scripts[k] != v {
			changed = append(changed, k)
		}
	}
	for k := range p.Scripts {
		if _, ok := now.Scripts[k]; !ok {
			changed = append(changed, k)
		}
	}
	slices.Sort(changed)
	return changed
}
