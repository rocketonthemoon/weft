package live

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/term"
)

// Commands that run the app in containers need two things that others don't. The address that the app prints is the one
// inside of its container, so Docker is asked which port that is on this computer. And ending the command leaves the
// containers behind, so it is asked to end as a person would: with Ctrl+C.

var (
	boxTool  = regexp.MustCompile(`(?:^|[\s;&|(/\\])(docker|podman)(?:-compose\s|(?:\.exe)?\s+(?:-\S+\s+)*(?:compose|run|start|container)\b)`)
	runsFile = regexp.MustCompile(`^(?:make|just|task)(?:\s|$)|^(?:(?:ba|z)?sh\s+)?\.?/?[\w./-]+\.sh(?:\s|$)`)
	opens    = regexp.MustCompile(`(?:\s-p|\s--publish)[ =]?(?:[\d.]+:)?(\d+):\d+`)
	portPair = regexp.MustCompile(`(\d+)(?:-(\d+))?->(\d+)(?:-\d+)?/tcp`)
	noDocker = regexp.MustCompile(`(?i)cannot connect to the docker daemon|failed to connect to the docker api|cannot connect to podman|error during connect: .*docker`)
)

// boxes tells which program runs the containers of p, or "" if it has none.
func boxes(folder string, p *proc) string {
	if m := boxTool.FindStringSubmatch(p.Command + " \n" + p.Means); m != nil {
		return m[1]
	}
	if runsFile.MatchString(p.Command) {
		for _, name := range []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml", "Dockerfile"} {
			for _, dir := range []string{"", p.Dir} {
				if _, err := os.Stat(filepath.Join(folder, filepath.FromSlash(dir), name)); err == nil {
					return "docker"
				}
			}
		}
	}
	return ""
}

const apiWait = 10 * time.Second // for pages, when something else answers already

type box struct {
	id    string
	ports [][2]string // on this computer, and inside
	host  bool        // it has the network of this computer
}

func boxCommand(ctx context.Context, tool string, args ...string) (string, error) {
	env := term.Env()
	bin, err := term.Find(tool, env)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	cmd.Dir = os.TempDir() // not the project's folder: nothing in it may change what this does
	out, err := cmd.Output()
	return string(out), err
}

// listBoxes finds the running containers that p started: those of a compose file in the project, and the one that has
// the port that the command names.
func listBoxes(tool, folder string, p *proc, since time.Time) ([]box, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := boxCommand(ctx, tool, "ps", "--no-trunc", "--format", `{{.ID}}|{{.CreatedAt}}|{{.Networks}}|{{.Ports}}|{{.Label "com.docker.compose.project.working_dir"}}`)
	if err != nil {
		return nil, err
	}
	var named []string
	for _, m := range opens.FindAllStringSubmatch(p.Command+" "+p.Means, -1) {
		named = append(named, m[1])
	}
	return readBoxes(out, folder, named, since), nil
}

func readBoxes(out, folder string, named []string, since time.Time) []box {
	var list []box
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimRight(line, "\r\n"), "|", 5)
		if len(f) != 5 {
			continue
		}
		b := box{id: f[0], host: f[2] == "host"}
		for _, m := range portPair.FindAllStringSubmatch(f[3], -1) {
			from, _ := strconv.Atoi(m[1])
			to, _ := strconv.Atoi(m[2])
			in, _ := strconv.Atoi(m[3])
			for i := 0; i == 0 || from+i <= to && i < 50; i++ {
				if pair := [2]string{strconv.Itoa(from + i), strconv.Itoa(in + i)}; !slices.Contains(b.ports, pair) { // it is there for IPv4 and IPv6
					b.ports = append(b.ports, pair)
				}
			}
		}
		mine := f[4] != "" && isInside(folder, f[4])
		if !mine && f[4] == "" && len(f[1]) >= 25 {
			made, err := time.Parse("2006-01-02 15:04:05 -0700", f[1][:25])
			mine = err == nil && made.After(since.Add(-2*time.Second)) &&
				slices.ContainsFunc(b.ports, func(x [2]string) bool { return slices.Contains(named, x[0]) })
		}
		if mine {
			list = append(list, b)
		}
	}
	return list
}

