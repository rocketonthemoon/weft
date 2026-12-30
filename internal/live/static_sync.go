package live

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// staticSubdirs are JVM classpath resource subdirectories that can be synced directly into the build output
// without restarting a running Spring Boot / Maven / Gradle / java -jar process.
var staticSubdirs = []string{"static", "public", "templates", "resources"}

var staticOutDirs = []string{"target/classes", "build/resources/main"}

type fileSnap struct {
	srcMod  time.Time
	srcSize int64
	dstMod  time.Time
	dstSize int64
}

type syncedFile struct {
	moduleDir string
	outDir    string
	src       string
}

// staticSyncer mirrors static classpath resources into JVM build output dirs, caching stat snapshots to avoid
// re-reading unchanged files every tick and tracking files weft copied so deletions can be pruned safely.
type staticSyncer struct {
	mu       sync.Mutex
	cache    map[string]fileSnap   // dest slash path -> last verified source/dest stats
	synced   map[string]syncedFile // dest slash path -> source info (only files weft wrote)
	readFile func(root *os.Root, rel string) ([]byte, error)
}

func (sy *staticSyncer) initLocked() {
	if sy.cache == nil {
		sy.cache = map[string]fileSnap{}
	}
	if sy.synced == nil {
		sy.synced = map[string]syncedFile{}
	}
}

func (sy *staticSyncer) read(root *os.Root, rel string) ([]byte, error) {
	if sy.readFile != nil {
		return sy.readFile(root, rel)
	}
	return root.ReadFile(rel)
}

// parseStaticRel extracts (moduleDir, subPathUnderResources, cleanSlashRel) if relPath targets one of staticSubdirs.
func parseStaticRel(relPath string) (moduleDir, sub, rel string, ok bool) {
	rel = strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(relPath)), "/")
	const marker = "src/main/resources/"
	idx := strings.Index(rel, marker)
	if idx < 0 || (idx > 0 && rel[idx-1] != '/') {
		return "", "", "", false
	}
	moduleDir = strings.TrimSuffix(rel[:idx], "/")
	sub = rel[idx+len(marker):]
	for _, s := range staticSubdirs {
		if strings.HasPrefix(sub, s+"/") {
			return moduleDir, sub, rel, true
		}
	}
	return "", "", "", false
}

// writeFileAtomic writes data via a sibling temp file and renames it into place inside root.
func writeFileAtomic(root *os.Root, dest string, data []byte) error {
	rel := filepath.FromSlash(dest)
	if err := root.MkdirAll(filepath.FromSlash(path.Dir(dest)), 0o755); err != nil {
		return err
	}
	tmp := filepath.FromSlash(path.Join(path.Dir(dest), "."+path.Base(dest)+".weft-"+rand.Text()[:8]+".tmp"))
	if err := root.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := root.Rename(tmp, rel); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	return nil
}

// syncStaticAsset mirrors a single modified static resource (e.g. src/main/resources/static/styles.css) into
// an existing Maven (target/classes) or Gradle (build/resources/main) output directory. Returns true if synced.
func syncStaticAsset(projectDir, relPath string) (bool, error) {
	return (&staticSyncer{}).syncAsset(projectDir, relPath)
}

