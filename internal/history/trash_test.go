package history

import (
	"os"
	"slices"
	"testing"
)

func TestForgetSingleAndMultiFileOp(t *testing.T) {
	d := open(t)
	d.put("live.txt", "live-v1")
	d.save("live.txt", "live-v2")
	d.put("one.txt", "unique-one")
	d.put("two.txt", "unique-two")
	d.put("old.txt", "unique-one-old")
	d.save("one.txt", "unique-one") // ensure history entry exists

	oneSum := SumOf([]byte("unique-one"))
	twoSum := SumOf([]byte("unique-two"))

	// Delete one.txt and two.txt together in a single multi-file op.
	_, err := d.b.Do(t.Context(), "delete", "", []Edit{
		{Path: "one.txt", Was: Any, To: ""},
		{Path: "two.txt", Was: Any, To: ""},
	}, nil)
	d.ok(err)

	// Forget one.txt: removes it from Gone, deletes its unreferenced blob, keeps two.txt and live.txt intact.
	ok, err := d.b.Forget(t.Context(), "one.txt")
	d.ok(err)
	if !ok {
		t.Fatal("expected Forget(one.txt) to return true")
	}
	if d.b.has(oneSum) {
		t.Fatal("expected unreferenced blob for one.txt to be deleted")
	}
	if !d.b.has(twoSum) {
		t.Fatal("expected blob for two.txt to stay kept")
	}
	gone, err := d.b.Gone(t.Context())
	d.ok(err)
	if len(gone) != 1 || gone[0].Path != "two.txt" {
		t.Fatalf("Gone = %+v, want only two.txt", gone)
	}
	if versions, err := d.b.Versions(t.Context(), "one.txt"); err != nil || len(versions) != 0 {
		t.Fatalf("Versions(one.txt) = %+v, %v; want empty", versions, err)
	}
	// Live file history is untouched and restorable.
	same(t, d.texts("live.txt"), "live-v2", "live-v1")

	// Forgetting one.txt a second time returns (false, nil).
	ok, err = d.b.Forget(t.Context(), "one.txt")
	d.ok(err)
	if ok {
		t.Fatal("expected second Forget(one.txt) to return false")
	}
	// two.txt can still be brought back.
	d.ok(d.b.Bring(t.Context(), "two.txt", twoSum))
	d.is("two.txt", "unique-two")
}

func TestForgetSharedBlobRefcountSafety(t *testing.T) {
	d := open(t)
	const shared = "shared-content-bytes"
	sharedSum := SumOf([]byte(shared))

	// Live file had shared bytes in an earlier version, now holds something else.
	d.put("live.txt", shared)
	d.save("live.txt", "live-current")

	// Two trashed files also held the exact same shared bytes.
	d.put("trash1.txt", shared)
	_, err := d.b.Do(t.Context(), "delete", "", []Edit{{Path: "trash1.txt", Was: Any, To: ""}}, nil)
	d.ok(err)
	d.put("trash2.txt", shared)
	_, err = d.b.Do(t.Context(), "delete", "", []Edit{{Path: "trash2.txt", Was: Any, To: ""}}, nil)
	d.ok(err)

	// Forget trash1.txt: shared blob MUST remain readable for trash2.txt and live.txt.
	ok, err := d.b.Forget(t.Context(), "trash1.txt")
	d.ok(err)
	if !ok {
		t.Fatal("expected Forget(trash1.txt) to return true")
	}
	if !d.b.has(sharedSum) {
		t.Fatal("shared blob was deleted while still referenced by trash2.txt and live.txt")
	}

	// EmptyTrash removes trash2.txt, yet shared blob MUST STILL remain readable for live.txt's earlier version.
	n, err := d.b.EmptyTrash(t.Context())
	d.ok(err)
	if n != 1 {
		t.Fatalf("EmptyTrash removed %d, want 1", n)
	}
	if !d.b.has(sharedSum) {
		t.Fatal("shared blob was deleted while still referenced by live.txt earlier version")
	}
	d.ok(d.b.Bring(t.Context(), "live.txt", sharedSum))
	d.is("live.txt", shared)
}

