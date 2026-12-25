package live

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/runplan"
)

func TestBoxes(t *testing.T) {
	dir := t.TempDir()
	for command, want := range map[string]string{
		"docker compose up": "docker", "docker-compose up": "docker", "cd x && podman run a": "podman", "/usr/bin/docker run a": "docker",
		"npm run docker": "", "node docker.js": "", "make up": "", "npm run dev": "",
	} {
		if got := boxes(dir, &proc{Process: runplan.Process{Command: command}}); got != want {
			t.Errorf("%s: %q, not %q", command, got, want)
		}
	}
	if got := boxes(dir, &proc{Process: runplan.Process{Command: "npm run dev", Means: "docker compose up"}}); got != "docker" {
		t.Errorf("a script: %q", got)
	}
	file(t, filepath.Join(dir, "compose.yaml"), "services: {}")
	for command, want := range map[string]string{"make up": "docker", "./dev.sh": "docker", "npm run dev": ""} {
		if got := boxes(dir, &proc{Process: runplan.Process{Command: command}}); got != want {
			t.Errorf("with a compose file, %s: %q, not %q", command, got, want)
		}
	}
}

// Only the containers of this project count: another project can have the port that the app says it has.
func TestReadBoxes(t *testing.T) {
	dir := t.TempDir()
	out := "a|2026-01-02 10:00:00 +0000 UTC|x_default|0.0.0.0:8080->3000/tcp, [::]:8080->3000/tcp, 9229/tcp|" + dir + "\n" +
		"b|2026-01-02 10:00:00 +0000 UTC|y_default|0.0.0.0:3000->3000/tcp|" + dir + "-other\n" +
		"c|2026-01-02 10:00:00 +0000 UTC|bridge|0.0.0.0:5000-5001->80-81/tcp|\n" +
		"d|2026-01-02 09:00:00 +0000 UTC|bridge|0.0.0.0:5000->80/tcp|\n" +
		"e|2026-01-02 10:00:00 +0000 UTC|host||" + filepath.Join(dir, "web") + "\nodd\n"
	got := readBoxes(out, dir, []string{"5000"}, time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC))
	want := []box{{id: "a", ports: [][2]string{{"8080", "3000"}}}, {id: "c", ports: [][2]string{{"5000", "80"}, {"5001", "81"}}}, {id: "e", host: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if m := opens.FindAllStringSubmatch("docker run -p 127.0.0.1:8080:80 --publish=90:91 -p81:82 x", -1); len(m) != 3 || m[0][1] != "8080" || m[1][1] != "90" || m[2][1] != "81" {
		t.Errorf("%v", m)
	}
}

func TestIsInside(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	file(t, filepath.Join(real, "web", "a"), "")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("links need a right here: ", err)
	}
	for _, c := range []struct {
		folder, dir string
		want        bool
	}{
		{link, link, true}, {link, filepath.Join(link, "web"), true}, {link, filepath.Join(real, "web"), true}, {real, filepath.Join(link, "web"), true},
		{link, filepath.Join(link, "gone"), true}, {real, real + "-other", false}, {filepath.Join(real, "web"), real, false},
	} {
		if got := isInside(c.folder, c.dir); got != c.want {
			t.Errorf("%s in %s: %v", c.dir, c.folder, got)
		}
	}
}
