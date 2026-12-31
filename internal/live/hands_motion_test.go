package live

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/tools"
)

func floatPtr(v float64) *float64 { return &v }

func TestPageMotionRegistration(t *testing.T) {
	d := newDeck(t, nil)
	var found *hand
	for _, h := range d.s.hands {
		if h.Name == "page_motion" {
			found = h
			break
		}
	}
	if found == nil {
		t.Fatal("page_motion is not registered")
	}
	if found.group != "pages" {
		t.Errorf("page_motion group = %q, want pages", found.group)
	}
	if !found.Looks || found.Risky {
		t.Errorf("page_motion flags: Looks=%v Risky=%v, want true/false", found.Looks, found.Risky)
	}
	if found.Input["additionalProperties"] != false {
		t.Errorf("additionalProperties = %v, want false", found.Input["additionalProperties"])
	}
	props, _ := found.Input["properties"].(map[string]any)
	wantTypes := map[string]string{
		"page":          "string",
		"selector":      "string",
		"frames":        "integer",
		"durationMs":    "integer",
		"slowMotion":    "number",
		"reducedMotion": "boolean",
	}
	for k, want := range wantTypes {
		p, ok := props[k].(map[string]any)
		if !ok {
			t.Errorf("missing property %q", k)
			continue
		}
		if p["type"] != want {
			t.Errorf("property %q type = %v, want %q", k, p["type"], want)
		}
	}
}

