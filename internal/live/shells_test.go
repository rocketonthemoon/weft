package live

import (
	"runtime"
	"testing"
	"time"
)

func TestOwnTerminals(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	st := post(t, s, "/live/projects", map[string]string{"folder": t.TempDir()}, 200)
	mine := map[string]int64{"project": st.Project.ID}
	post(t, s, "/live/shells", map[string]int64{"project": st.Project.ID + 1}, 409)
	post(t, s, "/live/shells", mine, 200)
	st = post(t, s, "/live/shells", mine, 200)
	if st.Approved || len(st.Processes) != 2 || !st.Processes[0].Own || st.Processes[0].Name == st.Processes[1].Name {
		t.Fatalf("two terminals = %+v", st.Processes)
	}
	time.Sleep(300 * time.Millisecond) // the shell takes signals its own way once it is up
	from := time.Now()
	st = post(t, s, "/live/shells/close", map[string]string{"id": st.Processes[0].ID}, 200)
	if len(st.Processes) != 1 {
		t.Fatalf("after closing one = %+v", st.Processes)
	}
	if took := time.Since(from); runtime.GOOS != "windows" && took > 2*time.Second {
		t.Errorf("a shell that waits for input took %v to close", took)
	}
}
