package live

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/runplan"
	"github.com/rocketonthemoon/weft/internal/store"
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
	if synced, err := (&staticSyncer{}).syncAsset(dir, "src/main/resources/static/styles.css"); err != nil || synced {
		t.Fatalf("expected no-op without target dir: synced=%v err=%v", synced, err)
	}
	// Create Maven target/classes and verify single-file sync copies the updated CSS.
	if err := os.MkdirAll(filepath.Join(dir, "target", "classes"), 0o755); err != nil {
		t.Fatal(err)
	}
	synced, err := (&staticSyncer{}).syncAsset(dir, "src/main/resources/static/styles.css")
	if err != nil || !synced {
		t.Fatalf("expected sync to target/classes: synced=%v err=%v", synced, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "target", "classes", "static", "styles.css"))
	if err != nil || string(got) != "body { color: red; }" {
		t.Fatalf("unexpected target content: %q err=%v", string(got), err)
	}
	// Update source with a newer mtime and verify that syncTree mirrors it to Gradle output too.
	if err := os.MkdirAll(filepath.Join(dir, "build", "resources", "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("body { color: green; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(src, future, future)
	if n := (&staticSyncer{}).syncTree(dir, ""); n < 2 {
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
	if n := (&staticSyncer{}).syncTree(dir, ""); n < 1 {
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

func TestStaticSyncJavaJarDetection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cmd  string
		want bool
	}{
		{"java -jar target/app.jar", true},
		{"java.exe -Xmx512m -jar target/app.jar", true},
		{"JAVA -Dspring.profiles.active=dev -jar app.jar", true},
		{"/usr/lib/jvm/java-21/bin/java -jar build/libs/app.jar", true},
		{`"C:\Program Files\Java\jdk-21\bin\java.exe" -jar target\app.jar`, true},
		{"env FOO=bar java -jar target/app.jar", true},
		{"./mvnw spring-boot:run", true},
		{"./gradlew bootRun", true},
		{"java -version", false},
		{"javascript -jar foo.jar", false},
		{"echo -jar app.jar", false},
		{"java -cp app.jar com.example.Main -- -jar", false},
		{"npm run dev", false},
	}
	for _, tc := range cases {
		if got := isJVMProcess(&proc{Process: runplan.Process{Command: tc.cmd}}); got != tc.want {
			t.Errorf("isJVMProcess(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}

	p := &proc{Process: runplan.Process{Command: "java.exe -Xmx512m -jar target/app.jar"}, Status: running}
	ss := &session{procs: []*proc{p}}
	s := &Server{session: ss}
	if !s.staticSyncActive(ss) {
		t.Fatal("expected staticSyncActive to be true for running java -jar process")
	}
	p.stopped = true
	if s.staticSyncActive(ss) {
		t.Fatal("expected staticSyncActive to be false when process is stopped")
	}
	p.stopped, p.Status = false, ended
	if s.staticSyncActive(ss) {
		t.Fatal("expected staticSyncActive to be false when process has ended")
	}
}

func TestStaticSyncSkipsUnchangedFileReads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "src", "main", "resources", "static", "app.css")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "target", "classes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("body { color: blue; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	if err := os.Chtimes(src, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	reads := 0
	sy := &staticSyncer{
		readFile: func(root *os.Root, rel string) ([]byte, error) {
			reads++
			return root.ReadFile(rel)
		},
	}

	if n := sy.syncTree(dir, ""); n != 1 {
		t.Fatalf("first syncTree copied = %d, want 1", n)
	}
	if reads == 0 {
		t.Fatal("expected first syncTree to read source bytes")
	}

	// Second tick with unchanged mtime/size (older than 2s) must skip all byte reads.
	reads = 0
	if n := sy.syncTree(dir, ""); n != 0 {
		t.Fatalf("second syncTree copied = %d, want 0", n)
	}
	if reads != 0 {
		t.Fatalf("expected 0 byte reads on unchanged cached file, got %d", reads)
	}

	// Freshly modified file (within 2s) re-reads bytes to guard against coarse-FS same-second edits.
	freshTime := time.Now()
	if err := os.WriteFile(src, []byte("body { color: teal; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(src, freshTime, freshTime); err != nil {
		t.Fatal(err)
	}
	reads = 0
	if n := sy.syncTree(dir, ""); n != 1 {
		t.Fatalf("fresh edit syncTree copied = %d, want 1", n)
	}
	if reads == 0 {
		t.Fatal("expected fresh edit to read file bytes")
	}
	reads = 0
	if n := sy.syncTree(dir, ""); n != 0 {
		t.Fatalf("repeat fresh syncTree copied = %d, want 0", n)
	}
	if reads == 0 {
		t.Fatal("expected file within 2s freshness window to be re-read")
	}
	got, err := os.ReadFile(filepath.Join(dir, "target", "classes", "static", "app.css"))
	if err != nil || string(got) != "body { color: teal; }" {
		t.Fatalf("unexpected synced content: %q err=%v", string(got), err)
	}
}

func TestStaticSyncPrunesDeletedSyncedAssets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "src", "main", "resources", "static")
	mavenDir := filepath.Join(dir, "target", "classes", "static")
	gradleDir := filepath.Join(dir, "build", "resources", "main", "static")
	for _, d := range []string{srcDir, mavenDir, gradleDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Unrelated target file and identical pre-existing file must NEVER be pruned by weft.
	unrelated := filepath.Join(mavenDir, "generated.js")
	if err := os.WriteFile(unrelated, []byte("// compiled"), 0o644); err != nil {
		t.Fatal(err)
	}
	sameSrc := filepath.Join(srcDir, "preexisting.css")
	sameDst := filepath.Join(mavenDir, "preexisting.css")
	if err := os.WriteFile(sameSrc, []byte("/* same */"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sameDst, []byte("/* same */"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Second)
	future := time.Now().Add(10 * time.Second)
	_ = os.Chtimes(sameSrc, past, past)
	_ = os.Chtimes(sameDst, future, future)

	trackedSrc := filepath.Join(srcDir, "tracked.css")
	singleSrc := filepath.Join(srcDir, "single.css")
	if err := os.WriteFile(trackedSrc, []byte(".a{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(singleSrc, []byte(".b{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	sy := &staticSyncer{}
	if n := sy.syncTree(dir, ""); n < 2 {
		t.Fatalf("expected tracked.css synced to both targets, got %d", n)
	}
	// Sync single.css via syncAsset too (already copied above; re-sync ensures tracking).
	if synced, err := sy.syncAsset(dir, "src/main/resources/static/single.css"); err != nil || !synced {
		t.Fatalf("expected single.css synced: synced=%v err=%v", synced, err)
	}

	for _, f := range []string{trackedSrc, singleSrc, sameSrc} {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}

	sy.syncTree(dir, "")

	for _, removed := range []string{
		filepath.Join(mavenDir, "tracked.css"),
		filepath.Join(gradleDir, "tracked.css"),
		filepath.Join(mavenDir, "single.css"),
		filepath.Join(gradleDir, "single.css"),
	} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Errorf("expected previously synced %s to be pruned, stat err=%v", removed, err)
		}
	}
	for _, kept := range []string{unrelated, sameDst} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("expected non-weft file %s to remain, stat err=%v", kept, err)
		}
	}
}

func TestStaticSyncOnWriteHook(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "src", "main", "resources", "static")
	mavenDir := filepath.Join(dir, "target", "classes")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(mavenDir, 0o755); err != nil {
		t.Fatal(err)
	}

	p := &proc{Process: runplan.Process{Command: "java -jar target/app.jar"}, Status: running}
	ss := &session{
		project: store.Project{Folder: dir},
		procs:   []*proc{p},
	}
	s := &Server{session: ss}
	hook := s.syncWrittenAsset(ss)

	liveSrc := filepath.Join(srcDir, "live.css")
	liveDst := filepath.Join(mavenDir, "static", "live.css")
	if err := os.WriteFile(liveSrc, []byte("body { background: black; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	hook("src/main/resources/static/live.css")
	got, err := os.ReadFile(liveDst)
	if err != nil || string(got) != "body { background: black; }" {
		t.Fatalf("expected immediate sync from onWrite hook, got %q err=%v", string(got), err)
	}

	// Deleting a previously synced asset and invoking the hook prunes the target immediately.
	if err := os.Remove(liveSrc); err != nil {
		t.Fatal(err)
	}
	hook("src/main/resources/static/live.css")
	if _, err := os.Stat(liveDst); !os.IsNotExist(err) {
		t.Fatalf("expected live.css to be pruned on delete hook, stat err=%v", err)
	}

	// When the JVM process has ended, the hook must be a no-op.
	p.Status = ended
	afterSrc := filepath.Join(srcDir, "after.css")
	afterDst := filepath.Join(mavenDir, "static", "after.css")
	if err := os.WriteFile(afterSrc, []byte("body {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	hook("src/main/resources/static/after.css")
	if _, err := os.Stat(afterDst); !os.IsNotExist(err) {
		t.Fatalf("expected no sync when JVM process ended, stat err=%v", err)
	}
}
