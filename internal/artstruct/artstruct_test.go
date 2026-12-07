package artstruct

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPresetValidationAndDeterminism(t *testing.T) {
	for _, arch := range []string{"mona-lisa", "narrative", "spot"} {
		spec := PresetSpec(arch, "", 0, 0)
		rep := Validate(spec)
		if !rep.Valid {
			t.Fatalf("preset %q failed validation: %+v", arch, rep.Errors)
		}
		r1 := CompileAll(spec)
		r2 := CompileAll(spec)
		if r1.StructureSVG != r2.StructureSVG || r1.ValueSVG != r2.ValueSVG || r1.PainterlySVG != r2.PainterlySVG {
			t.Fatalf("preset %q SVG compilation is not deterministic", arch)
		}
		b1, _ := json.Marshal(r1.BrushPlan)
		b2, _ := json.Marshal(r2.BrushPlan)
		if !bytes.Equal(b1, b2) {
			t.Fatalf("preset %q BrushPlan compilation is not deterministic", arch)
		}
		if !strings.Contains(r1.PainterlySVG, "<defs>") || !strings.Contains(r1.PainterlySVG, "feGaussianBlur") {
			t.Fatalf("preset %q PainterlySVG missing <defs>/<feGaussianBlur>", arch)
		}
		if len(r1.BrushPlan) == 0 {
			t.Fatalf("preset %q produced empty BrushPlan", arch)
		}
	}
}

func TestValidationCatchesContrastAndNegativeSpaceViolations(t *testing.T) {
	spec := PresetSpec("mona-lisa", "Test Conflict", 800, 1000)
	// Raise background hill contrast above focal sitter and move a group right into sitter's negativeSpaceBuffer.
	spec.Layout.Groups[0].ContrastBudget = 0.99
	spec.Layout.Groups[0].Z = spec.Layout.Actors[0].Z
	spec.Layout.Groups[0].Bounds = Bounds{X: 0.30, Y: 0.14, W: 0.20, H: 0.25}

	rep := Validate(spec)
	if rep.Valid {
		t.Fatalf("expected strict validation errors, got valid")
	}
	var codes []string
	for _, d := range rep.Errors {
		codes = append(codes, d.Code)
	}
	joined := strings.Join(codes, ",")
	if !strings.Contains(joined, "contrast_hierarchy_violation") {
		t.Fatalf("missing contrast_hierarchy_violation in %s", joined)
	}
	if !strings.Contains(joined, "negative_space_violation") {
		t.Fatalf("missing negative_space_violation in %s", joined)
	}
}

func TestIDAddressedPatchingAndAtomicRollback(t *testing.T) {
	spec := PresetSpec("mona-lisa", "Patch Target", 1200, 1600)

	// 1. ID-addressed valid patch shifts key light azimuth and sitter contrast.
	next, rep, err := ApplyPatch(spec, []PatchOp{
		{Op: "replace", Path: "/light/sources[@id='key-northern']/azimuthDeg", Value: 145},
		{Op: "replace", Path: "/layout/actors[@id='sitter']/contrastBudget", Value: 0.97},
	}, &spec.Rev, true)
	if err != nil {
		t.Fatalf("valid patch failed: %v", err)
	}
	if !rep.Valid || next.Rev != spec.Rev+1 {
		t.Fatalf("unexpected patch result rev=%d valid=%v", next.Rev, rep.Valid)
	}
	if next.Light.Sources[0].AzimuthDeg != 145 || next.Layout.Actors[0].ContrastBudget != 0.97 {
		t.Fatalf("patch values not applied")
	}
	// Original spec remains untouched.
	if spec.Light.Sources[0].AzimuthDeg == 145 {
		t.Fatalf("ApplyPatch mutated input spec")
	}

	// 2. Stale baseRev rejects cleanly.
	stale := 1
	if _, _, err := ApplyPatch(next, []PatchOp{{Op: "replace", Path: "/title", Value: "X"}}, &stale, true); err == nil {
		t.Fatalf("expected revision conflict error")
	}

	// 3. Invalid patch rolls back cleanly when strict=true.
	if bad, _, err := ApplyPatch(next, []PatchOp{
		{Op: "replace", Path: "/layout/actors[@id='sitter']/contrastBudget", Value: 0.1},
	}, &next.Rev, true); err == nil || bad != nil {
		t.Fatalf("expected strict contrast hierarchy failure and nil returned spec")
	}
}