func (sy *staticSyncer) syncAsset(projectDir, relPath string) (bool, error) {
	moduleDir, sub, rel, ok := parseStaticRel(relPath)
	if !ok {
		return false, nil
	}
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()

	sInfo, err := root.Stat(filepath.FromSlash(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return sy.pruneSource(root, rel) > 0, nil
	}
	if err != nil {
		return false, err
	}
	if !sInfo.Mode().IsRegular() {
		return false, nil
	}
	data, err := sy.read(root, filepath.FromSlash(rel))
	if err != nil {
		return false, err
	}
	synced := false
	for _, outBase := range staticOutDirs {
		outDir := path.Join(moduleDir, outBase)
		if info, err := root.Stat(filepath.FromSlash(outDir)); err != nil || !info.IsDir() {
			continue
		}
		dest := path.Join(outDir, sub)
		if err := writeFileAtomic(root, dest, data); err != nil {
			return synced, err
		}
		dInfo, dErr := root.Stat(filepath.FromSlash(dest))
		sy.mu.Lock()
		sy.initLocked()
		sy.synced[dest] = syncedFile{moduleDir: moduleDir, outDir: outDir, src: rel}
		if dErr == nil {
			sy.cache[dest] = fileSnap{srcMod: sInfo.ModTime(), srcSize: sInfo.Size(), dstMod: dInfo.ModTime(), dstSize: dInfo.Size()}
		} else {
			delete(sy.cache, dest)
		}
		sy.mu.Unlock()
		synced = true
	}
	return synced, nil
}

// syncStaticTree scans a module's src/main/resources/{static,public,templates,resources} and copies any files
// newer than or differing from their counterpart in an existing target/classes or build/resources/main output directory.
func syncStaticTree(projectDir, moduleDir string) int {
	return (&staticSyncer{}).syncTree(projectDir, moduleDir)
}

func (sy *staticSyncer) syncTree(projectDir, moduleDir string) int {
	moduleDir = strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(moduleDir)), "/")
	if moduleDir == "." {
		moduleDir = ""
	}
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return 0
	}
	defer func() { _ = root.Close() }()

	var targets []string
	for _, outBase := range staticOutDirs {
		outDir := path.Join(moduleDir, outBase)
		if info, err := root.Stat(filepath.FromSlash(outDir)); err == nil && info.IsDir() {
			targets = append(targets, outDir)
		}
	}
	if len(targets) == 0 {
		return 0
	}
	now := time.Now()
	copied := 0
	seen := map[string]bool{}
	for _, sub := range staticSubdirs {
		srcRoot := path.Join(moduleDir, "src/main/resources", sub)
		if info, err := root.Stat(filepath.FromSlash(srcRoot)); err != nil || !info.IsDir() {
			continue
		}
		_ = fs.WalkDir(root.FS(), srcRoot, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			sInfo, err := d.Info()
			if err != nil || !sInfo.Mode().IsRegular() {
				return nil
			}
			seen[p] = true
			relFromResources := strings.TrimPrefix(p, path.Join(moduleDir, "src/main/resources")+"/")
			var data []byte
			fresh := now.Sub(sInfo.ModTime()) < 2*time.Second
			for _, outDir := range targets {
				dest := path.Join(outDir, relFromResources)
				dInfo, dErr := root.Stat(filepath.FromSlash(dest))

				sy.mu.Lock()
				snap, hasSnap := sy.cache[dest]
				sy.mu.Unlock()

				// Skip reading file bytes when source and dest stats match the cached snapshot
				// and the mtime is old enough to guard against coarse-filesystem same-second edits.
				if !fresh && hasSnap && dErr == nil &&
					snap.srcMod.Equal(sInfo.ModTime()) && snap.srcSize == sInfo.Size() &&
					snap.dstMod.Equal(dInfo.ModTime()) && snap.dstSize == dInfo.Size() {
					continue
				}

				if data == nil && (dErr != nil || sInfo.ModTime().After(dInfo.ModTime()) || sInfo.Size() != dInfo.Size() || sInfo.Size() <= 512<<10) {
					if data, err = sy.read(root, filepath.FromSlash(p)); err != nil {
						return nil
					}
				}
				if dErr == nil && sInfo.Size() == dInfo.Size() {
					if sInfo.Size() > 512<<10 {
						if !sInfo.ModTime().After(dInfo.ModTime()) {
							sy.recordSnap(dest, fileSnap{srcMod: sInfo.ModTime(), srcSize: sInfo.Size(), dstMod: dInfo.ModTime(), dstSize: dInfo.Size()})
							continue
						}
					} else if existing, err := sy.read(root, filepath.FromSlash(dest)); err == nil && bytes.Equal(existing, data) {
						sy.recordSnap(dest, fileSnap{srcMod: sInfo.ModTime(), srcSize: sInfo.Size(), dstMod: dInfo.ModTime(), dstSize: dInfo.Size()})
						continue
					}
				}
				if writeFileAtomic(root, dest, data) == nil {
					newInfo, newErr := root.Stat(filepath.FromSlash(dest))
					sy.mu.Lock()
					sy.initLocked()
					sy.synced[dest] = syncedFile{moduleDir: moduleDir, outDir: outDir, src: p}
					if newErr == nil {
						sy.cache[dest] = fileSnap{srcMod: sInfo.ModTime(), srcSize: sInfo.Size(), dstMod: newInfo.ModTime(), dstSize: newInfo.Size()}
					} else {
						delete(sy.cache, dest)
					}
					sy.mu.Unlock()
					copied++
				}
			}
			return nil
		})
	}
	sy.pruneMissing(root, moduleDir, targets, seen)
	return copied
}

