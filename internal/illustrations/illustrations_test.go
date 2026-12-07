package illustrations

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// Tiny valid 1x1 transparent PNG.
var tinyPNG = []byte{
	0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
	0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
	0x00, 0x00, 0x00, 0x0a, 'I', 'D', 'A', 'T',
	0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01,
	0x0d, 0x0a, 0x2d, 0xb4,
	0x00, 0x00, 0x00, 0x00, 'I', 'E', 'N', 'D',
	0xae, 0x42, 0x60, 0x82,
}

func TestStoreSaveReloadFilterAndDelete(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	if err := st.Load(); err != nil {
		t.Fatalf("empty Load: %v", err)
	}

	b64 := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	saved, err := st.Save(SaveInput{
		Name:          "Mona Lisa Study",
		Tags:          []string{"Portrait", "Oil", "portrait"},
		Kind:          "paint",
		Width:         1200,
		Height:        1600,
		CompositeData: b64,
		Layers: []SaveLayerInput{
			{ID: "base", Name: "Underpainting", Type: "paint", Visible: true, Opacity: 1, ImageData: b64},
		},
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(saved.Tags) != 2 {
		t.Fatalf("expected deduplicated tags [Portrait Oil], got %+v", saved.Tags)
	}
	if saved.CompositeAsset == "" || len(saved.Layers) != 1 || saved.Layers[0].AssetFile == "" {
		t.Fatalf("expected saved composite & layer assets: %+v", saved)
	}
	if p, ok := st.AssetPath(saved.ID, saved.CompositeAsset); !ok {
		t.Fatalf("AssetPath failed for %s", saved.CompositeAsset)
	} else if _, err := os.Stat(p); err != nil {
		t.Fatalf("Stat composite: %v", err)
	}

	// Reload from disk in a fresh Store instance.
	st2 := NewStore(dir)
	if err := st2.Load(); err != nil {
		t.Fatalf("reload Load: %v", err)
	}
	gotList := st2.List("mona", "oil")
	if len(gotList) != 1 || gotList[0].ID != saved.ID {
		t.Fatalf("List filter mismatch: %+v", gotList)
	}
	gotItem, err := st2.Get(saved.ID)
	if err != nil || len(gotItem.Layers) != 1 {
		t.Fatalf("Get failed: %+v, err=%v", gotItem, err)
	}

	// Reject unsafe SVG & bad traversal paths.
	if _, err := st2.Save(SaveInput{Name: "Bad", Kind: "vector", SVGMarkup: `<svg><script>alert(1)</script></svg>`}); err == nil {
		t.Fatal("expected error for script in SVG")
	}
	if _, ok := st2.AssetPath(saved.ID, "../index.json"); ok {
		t.Fatal("expected AssetPath traversal rejection")
	}

	newName := "Mona Final"
	meta, err := st2.UpdateMeta(saved.ID, &newName, nil)
	if err != nil || !strings.Contains(meta.Name, "Mona Final") {
		t.Fatalf("UpdateMeta failed: %+v, err=%v", meta, err)
	}

	if err := st2.Delete(saved.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(st2.List("", "")) != 0 {
		t.Fatal("expected empty store after Delete")
	}
}
