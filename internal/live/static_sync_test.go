package live

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/runplan"
	"github.com/rocketonthemoon/weft/internal/term"
)

func TestSyncStaticAssetMavenAndGradle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "src", "main", "resources", "static", "styles.css")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("body { color: red; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Without an existing build output folder, sync should be a no-op.
	if synced, err := syncStaticAsset(dir, "src/main/resources/static/styles.css"); err != nil || synced {
		t.Fatalf("expected no-op without target dir: synced=%v err=%v", synced, err)
	}
	// Create Maven target/classes and verify single-file sync copies the updated CSS.
	if err := os.MkdirAll(filepath.Join(dir, "target", "classes"), 0o755); err != nil {
		t.Fatal(err)
	}
	synced, err := syncStaticAsset(dir, "src/main/resources/static/styles.css")
	if err != nil || !synced {
		t.Fatalf("expected sync to target/classes: synced=%v err=%v", synced, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "target", "classes", "static", "styles.css"))
	if err != nil || string(got) != "body { color: red; }" {
		t.Fatalf("unexpected target content: %q err=%v", string(got), err)
	}
	// Update source with a newer mtime and verify syncStaticTree mirrors it to Gradle output too.
	if err := os.MkdirAll(filepath.Join(dir, "build", "resources", "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("body { color: green; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(src, future, future)
	if n := syncStaticTree(dir, ""); n < 2 {
		t.Fatalf("expected both Maven and Gradle targets synced, got %d", n)
	}
	gotGradle, err := os.ReadFile(filepath.Join(dir, "build", "resources", "main", "static", "styles.css"))
	if err != nil || string(gotGradle) != "body { color: green; }" {
		t.Fatalf("unexpected gradle content: %q err=%v", string(gotGradle), err)
	}
	// Same-byte-size edit with an older mtime than dest must still sync via content comparison, leaving no temp files.
	if err := os.WriteFile(src, []byte("body { color: #000; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	mavenDest := filepath.Join(dir, "target", "classes", "static", "styles.css")
	if err := os.WriteFile(mavenDest, []byte("body { color: #fff; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Second)
	future = time.Now().Add(10 * time.Second)
	_ = os.Chtimes(src, past, past)
	_ = os.Chtimes(mavenDest, future, future)
	if n := syncStaticTree(dir, ""); n < 1 {
		t.Fatalf("expected same-size edit with older mtime to sync, got %d", n)
	}
	if got, err := os.ReadFile(mavenDest); err != nil || string(got) != "body { color: #000; }" {
		t.Fatalf("expected updated same-size content, got %q err=%v", string(got), err)
	}
	entries, err := os.ReadDir(filepath.Dir(mavenDest))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("leftover temp file %q after atomic sync", e.Name())
		}
	}
}

func TestSpringBootDetectionAndStage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pom.xml"), []byte("<project><artifactId>spring-boot-starter-web</artifactId></project>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mvnw"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := runplan.Detect(dir)
	if err != nil || len(plan.Processes) != 1 || plan.Processes[0].Name != "Spring Boot" || !plan.Processes[0].Pages {
		t.Fatalf("unexpected plan: %+v err=%v", plan, err)
	}
	if got := term.Address([]byte("o.s.b.w.embedded.tomcat.TomcatWebServer  : Tomcat started on port 8080 (http)")); got != "http://localhost:8080" {
		t.Fatalf("expected Spring Boot address, got %q", got)
	}
	if got := detectStage([]byte("[INFO] --- maven-compiler-plugin:3.13.0:compile ---")); got != "Compiling" {
		t.Fatalf("expected Compiling stage, got %q", got)
	}
	if got := detectStage([]byte("Starting SpotifyApplication using Java 21")); got != "Starting Spring Boot" {
		t.Fatalf("expected Starting Spring Boot stage, got %q", got)
	}
}
