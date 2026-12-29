package live

import (
	"bytes"
	"crypto/rand"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// staticSubdirs are JVM classpath resource subdirectories that can be synced directly into the build output
// without restarting a running Spring Boot / Maven / Gradle process.
var staticSubdirs = []string{"static", "public", "templates", "resources"}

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
	rel := strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(relPath)), "/")
	const marker = "src/main/resources/"
	idx := strings.Index(rel, marker)
	if idx < 0 || (idx > 0 && rel[idx-1] != '/') {
		return false, nil
	}
	moduleDir := strings.TrimSuffix(rel[:idx], "/")
	sub := rel[idx+len(marker):]
	okSub := false
	for _, s := range staticSubdirs {
		if strings.HasPrefix(sub, s+"/") {
			okSub = true
			break
		}
	}
	if !okSub {
		return false, nil
	}
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		return false, err
	}
	synced := false
	for _, outBase := range []string{"target/classes", "build/resources/main"} {
		outDir := path.Join(moduleDir, outBase)
		if info, err := root.Stat(filepath.FromSlash(outDir)); err != nil || !info.IsDir() {
			continue
		}
		dest := path.Join(outDir, sub)
		if err := writeFileAtomic(root, dest, data); err != nil {
			return synced, err
		}
		synced = true
	}
	return synced, nil
}

// syncStaticTree scans a module's src/main/resources/{static,public,templates} and copies any files newer than
// their counterpart in an existing target/classes or build/resources/main output directory.
func syncStaticTree(projectDir, moduleDir string) int {
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return 0
	}
	defer func() { _ = root.Close() }()

	var targets []string
	for _, outBase := range []string{"target/classes", "build/resources/main"} {
		outDir := path.Join(moduleDir, outBase)
		if info, err := root.Stat(filepath.FromSlash(outDir)); err == nil && info.IsDir() {
			targets = append(targets, outDir)
		}
	}
	if len(targets) == 0 {
		return 0
	}
	copied := 0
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
			relFromResources := strings.TrimPrefix(p, path.Join(moduleDir, "src/main/resources")+"/")
			var data []byte
			for _, outDir := range targets {
				dest := path.Join(outDir, relFromResources)
				dInfo, dErr := root.Stat(filepath.FromSlash(dest))
				if data == nil && (dErr != nil || sInfo.ModTime().After(dInfo.ModTime()) || sInfo.Size() != dInfo.Size() || sInfo.Size() <= 512<<10) {
					if data, err = root.ReadFile(filepath.FromSlash(p)); err != nil {
						return nil
					}
				}
				if dErr == nil && !sInfo.ModTime().After(dInfo.ModTime()) && sInfo.Size() == dInfo.Size() {
					if sInfo.Size() > 512<<10 {
						continue
					}
					if existing, err := root.ReadFile(filepath.FromSlash(dest)); err == nil && bytes.Equal(existing, data) {
						continue
					}
				}
				if writeFileAtomic(root, dest, data) == nil {
					copied++
				}
			}
			return nil
		})
	}
	return copied
}

func isJVMProcess(p *proc) bool {
	cmd := strings.ToLower(p.Command + " " + p.FoundIn)
	return strings.Contains(cmd, "mvnw") || strings.Contains(cmd, "mvn ") || strings.Contains(cmd, "gradlew") || strings.Contains(cmd, "gradle ") || strings.Contains(cmd, "spring-boot") || strings.Contains(cmd, "pom.xml")
}