func TestForgetSharedBetweenTrashedFilesOnly(t *testing.T) {
	d := open(t)
	const shared = "only-in-trash"
	sharedSum := SumOf([]byte(shared))

	d.put("t1.txt", shared)
	d.put("t2.txt", shared)
	_, err := d.b.Do(t.Context(), "delete", "", []Edit{
		{Path: "t1.txt", Was: Any, To: ""},
		{Path: "t2.txt", Was: Any, To: ""},
	}, nil)
	d.ok(err)

	ok, err := d.b.Forget(t.Context(), "t1.txt")
	d.ok(err)
	if !ok {
		t.Fatal("expected Forget(t1.txt) to return true")
	}
	if !d.b.has(sharedSum) {
		t.Fatal("shared blob was deleted while still referenced by t2.txt")
	}

	ok, err = d.b.Forget(t.Context(), "t2.txt")
	d.ok(err)
	if !ok {
		t.Fatal("expected Forget(t2.txt) to return true")
	}
	if d.b.has(sharedSum) {
		t.Fatal("shared blob should be deleted once no op references it")
	}
}

func TestEmptyTrashPreservesLiveHistory(t *testing.T) {
	d := open(t)
	d.put("live.txt", "v1")
	d.save("live.txt", "v2")
	d.save("live.txt", "v3")

	for _, name := range []string{"a.txt", "b.txt", "sub/c.txt"} {
		d.put(name, "trash-"+name)
		_, err := d.b.Do(t.Context(), "delete", "", []Edit{{Path: name, Was: Any, To: ""}}, nil)
		d.ok(err)
	}

	n, err := d.b.EmptyTrash(t.Context())
	d.ok(err)
	if n != 3 {
		t.Fatalf("EmptyTrash removed %d, want 3", n)
	}
	if gone, err := d.b.Gone(t.Context()); err != nil || len(gone) != 0 {
		t.Fatalf("Gone = %+v, %v; want empty", gone, err)
	}
	for _, name := range []string{"a.txt", "b.txt", "sub/c.txt"} {
		if d.b.has(SumOf([]byte("trash-" + name))) {
			t.Errorf("unreferenced blob for %s was not deleted", name)
		}
	}
	same(t, d.texts("live.txt"), "v3", "v2", "v1")
	d.ok(d.b.Bring(t.Context(), "live.txt", SumOf([]byte("v1"))))
	d.is("live.txt", "v1")

	// EmptyTrash on an already-empty Trash returns (0, nil).
	n, err = d.b.EmptyTrash(t.Context())
	d.ok(err)
	if n != 0 {
		t.Fatalf("second EmptyTrash removed %d, want 0", n)
	}
}

func TestForgetLiveAndRecreatedFiles(t *testing.T) {
	d := open(t)
	// Live file with history.
	d.put("live.txt", "old")
	d.save("live.txt", "new")
	ok, err := d.b.Forget(t.Context(), "live.txt")
	d.ok(err)
	if ok {
		t.Fatal("Forget must not remove a live file")
	}
	same(t, d.texts("live.txt"), "new", "old")

	// File deleted in weft, then recreated outside weft on disk.
	d.put("back.txt", "before-delete")
	_, err = d.b.Do(t.Context(), "delete", "", []Edit{{Path: "back.txt", Was: Any, To: ""}}, nil)
	d.ok(err)
	d.put("back.txt", "recreated-outside")
	ok, err = d.b.Forget(t.Context(), "back.txt")
	d.ok(err)
	if ok {
		t.Fatal("Forget must not remove a path that exists on disk")
	}
	if !d.b.has(SumOf([]byte("before-delete"))) {
		t.Fatal("history blob of recreated file must be preserved")
	}
	if list := d.texts("back.txt"); !slices.Contains(list, "before-delete") {
		t.Fatalf("expected before-delete in history of back.txt, got %q", list)
	}

	// Renamed file is not in Gone, so Forget must return (false, nil).
	d.put("from.txt", "moved")
	_, err = d.b.Do(t.Context(), "rename", "", []Edit{
		{Path: "to.txt", To: d.kept("moved")},
		{Path: "from.txt", Was: Any, To: ""},
	}, nil)
	d.ok(err)
	ok, err = d.b.Forget(t.Context(), "from.txt")
	d.ok(err)
	if ok {
		t.Fatal("Forget must not remove a renamed-away file")
	}

	// Path now occupied by a directory is not in Gone.
	d.put("dirfile", "was-a-file")
	_, err = d.b.Do(t.Context(), "delete", "", []Edit{{Path: "dirfile", Was: Any, To: ""}}, nil)
	d.ok(err)
	d.ok(os.Mkdir(d.dir+"/dirfile", 0o755))
	ok, err = d.b.Forget(t.Context(), "dirfile")
	d.ok(err)
	if ok {
		t.Fatal("Forget must not remove a path occupied by a directory")
	}
}