func (sy *staticSyncer) recordSnap(dest string, snap fileSnap) {
	sy.mu.Lock()
	sy.initLocked()
	sy.cache[dest] = snap
	sy.mu.Unlock()
}

func (sy *staticSyncer) pruneSource(root *os.Root, src string) int {
	var stale []string
	sy.mu.Lock()
	for dest, sf := range sy.synced {
		if sf.src == src {
			stale = append(stale, dest)
		}
	}
	sy.mu.Unlock()
	return sy.removeStale(root, stale)
}

func (sy *staticSyncer) pruneMissing(root *os.Root, moduleDir string, targets []string, seen map[string]bool) int {
	targetSet := make(map[string]bool, len(targets))
	for _, t := range targets {
		targetSet[t] = true
	}
	var stale []string
	sy.mu.Lock()
	for dest, sf := range sy.synced {
		if sf.moduleDir == moduleDir && targetSet[sf.outDir] && !seen[sf.src] {
			stale = append(stale, dest)
		}
	}
	sy.mu.Unlock()
	return sy.removeStale(root, stale)
}

func (sy *staticSyncer) removeStale(root *os.Root, stale []string) int {
	pruned := 0
	for _, dest := range stale {
		sy.mu.Lock()
		sf, ok := sy.synced[dest]
		sy.mu.Unlock()
		if !ok {
			continue
		}
		if _, err := root.Stat(filepath.FromSlash(sf.src)); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := root.Remove(filepath.FromSlash(dest)); err == nil || errors.Is(err, fs.ErrNotExist) {
			sy.mu.Lock()
			delete(sy.synced, dest)
			delete(sy.cache, dest)
			sy.mu.Unlock()
			if err == nil {
				pruned++
			}
		}
	}
	return pruned
}

// staticSyncActive reports whether static-asset live sync is currently active for ss. Caller holds s.mu.
func (s *Server) staticSyncActive(ss *session) bool {
	if ss == nil || s.session != ss {
		return false
	}
	for _, p := range ss.procs {
		if !p.stopped && p.Status == running && isJVMProcess(p) {
			return true
		}
	}
	return false
}

func isJavaJarCommand(command string) bool {
	fields := strings.Fields(strings.ToLower(command))
	seenJava := false
	for _, f := range fields {
		f = strings.Trim(f, `"'`)
		if !seenJava {
			base := f
			if i := strings.LastIndexAny(base, `/\`); i >= 0 {
				base = base[i+1:]
			}
			if base == "java" || base == "java.exe" {
				seenJava = true
			}
			continue
		}
		if f == "--" {
			return false
		}
		if f == "-jar" {
			return true
		}
	}
	return false
}

func isJVMProcess(p *proc) bool {
	cmd := strings.ToLower(p.Command + " " + p.FoundIn)
	return strings.Contains(cmd, "mvnw") || strings.Contains(cmd, "mvn ") || strings.Contains(cmd, "gradlew") || strings.Contains(cmd, "gradle ") || strings.Contains(cmd, "spring-boot") || strings.Contains(cmd, "pom.xml") || isJavaJarCommand(p.Command)
}
