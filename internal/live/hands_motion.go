package live

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/tools"
)

const (
	minMotionFrames      = 2
	defaultMotionFrames  = 6
	maxMotionFrames      = 12
	defaultMotionMs      = 1000
	maxMotionMs          = 5000
	maxSlowMotion        = 10.0
	maxFilmingMs         = 10_000
	maxMotionSelectorLen = 500
	maxMotionTimeout     = 25 * time.Second
	motionTimeoutBuffer  = 10 * time.Second
)

type motionInput struct {
	Page          string   `json:"page,omitempty"`
	Selector      string   `json:"selector,omitempty"`
	Frames        int      `json:"frames,omitempty"`
	DurationMs    int      `json:"durationMs,omitempty"`
	SlowMotion    *float64 `json:"slowMotion,omitempty"`
	ReducedMotion bool     `json:"reducedMotion,omitempty"`
}

type motionPlan struct {
	Page          string
	Selector      string
	Frames        int
	DurationMs    int
	SlowMotion    float64
	ReducedMotion bool
	FilmingMs     int
	Timeout       time.Duration
}

type motionFrame struct {
	Index    int     `json:"index"`
	AtMs     float64 `json:"atMs"`
	WallMs   float64 `json:"wallMs"`
	Captured bool    `json:"captured"`
}

type motionAnimation struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Target     string  `json:"target"`
	DurationMs float64 `json:"durationMs"`
	DelayMs    float64 `json:"delayMs"`
	Easing     string  `json:"easing"`
	Fill       string  `json:"fill"`
	Iterations string  `json:"iterations"`
	PlayState  string  `json:"playState"`
}

type motionReport struct {
	Width         int               `json:"width"`
	Height        int               `json:"height"`
	Frames        []motionFrame     `json:"frames"`
	Animations    []motionAnimation `json:"animations"`
	Restarted     int               `json:"restarted"`
	DurationMs    int               `json:"durationMs"`
	FilmingMs     int               `json:"filmingMs"`
	SlowMotion    float64           `json:"slowMotion"`
	ReducedMotion bool              `json:"reducedMotion"`
	Jank          []string          `json:"jank,omitempty"`
}

type motionRequest struct {
	Page          string  `json:"page,omitempty"`
	Selector      string  `json:"selector,omitempty"`
	Frames        int     `json:"frames"`
	DurationMs    int     `json:"durationMs"`
	SlowMotion    float64 `json:"slowMotion"`
	ReducedMotion bool    `json:"reducedMotion,omitempty"`
}

func planMotion(in motionInput) (motionPlan, error) {
	frames := in.Frames
	if frames == 0 {
		frames = defaultMotionFrames
	}
	if frames < minMotionFrames || frames > maxMotionFrames {
		return motionPlan{}, tools.Mistake(fmt.Sprintf("frames has to be between %d and %d.", minMotionFrames, maxMotionFrames))
	}

	durationMs := in.DurationMs
	if durationMs == 0 {
		durationMs = defaultMotionMs
	}
	if durationMs < 1 || durationMs > maxMotionMs {
		return motionPlan{}, tools.Mistake(fmt.Sprintf("durationMs has to be between 1 and %d.", maxMotionMs))
	}

	slow := 1.0
	if in.SlowMotion != nil {
		slow = *in.SlowMotion
		if math.IsNaN(slow) || math.IsInf(slow, 0) || slow < 1 || slow > maxSlowMotion {
			return motionPlan{}, tools.Mistake(fmt.Sprintf("slowMotion has to be between 1 and %g.", maxSlowMotion))
		}
	}

	sel := strings.TrimSpace(in.Selector)
	if utf8.RuneCountInString(sel) > maxMotionSelectorLen {
		return motionPlan{}, tools.Mistake(fmt.Sprintf("selector must be at most %d characters.", maxMotionSelectorLen))
	}

	filmingMs := int(math.Round(float64(durationMs) * slow))
	if filmingMs > maxFilmingMs {
		return motionPlan{}, tools.Mistake(fmt.Sprintf("durationMs (%d) × slowMotion (%g) takes %.1fs, over the %ds cap.", durationMs, slow, float64(filmingMs)/1000, maxFilmingMs/1000))
	}

	timeout := min(time.Duration(filmingMs)*time.Millisecond+motionTimeoutBuffer, maxMotionTimeout)

	return motionPlan{
		Page:          strings.TrimSpace(in.Page),
		Selector:      sel,
		Frames:        frames,
		DurationMs:    durationMs,
		SlowMotion:    slow,
		ReducedMotion: in.ReducedMotion,
		FilmingMs:     filmingMs,
		Timeout:       timeout,
	}, nil
}

