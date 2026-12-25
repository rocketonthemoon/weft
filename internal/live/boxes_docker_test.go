package live

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const boxed = `package main

import ("fmt"; "net"; "net/http"; "os"; "os/signal"; "syscall")

func main() {
	if len(os.Args) > 1 { return }
	if os.Getenv("DEAF") != "" { signal.Ignore(syscall.SIGTERM, syscall.SIGINT) }
	if os.Getenv("TELL") != "" { fmt.Println("Local: http://localhost:3000/") }
	kind := os.Getenv("KIND")
	if kind == "store" { // like Redis: it speaks something else
		ln, _ := net.Listen("tcp", ":3000")
		for { c, err := ln.Accept(); if err == nil { b := make([]byte, 99); c.Read(b); fmt.Fprint(c, "-ERR unknown command\r\n"); c.Close() } }
	}
	ln, _ := net.Listen("tcp", ":3000")
	http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", kind); fmt.Fprint(w, "<h1>x</h1>") }))
}
`

func dockerSays(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestContainers uses Docker itself, where it is there and runs Linux containers.
func TestContainers(t *testing.T) {
	if out, err := exec.Command("docker", "info", "--format", "{{.OSType}}").Output(); err != nil || strings.TrimSpace(string(out)) != "linux" {
		t.Skip("no Docker for Linux containers here")
	}
	image := t.TempDir()
	file(t, filepath.Join(image, "main.go"), boxed)
	file(t, filepath.Join(image, "Dockerfile"), "FROM scratch\nCOPY server /server\nCMD [\"/server\"]\n")
	build := exec.Command("go", "build", "-o", "server", "main.go")
	build.Dir = image
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	const name = "weft-test-boxes"
	dockerSays(t, "build", "-q", "-t", name, image)
	t.Cleanup(func() { _ = exec.Command("docker", "rmi", "-f", name).Run() })

	for what, c := range map[string]struct{ compose, command, port, problem, first string }{
		"another port outside":    {compose: "web: {image: X, ports: ['18081:3000'], environment: {TELL: 1, KIND: text/html}}", port: "18081"},
		"pages, not the api":      {compose: "api: {image: X, ports: ['18082:3000'], environment: {TELL: 1, KIND: application/json}}, web: {image: X, ports: ['18083:3000'], environment: {KIND: text/html}}", port: "18083"},
		"front, back and store":   {compose: "cache: {image: X, ports: ['18086:3000'], environment: {KIND: store}}, back: {image: X, ports: ['18087:3000'], environment: {TELL: 1, KIND: application/json}}, front: {image: X, ports: ['18088:3000'], environment: {TELL: 1, KIND: text/html}}", port: "18088"},
		"pages come late":         {compose: "back: {image: X, ports: ['18089:3000'], environment: {TELL: 1, KIND: application/json}, healthcheck: {test: [CMD, /server, check], interval: 13s}}, front: {image: X, ports: ['18090:3000'], environment: {KIND: text/html}, depends_on: {back: {condition: service_healthy}}}", port: "18090", first: "18089"},
		"it does not want to end": {compose: "web: {image: X, ports: ['18084:3000'], environment: {DEAF: 1, KIND: text/html}}", port: "18084"},
		"no port":                 {compose: "web: {image: X, environment: {TELL: 1, KIND: text/html}}", problem: "opens no port"},
		"one container":           {command: "docker run -p 18085:3000 -e DEAF=1 -e KIND=text/html " + name, port: "18085"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, _ := server(t)
			dir := t.TempDir()
			file(t, filepath.Join(dir, "readme.txt"), "x")
			if c.compose != "" {
				file(t, filepath.Join(dir, "compose.yaml"), "name: weft-test-"+strings.NewReplacer(" ", "-", ",", "").Replace(what)+"\nservices: {"+strings.ReplaceAll(c.compose, "X", name)+"}\n")
				c.command = "docker compose up"
				t.Cleanup(func() {
					down := exec.Command("docker", "compose", "down", "-t", "1")
					down.Dir = dir
					_ = down.Run()
				})
			}
			st := post(t, s, "/live/projects", map[string]any{"folder": dir}, 200)
			post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": []any{map[string]any{"name": "Web", "command": c.command, "pages": true}}}, 200)
			if c.problem != "" {
				until(t, s, "says what is wrong", func(st State) bool { return strings.Contains(st.Processes[0].Problem, c.problem) })
			} else {
				if c.first != "" {
					until(t, s, "what there is", func(st State) bool { return st.App == "http://localhost:"+c.first })
				}
				until(t, s, "its pages", func(st State) bool { return st.App == "http://localhost:"+c.port })
			}
			s.mu.Lock()
			ids := s.session.procs[0].boxes
			s.mu.Unlock()
			began := time.Now()
			s.Close()
			if took := time.Since(began); took > 11*time.Second { // weft itself is given 12
				t.Errorf("ending took %v", took)
			}
			if len(ids) == 0 {
				t.Fatal("it knows no container")
			}
			for _, id := range ids {
				if got := dockerSays(t, "inspect", "-f", "{{.State.Running}}", id); got != "false" {
					t.Errorf("still running: %s", got)
				}
				if c.compose == "" {
					dockerSays(t, "rm", "-f", id)
				}
			}
		})
	}
}