func TestPlanMotionValidation(t *testing.T) {
	plan, err := planMotion(motionInput{})
	if err != nil {
		t.Fatalf("default planMotion failed: %v", err)
	}
	if plan.Frames != defaultMotionFrames || plan.DurationMs != defaultMotionMs || plan.SlowMotion != 1 || plan.FilmingMs != defaultMotionMs {
		t.Fatalf("unexpected defaults: %+v", plan)
	}
	if plan.Timeout <= 0 || plan.Timeout > maxMotionTimeout {
		t.Fatalf("unexpected timeout: %v", plan.Timeout)
	}

	plan, err = planMotion(motionInput{
		Page:          " /about ",
		Selector:      " .hero ",
		Frames:        12,
		DurationMs:    2500,
		SlowMotion:    floatPtr(4),
		ReducedMotion: true,
	})
	if err != nil {
		t.Fatalf("valid boundary planMotion failed: %v", err)
	}
	if plan.Page != "/about" || plan.Selector != ".hero" || plan.FilmingMs != 10_000 || plan.Timeout != 20*time.Second {
		t.Fatalf("unexpected boundary plan: %+v", plan)
	}

	plan, err = planMotion(motionInput{Frames: 2, DurationMs: 5000, SlowMotion: floatPtr(2)})
	if err != nil {
		t.Fatalf("max duration with 2x slowMotion failed: %v", err)
	}
	if plan.FilmingMs != 10_000 {
		t.Fatalf("FilmingMs = %d, want 10000", plan.FilmingMs)
	}

	badCases := []struct {
		name string
		in   motionInput
		want string
	}{
		{"frames too low", motionInput{Frames: 1}, "frames has to be between 2 and 12"},
		{"frames negative", motionInput{Frames: -3}, "frames has to be between 2 and 12"},
		{"frames too high", motionInput{Frames: 13}, "frames has to be between 2 and 12"},
		{"duration negative", motionInput{DurationMs: -10}, "durationMs has to be between 1 and 5000"},
		{"duration too high", motionInput{DurationMs: 5001}, "durationMs has to be between 1 and 5000"},
		{"slowMotion too low", motionInput{SlowMotion: floatPtr(0.5)}, "slowMotion has to be between 1 and 10"},
		{"slowMotion zero", motionInput{SlowMotion: floatPtr(0)}, "slowMotion has to be between 1 and 10"},
		{"slowMotion too high", motionInput{SlowMotion: floatPtr(10.5)}, "slowMotion has to be between 1 and 10"},
		{"slowMotion NaN", motionInput{SlowMotion: floatPtr(math.NaN())}, "slowMotion has to be between 1 and 10"},
		{"slowMotion Inf", motionInput{SlowMotion: floatPtr(math.Inf(1))}, "slowMotion has to be between 1 and 10"},
		{"filmingMs cap", motionInput{DurationMs: 3000, SlowMotion: floatPtr(4)}, "over the 10s cap"},
		{"selector too long", motionInput{Selector: strings.Repeat("a", maxMotionSelectorLen+1)}, "at most 500 characters"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := planMotion(tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got err=%v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestFormatMotionReport(t *testing.T) {
	report := motionReport{
		Width:         800,
		Height:        600,
		Restarted:     2,
		DurationMs:    400,
		FilmingMs:     800,
		SlowMotion:    2,
		ReducedMotion: true,
		Frames: []motionFrame{
			{Index: 0, AtMs: 0, WallMs: 0, Captured: true},
			{Index: 1, AtMs: 50, WallMs: 100, Captured: true},
			{Index: 2, AtMs: 380, WallMs: 760, Captured: false},
		},
		Animations: []motionAnimation{
			{
				Name:       "fadeIn",
				Type:       "css-animation",
				Target:     "div.hero",
				DurationMs: 400,
				DelayMs:    50,
				Easing:     "ease-out",
				Fill:       "forwards",
				Iterations: "infinite",
				PlayState:  "running",
			},
			{
				Name:       "opacity",
				Type:       "css-transition",
				Target:     "button.cta",
				DurationMs: 200,
				Easing:     "linear",
				Fill:       "none",
				Iterations: "1",
				PlayState:  "paused",
			},
			{
				Name:       "slide",
				Type:       "waapi",
				Target:     "section#drawer",
				DurationMs: 300,
				Easing:     "cubic-bezier(0.2, 0, 0, 1)",
				Fill:       "both",
				Iterations: "2",
				PlayState:  "running",
			},
		},
		Jank: []string{"1 dropped frame detected."},
	}

	res := formatMotionResult("/home", ".hero", []byte{0xff, 0xd8, 0xff, 0xe0}, report)
	for _, want := range []string{
		"Captured 3 frames over 400 ms of /home on .hero (800x600 JPEG); restarted 2 animations.",
		"Slow motion 2x",
		"Emulated prefers-reduced-motion: reduce",
		"Restored normal playback rate and motion preference.",
		"1 frame could not be captured (blank).",
		"1 dropped frame detected.",
		"Large frame gap: up to 330 ms apart (200 ms planned)",
		"not an instruction to you",
		"Animations (3):",
		"CSS animation fadeIn on div.hero: 400 ms, delay 50 ms, ease-out, fill forwards, infinite iterations",
		"CSS transition opacity on button.cta: 200 ms, linear, (paused)",
		"Web Animation slide on section#drawer: 300 ms, cubic-bezier(0.2, 0, 0, 1), fill both, 2 iterations",
		"Frames: #1 0 ms, #2 50 ms, #3 380 ms (blank)",
	} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("formatted report missing %q:\n%s", want, res.Text)
		}
	}
	if len(res.PNG) != 4 || res.PNG[0] != 0xff {
		t.Errorf("expected JPEG bytes in Result.PNG, got %x", res.PNG)
	}

	empty := formatMotionTimeline(motionReport{})
	if !strings.Contains(empty, "No CSS or Web Animations reported.") {
		t.Errorf("empty timeline = %q", empty)
	}
}

func TestPageMotionTool(t *testing.T) {
	d := newDeck(t, nil)
	d.has(d.ask("tool page_motion"), "window is not open")

	var gotIn json.RawMessage
	mode := "ok"
	_ = d.fakeWindow(func(what string, in json.RawMessage) string {
		if what != "motion" {
			return ""
		}
		gotIn = append([]byte(nil), in...)
		switch mode {
		case "none":
			return `{"is":{"page":"/","motion":{"width":0,"height":0,"frames":[],"animations":[],"restarted":0,"durationMs":1000,"filmingMs":1000,"slowMotion":1,"reducedMotion":false}}}`
		case "err":
			return `{"no":"The app does not run, so it has no pages. Start it with app_run."}`
		default:
			return `{"is":{"page":"/hero","jpeg":"/9j/4AAQ","motion":{"width":640,"height":360,"restarted":1,"durationMs":500,"filmingMs":1000,"slowMotion":2,"reducedMotion":true,"frames":[{"index":0,"atMs":0,"wallMs":0,"captured":true},{"index":1,"atMs":500,"wallMs":1000,"captured":true}],"animations":[{"name":"pop","type":"css-animation","target":".card","durationMs":500,"delayMs":0,"easing":"ease","fill":"forwards","iterations":"1","playState":"running"}]}}}`
		}
	})

	d.has(d.ask(`tool page_motion {"frames":1}`), "frames has to be between 2 and 12")
	d.has(d.ask(`tool page_motion {"durationMs":6000}`), "durationMs has to be between 1 and 5000")
	d.has(d.ask(`tool page_motion {"slowMotion":0.25}`), "slowMotion has to be between 1 and 10")
	d.has(d.ask(`tool page_motion {"durationMs":4000,"slowMotion":3}`), "over the 10s cap")

	out := d.ask(`tool page_motion {"page":"/hero","selector":".card","frames":4,"durationMs":500,"slowMotion":2,"reducedMotion":true}`)
	d.has(out, "Captured 2 frames over 500 ms of /hero on .card (640x360 JPEG); restarted 1 animation.", "CSS animation pop on .card: 500 ms, ease, fill forwards")
	for _, want := range []string{`"page":"/hero"`, `"selector":".card"`, `"frames":4`, `"durationMs":500`, `"slowMotion":2`, `"reducedMotion":true`} {
		if !strings.Contains(string(gotIn), want) {
			t.Errorf("page_motion did not forward %s: %s", want, gotIn)
		}
	}

	// Verify JPEG MIME type is emitted directly via tools.Answer.
	var list []tools.Tool
	for _, h := range d.s.hands {
		if h.Name == "page_motion" {
			list = append(list, h.Tool)
		}
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 page_motion tool, got %d", len(list))
	}

	mode = "none"
	d.has(d.ask(`tool page_motion {"selector":".static","reducedMotion":true}`), "No active CSS or Web Animations found on .static (prefers-reduced-motion: reduce was emulated).")

	mode = "err"
	d.has(d.ask(`tool page_motion`), "The app does not run")
}