func formatMotionSummary(page string, selector string, r motionReport) string {
	var lines []string
	scope := ""
	if selector != "" {
		scope = fmt.Sprintf(" on %s", oneLine(selector))
	}
	where := ""
	if page != "" {
		where = " of " + oneLine(page)
	}
	dims := ""
	if r.Width > 0 && r.Height > 0 {
		dims = fmt.Sprintf(" (%dx%d JPEG)", r.Width, r.Height)
	}
	lines = append(lines, fmt.Sprintf("Captured %d frames over %d ms%s%s%s; restarted %d animation%s.",
		len(r.Frames), r.DurationMs, where, scope, dims, r.Restarted, plural(r.Restarted)))

	slow := r.SlowMotion
	if slow == 0 {
		slow = 1
	}
	if slow != 1 {
		lines = append(lines, fmt.Sprintf("Slow motion %gx: CSS/WAAPI ran at 1/%gx speed (wall time %d ms); timestamps are animation time.", slow, slow, r.FilmingMs))
	}
	if r.ReducedMotion {
		lines = append(lines, "Emulated prefers-reduced-motion: reduce during capture.")
	}
	if slow != 1 || r.ReducedMotion {
		lines = append(lines, "Restored normal playback rate and motion preference.")
	}

	missed := 0
	for _, f := range r.Frames {
		if !f.Captured {
			missed++
		}
	}
	if missed > 0 {
		lines = append(lines, fmt.Sprintf("%d frame%s could not be captured (blank).", missed, plural(missed)))
	}
	for _, hint := range motionJankHints(r) {
		lines = append(lines, hint)
	}
	return strings.Join(lines, "\n")
}

func motionJankHints(r motionReport) []string {
	hints := make([]string, 0, len(r.Jank)+1)
	seen := make(map[string]bool, len(r.Jank)+1)
	addHint := func(h string) {
		h = strings.TrimSpace(h)
		if h != "" && !seen[h] {
			seen[h] = true
			hints = append(hints, h)
		}
	}
	for _, h := range r.Jank {
		addHint(h)
	}
	if len(r.Frames) >= 2 && r.DurationMs > 0 {
		planned := float64(r.DurationMs) / float64(len(r.Frames)-1)
		widest := 0.0
		for i := 1; i < len(r.Frames); i++ {
			if gap := r.Frames[i].AtMs - r.Frames[i-1].AtMs; gap > widest {
				widest = gap
			}
		}
		if widest > planned*1.5+10 {
			addHint(fmt.Sprintf("Large frame gap: up to %.0f ms apart (%.0f ms planned); try slowMotion to sample more finely.", widest, planned))
		}
	}
	return hints
}

func motionKindLabel(kind string) string {
	switch kind {
	case "css-animation":
		return "CSS animation"
	case "css-transition":
		return "CSS transition"
	case "waapi":
		return "Web Animation"
	default:
		if kind == "" {
			return "Animation"
		}
		return oneLine(kind)
	}
}