// isInside reports whether dir is folder or inside it, also when a link leads to one of them.
func isInside(folder, dir string) bool {
	in := func(folder, dir string) bool {
		rel, err := filepath.Rel(folder, dir)
		return err == nil && fs.ValidPath(filepath.ToSlash(rel))
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	return in(folder, dir) || in(real(folder), real(dir))
}

// findBoxes puts the app of p on the canvas once one of its containers answers. The first time, that can take as long as
// it takes to load and build them.
func (s *Server) findBoxes(ss *session, p *proc, run int, tool string) {
	began := time.Now()
	var answered, seen time.Time
	told, settled := false, false
	for wait := time.Second; ; time.Sleep(wait) {
		if time.Since(began) > time.Minute {
			wait = 3 * time.Second
		}
		s.mu.Lock()
		over, said := p.run != run || p.stopped || p.Status == ended, p.said
		s.mu.Unlock()
		if over {
			return
		}
		list, err := listBoxes(tool, ss.project.Folder, p, began)
		if err != nil { // such as Docker that only answers the administrator: what the app says has to do
			if said != "" {
				s.boxFound(p, run, said, nil)
				return
			}
			continue
		}
		if len(list) == 0 {
			continue
		}
		if seen.IsZero() {
			seen = time.Now()
		}
		var ids, origins []string
		host := false
		_, port, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(said, "https://"), "http://"), ":")
		for _, b := range list {
			ids = append(ids, b.id)
			host = host || b.host
			for _, x := range b.ports {
				if said != "" && x[1] == port {
					scheme, _, _ := strings.Cut(said, ":")
					origins = slices.Insert(origins, 0, scheme+"://localhost:"+x[0])
				} else {
					origins = append(origins, "http://localhost:"+x[0])
				}
			}
		}
		s.mu.Lock()
		if p.run == run {
			p.boxes = ids
		}
		s.mu.Unlock()
		if len(origins) == 0 {
			if host && said != "" {
				s.boxFound(p, run, said, ids)
				return
			}
			if !host && !told && time.Since(seen) > 5*time.Second {
				told = true
				s.mu.Lock()
				if p.run == run {
					p.Problem = "The container opens no port to this computer, so its pages can't be shown. Add one to it, such as 3000:3000, and start again."
					s.output(p, []byte("\r\n"+p.Problem+"\r\n"))
					s.changed()
				}
				s.mu.Unlock()
			}
			continue
		}
		// A database has a port too, and an API is often ready before the container with the pages even starts.
		first := ""
		for _, o := range origins {
			any, pages := looksLikePages(o)
			if pages {
				s.boxFound(p, run, o, ids)
				return
			}
			if any && first == "" {
				first = o
			}
		}
		if first != "" {
			if answered.IsZero() {
				answered = time.Now()
			}
			// Then it has no pages, or they take long: what there is, until they come.
			if !settled && time.Since(answered) > apiWait {
				settled = true
				s.boxFound(p, run, first, ids)
			}
			if time.Since(answered) > answerWait {
				return
			}
		}
	}
}

func (s *Server) boxFound(p *proc, run int, origin string, ids []string) {
	s.mu.Lock()
	if p.run != run || p.stopped {
		s.mu.Unlock()
		return
	}
	p.Address, p.Problem, p.boxes = origin, "", ids
	s.mu.Unlock()
	s.whenAnswering(p, run, origin)
}

func looksLikePages(origin string) (any, pages bool) {
	if strings.HasPrefix(origin, "https:") {
		return true, true // its certificate is its own, so there is nothing to ask
	}
	c := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(origin + "/")
	if err != nil {
		return false, false
	}
	_ = r.Body.Close()
	return true, r.StatusCode/100 == 3 || strings.HasPrefix(r.Header.Get("Content-Type"), "text/html")
}

// endBoxes stops a command with containers, and what it leaves.
func (s *Server) endBoxes(ss *session, p *proc, t *term.Term, tool string, began time.Time) {
	list, err := listBoxes(tool, ss.project.Folder, p, began)
	s.mu.Lock()
	ids := slices.Clone(p.boxes)
	s.mu.Unlock()
	if err == nil {
		for _, b := range list {
			if !slices.Contains(ids, b.id) {
				ids = append(ids, b.id)
			}
		}
	}
	// The second time means: don't wait for them any longer.
	for _, wait := range []time.Duration{5 * time.Second, 1500 * time.Millisecond} {
		_, _ = t.Write([]byte{3})
		select {
		case <-t.Done():
		case <-time.After(wait):
			continue
		}
		break
	}
	t.Stop()
	if len(ids) == 0 {
		return
	}
	// Some hear neither Ctrl+C nor the end of the command. Those that are gone already cost nothing.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = boxCommand(ctx, tool, append([]string{"stop", "-t", "1"}, ids...)...)
}
