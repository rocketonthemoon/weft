package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestFuzzUndoSmoke(t *testing.T) {
	baseURL, cleanup, err := startTempServer()
	if err != nil {
		t.Fatalf("startTempServer: %v", err)
	}
	defer cleanup()

	ok, err := runSeed(baseURL, 1, 50, true)
	if err != nil {
		t.Fatalf("runSeed error: %v", err)
	}
	if !ok {
		t.Fatalf("fuzzer invariant check failed")
	}
}

// Several fuzz runs at once on one server, each in a project of its own: every run's invariants hold, so no
// edit, undo or revert of one project leaked into another.
func TestFuzzUndoParallelProjects(t *testing.T) {
	baseURL, cleanup, err := startTempServer()
	if err != nil {
		t.Fatalf("startTempServer: %v", err)
	}
	defer cleanup()

	const runs = 3
	ids := make([]string, runs)
	for i := range ids {
		body := strings.NewReader(fmt.Sprintf(`{"name":"Fuzz %d","open":false}`, i))
		res, err := http.Post(baseURL+"/api/projects", "application/json", body)
		if err != nil {
			t.Fatal(err)
		}
		var ref struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(res.Body).Decode(&ref)
		res.Body.Close()
		if ref.ID == "" {
			t.Fatalf("create project %d: status %d", i, res.StatusCode)
		}
		ids[i] = ref.ID
	}

	type result struct {
		ok  bool
		err error
	}
	results := make(chan result, runs)
	for i, id := range ids {
		go func() {
			ok, err := runSeedIn(baseURL, id, uint64(10+i), 60, true)
			results <- result{ok, err}
		}()
	}
	for range runs {
		r := <-results
		if r.err != nil {
			t.Errorf("run error: %v", r.err)
		} else if !r.ok {
			t.Error("a run's invariants failed")
		}
	}
}
