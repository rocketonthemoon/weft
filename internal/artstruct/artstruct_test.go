package artstruct

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPresetValidationAndDeterminism(t *testing.T) {
	for _, arch := range []string{"editorial-ink", "editorial-color", "spot-vector", "hero-vector"} {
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
		if !strings.Contains(r1.PainterlySVG, "<svg") || strings.Contains(r1.PainterlySVG, "feGaussianBlur") {
			t.Fatalf("vector preset %q compiled SVG should be crisp vector SVG without oil Gaussian blurs", arch)
		}
	}
}

func TestValidationCatchesContrastAndNegativeSpaceViolations(t *testing.T) {
	spec := PresetSpec("editorial-color", "Test Conflict", 600, 800)
	spec.Intent.Constraints.EnforceNegativeSpace = true
	spec.Layout.Actors[0].NegativeSpaceBuffer = 0.08
	// Raise background group contrast above focal actor and place it inside the actor's negativeSpaceBuffer.
	spec.Layout.Groups[0].ContrastBudget = 0.99
	spec.Layout.Groups[0].Z = spec.Layout.Actors[0].Z
	spec.Layout.Groups[0].OccludesAllowed = false
	spec.Layout.Groups[0].Bounds = Bounds{X: 0.30, Y: 0.14, W: 0.25, H: 0.25}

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
	spec := PresetSpec("editorial-color", "Patch Target", 600, 800)

	next, rep, err := ApplyPatch(spec, []PatchOp{
		{Op: "replace", Path: "/light/sources[@id='studio-flat']/azimuthDeg", Value: 145},
		{Op: "replace", Path: "/layout/actors[@id='focal-subject']/contrastBudget", Value: 0.98},
	}, &spec.Rev, true)
	if err != nil {
		t.Fatalf("valid patch failed: %v", err)
	}
	if !rep.Valid || next.Rev != spec.Rev+1 {
		t.Fatalf("unexpected patch result rev=%d valid=%v", next.Rev, rep.Valid)
	}
	if next.Light.Sources[0].AzimuthDeg != 145 || next.Layout.Actors[0].ContrastBudget != 0.98 {
		t.Fatalf("patch values not applied")
	}
	if spec.Light.Sources[0].AzimuthDeg == 145 {
		t.Fatalf("ApplyPatch mutated input spec")
	}

	stale := 1
	if _, _, err := ApplyPatch(next, []PatchOp{{Op: "replace", Path: "/title", Value: "X"}}, &stale, true); err == nil {
		t.Fatalf("expected revision conflict error")
	}

	if bad, _, err := ApplyPatch(next, []PatchOp{
		{Op: "replace", Path: "/layout/actors[@id='focal-subject']/contrastBudget", Value: 0.1},
	}, &next.Rev, true); err == nil || bad != nil {
		t.Fatalf("expected strict contrast hierarchy failure and nil returned spec")
	}
}
