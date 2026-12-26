package gitcli

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Whatever happens in the repository, looking with the copy says the same as looking without.
func TestOwnIndexSaysTheSame(t *testing.T) {
	d := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", d, "-c", "user.name=a", "-c", "user.email=a@a"}, args...)...)
		_ = c.Run()
	}
	run("init", "-q", "-b", "main")
	r := rand.New(rand.NewSource(5))
	name := func() string { return filepath.Join(d, fmt.Sprintf("d%d/e%d/f%d", r.Intn(3), r.Intn(3), r.Intn(4))) }
	own, err := Open(context.Background(), d, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	own.Own(filepath.Join(t.TempDir(), "look"))
	plain, _ := Open(context.Background(), d, os.Environ())
	differ := 0
	for i := range 600 {
		for range 1 + r.Intn(3) {
			n := name()
			switch r.Intn(10) {
			case 0, 1, 2, 3: // the same size, often in the same second
				_ = os.MkdirAll(filepath.Dir(n), 0o755)
				_ = os.WriteFile(n, []byte{byte('a' + r.Intn(5))}, 0o644)
			case 4:
				_ = os.Remove(n)
			case 5:
				run("add", "-A")
			case 6:
				run("commit", "-qam", "x")
			case 7:
				run("checkout", "-q", "-f", "HEAD~1")
			case 8:
				run("switch", "-q", "main")
			case 9:
				_ = os.WriteFile(filepath.Join(d, ".gitignore"), []byte(fmt.Sprintf("f%d\n", r.Intn(4))), 0o644)
			}
		}
		if i%50 == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		a, e1 := own.Status(context.Background())
		b, e2 := plain.Status(context.Background())
		if fmt.Sprint(a, e1) != fmt.Sprint(b, e2) {
			t.Fatalf("step %d\n%v %v\n%v %v", i, a, e1, b, e2)
		}
		if len(a.Changes)+len(a.Staged) > 0 {
			differ++
		}
	}
	if differ < 100 {
		t.Fatal(differ)
	}
}

// Looks that overlap must not put an old copy back after a new one was made.
func TestOwnIndexWithManyLooks(t *testing.T) {
	d := t.TempDir()
	run := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", d, "-c", "user.name=a", "-c", "user.email=a@a"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	run("init", "-q", "-b", "main")
	for i := range 300 {
		_ = os.WriteFile(filepath.Join(d, fmt.Sprintf("f%d", i)), []byte("a"), 0o644)
	}
	run("add", "-A")
	run("commit", "-qm", "x")
	own, err := Open(t.Context(), d, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	own.Own(filepath.Join(t.TempDir(), "look"))
	plain, _ := Open(t.Context(), d, os.Environ())
	stop := make(chan struct{})
	var all sync.WaitGroup
	for i := range 4 {
		all.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				ctx, cancel := context.WithTimeout(t.Context(), time.Duration(5+20*i)*time.Millisecond) // some are given up
				_, _ = own.Status(ctx)
				cancel()
			}
		})
	}
	for i := range 40 {
		_ = os.WriteFile(filepath.Join(d, fmt.Sprintf("f%d", i)), []byte("bb"), 0o644)
		run("add", fmt.Sprintf("f%d", i))
		if i%5 == 0 {
			a, e1 := own.Status(t.Context())
			b, e2 := plain.Status(t.Context())
			if fmt.Sprint(a, e1) != fmt.Sprint(b, e2) {
				t.Fatalf("step %d\n%v %v\n%v %v", i, a, e1, b, e2)
			}
		}
	}
	close(stop)
	all.Wait()
}
