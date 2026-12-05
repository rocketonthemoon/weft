package checkpoint

import (
	"path/filepath"
	"testing"

	"github.com/rocketonthemoon/weft/internal/types"
)

// An immutable snapshot reuses the blobs of the layers it shares with the previous commit, and a layer that
// changed (a new pointer) is encoded afresh; a snapshot that isn't immutable never reuses anything.
func TestCommitReusesUnchangedLayerBlobs(t *testing.T) {
	tmp := t.TempDir()
	repo := NewRepo(filepath.Join(tmp, "p.git"), filepath.Join(tmp, "p.remote.json"))
	root := &types.Layer{ID: "root", Tag: "div", Name: "Page", Children: []string{"a", "b"}}
	a := &types.Layer{ID: "a", Tag: "div", Name: "A"}
	b := &types.Layer{ID: "b", Tag: "div", Name: "B"}
	snap := func(immutable bool, nodes ...*types.Layer) Snapshot {
		s := DocToSnapshot(&types.Doc{ID: "p", Name: "P", RootID: "root", Pages: []string{"root"}, Nodes: map[string]*types.Layer{}})
		for _, n := range nodes {
			s.Nodes[n.ID] = n
		}
		s.Immutable = immutable
		return s
	}
	commit := func(name string, s Snapshot) Snapshot {
		t.Helper()
		oid, err := repo.Commit(types.Checkpoint{ID: name, Name: name, At: "2026-01-01T00:00:00Z"}, s)
		if err != nil {
			t.Fatal(err)
		}
		got, err := repo.Read(oid)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	commit("one", snap(true, root, a, b))
	if len(repo.layerOIDs) != 3 {
		t.Fatalf("remembered %d layers, want 3", len(repo.layerOIDs))
	}

	// b changes: the published snapshot gets a new pointer for it; root and a are shared.
	b2 := &types.Layer{ID: "b", Tag: "div", Name: "B2"}
	got := commit("two", snap(true, root, a, b2))
	if got.Nodes["b"].Name != "B2" || got.Nodes["a"].Name != "A" {
		t.Fatalf("second commit read back a=%q b=%q", got.Nodes["a"].Name, got.Nodes["b"].Name)
	}
	if _, ok := repo.layerOIDs[b]; ok {
		t.Error("a layer that is no longer in the document is still remembered")
	}

	// A mutable snapshot (a deep copy, or a caller's own document) must not use or leave remembered blobs.
	a.Name = "changed in place"
	got = commit("three", snap(false, root, a, b2))
	if got.Nodes["a"].Name != "changed in place" {
		t.Errorf("a mutable snapshot reused a's old blob: %q", got.Nodes["a"].Name)
	}
	if repo.layerOIDs != nil {
		t.Error("a mutable snapshot left remembered blobs behind")
	}
}