func formatMotionTimeline(r motionReport) string {
	var lines []string
	if len(r.Animations) == 0 {
		lines = append(lines, "No CSS or Web Animations reported.")
	} else {
		lines = append(lines, fmt.Sprintf("Animations (%d):", len(r.Animations)))
		limit := min(len(r.Animations), 60)
		for _, a := range r.Animations[:limit] {
			name := ""
			if strings.TrimSpace(a.Name) != "" {
				name = " " + oneLine(a.Name)
			}
			target := ""
			if strings.TrimSpace(a.Target) != "" {
				target = " on " + oneLine(a.Target)
			}
			var parts []string
			parts = append(parts, fmt.Sprintf("%.0f ms", a.DurationMs))
			if a.DelayMs != 0 {
				parts = append(parts, fmt.Sprintf("delay %.0f ms", a.DelayMs))
			}
			if a.Easing != "" {
				parts = append(parts, oneLine(a.Easing))
			}
			if a.Fill != "" && a.Fill != "none" {
				parts = append(parts, "fill "+oneLine(a.Fill))
			}
			if a.Iterations != "" && a.Iterations != "1" {
				parts = append(parts, oneLine(a.Iterations)+" iterations")
			}
			if a.PlayState != "" && a.PlayState != "running" {
				parts = append(parts, "("+oneLine(a.PlayState)+")")
			}
			lines = append(lines, fmt.Sprintf("- %s%s%s: %s", motionKindLabel(a.Type), name, target, strings.Join(parts, ", ")))
		}
		if len(r.Animations) > limit {
			lines = append(lines, fmt.Sprintf("… %d more", len(r.Animations)-limit))
		}
	}
	if len(r.Frames) > 0 {
		ts := make([]string, 0, len(r.Frames))
		for _, f := range r.Frames {
			label := fmt.Sprintf("#%d %.0f ms", f.Index+1, f.AtMs)
			if !f.Captured {
				label += " (blank)"
			}
			ts = append(ts, label)
		}
		lines = append(lines, "Frames: "+strings.Join(ts, ", "))
	}
	return strings.Join(lines, "\n")
}

func formatMotionResult(page, selector string, jpeg []byte, r motionReport) tools.Result {
	summary := formatMotionSummary(page, selector, r)
	timeline := formatMotionTimeline(r)
	text := summary
	if timeline != "" {
		text = strings.TrimSpace(summary + "\n" + quoted("motion timeline from "+oneLine(page), timeline))
	}
	return tools.Result{Text: text, PNG: jpeg}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (s *Server) motionTools() {
	add(s, "page_motion", "Capture page motion", looks, "Motion sheet & CSS/WAAPI timeline (frames 2-12, <=5000ms, slow 1-10x).", nil,
		func(ctx context.Context, u use, in motionInput) (tools.Result, error) {
			plan, err := planMotion(in)
			if err != nil {
				return tools.Result{}, err
			}
			mctx, cancel := context.WithTimeout(ctx, plan.Timeout)
			defer cancel()
			req := motionRequest{
				Page:          plan.Page,
				Selector:      plan.Selector,
				Frames:        plan.Frames,
				DurationMs:    plan.DurationMs,
				SlowMotion:    plan.SlowMotion,
				ReducedMotion: plan.ReducedMotion,
			}
			var got seen
			if err := s.inWindow(mctx, u, "motion", req, &got); err != nil {
				if errors.Is(err, context.DeadlineExceeded) {
					return tools.Result{}, tools.Mistake("Motion capture timed out.")
				}
				return tools.Result{}, err
			}
			if got.Motion != nil {
				if len(got.Motion.Animations) == 0 && got.Motion.Restarted == 0 {
					why := "No active CSS or Web Animations found"
					if plan.Selector != "" {
						why += " on " + oneLine(plan.Selector)
					}
					if plan.ReducedMotion {
						why += " (prefers-reduced-motion: reduce was emulated)"
					}
					return tools.Result{}, tools.Mistake(why + ".")
				}
				img := got.JPEG
				if len(img) == 0 {
					img = got.PNG
				}
				return formatMotionResult(got.Page, plan.Selector, img, *got.Motion), nil
			}
			img := got.PNG
			if len(img) == 0 && len(got.JPEG) > 0 {
				img = got.JPEG
			}
			out := tools.Result{Text: got.Text, PNG: img, PNGs: got.PNGs}
			if got.Says != "" {
				out.Text = strings.TrimSpace(out.Text + "\n" + quoted("from the page "+got.Page, got.Says))
			}
			return out, nil
		})
}
