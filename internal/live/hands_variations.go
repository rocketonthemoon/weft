package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/rocketonthemoon/weft/internal/tools"
)

const (
	// maxVariants is the maximum number of agent-authored variants per set (excluding "original").
	maxVariants = 15
	// originalVariant is prepended to every set so the user can always compare against the starting code.
	originalVariant = "original"
	// maxVariationTitle caps set titles and variant labels shown in the UI bar.
	maxVariationTitle = 60
)

// variationID restricts set and variant IDs so they are safe in localStorage keys and CSS attribute selectors.
var variationID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// variation is one version in a set, stored as JSON in variation_sets.variants.
type variation struct {
	ID   string `json:"id" about:"id"`
	Name string `json:"name" about:"label"`
}

// variationSetView is the JSON shape sent to the UI and returned by /live/variations*.
type variationSetView struct {
	ID       string      `json:"id"`
	Thread   string      `json:"thread"`
	Title    string      `json:"title"`
	Variants []variation `json:"variants"`
	Active   string      `json:"active"`
	Updated  int64       `json:"updated"`
}

// variationEvent is broadcast over the websocket when a project's variation sets change.
type variationEvent struct {
	Thread  string             `json:"thread,omitempty"`
	Set     string             `json:"set,omitempty"`
	Variant *string            `json:"variant,omitempty"` // non-nil when preview should switch; empty string clears localStorage
	Sets    []variationSetView `json:"sets"`
}

func (s *Server) variationTools() {
	type input struct {
		Action   string      `json:"action" one:"set|select|list|clear" about:"op"`
		Set      string      `json:"set,omitempty" about:"id"`
		Title    string      `json:"title,omitempty" about:"title"`
		Variants []variation `json:"variants,omitempty" about:"1-15"`
		Show     string      `json:"show,omitempty" about:"id"`
	}
	add(s, "page_variations", "Manage variations", usual, "UI variations (max 15 + original). The answer to set says how the app switches.",
		func(_ context.Context, _ use, in input) (words, error) {
			switch in.Action {
			case "set":
				return words{text: "Show variations for " + oneLine(in.Set)}, nil
			case "select":
				return words{text: fmt.Sprintf("Switch %s variation to %s", oneLine(in.Set), oneLine(in.Show))}, nil
			case "clear":
				if in.Set != "" {
					return words{text: "Clear variations for " + oneLine(in.Set)}, nil
				}
				return words{text: "Clear variations"}, nil
			default:
				return words{text: "List variations"}, nil
			}
		},
		func(ctx context.Context, u use, in input) (tools.Result, error) {
			thread, _ := u.Thread()
			project := u.ss.project.ID
			switch in.Action {
			case "set":
				view, err := s.saveVariationSet(ctx, project, thread, in.Set, in.Title, in.Variants, in.Show)
				if err != nil {
					return tools.Result{}, err
				}
				s.broadcastVariations(ctx, project, thread, view.ID, &view.Active)
				return tools.Result{Text: formatVariationSet(view) + "\n" + variationContract(view.ID)}, nil
			case "select":
				view, err := s.selectVariation(ctx, project, thread, in.Set, in.Show)
				if err != nil {
					return tools.Result{}, err
				}
				s.broadcastVariations(ctx, project, thread, view.ID, &view.Active)
				return tools.Result{Text: formatVariationSet(view)}, nil
			case "list":
				sets, err := s.listVariations(ctx, project, thread)
				if err != nil {
					return tools.Result{}, err
				}
				b, err := json.Marshal(sets)
				return tools.Result{Text: string(b)}, err
			case "clear":
				setID := strings.TrimSpace(in.Set)
				if setID != "" && !variationID.MatchString(setID) {
					return tools.Result{}, tools.Mistake("Invalid set id. Use lowercase letters, digits, and hyphens (1-40 chars).")
				}
				n, err := s.cfg.Store.RemoveVariationSets(ctx, project, thread, setID)
				if err != nil {
					return tools.Result{}, err
				}
				empty := ""
				var cleared *string
				if setID != "" {
					cleared = &empty
				}
				s.broadcastVariations(ctx, project, thread, setID, cleared)
				if setID != "" {
					if n == 0 {
						return tools.Result{Text: fmt.Sprintf("No variation set %q found for this thread.", setID)}, nil
					}
					return tools.Result{Text: fmt.Sprintf("Cleared variation set %q.", setID)}, nil
				}
				return tools.Result{Text: fmt.Sprintf("Cleared %d variation set(s).", n)}, nil
			default:
				return tools.Result{}, tools.Mistake("action must be set, select, list, or clear.")
			}
		})
}

func (s *Server) variationRoutes() {
	open := func(r *http.Request) (*session, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.session == nil || strconv.FormatInt(s.session.project.ID, 10) != r.URL.Query().Get("project") {
			return nil, httpError{http.StatusConflict, "Another project is open now."}
		}
		return s.session, nil
	}
	s.handle("GET /live/variations", func(r *http.Request) (any, error) {
		ss, err := open(r)
		if err != nil {
			return nil, err
		}
		return s.listVariations(r.Context(), ss.project.ID, r.URL.Query().Get("thread"))
	})
	s.handle("POST /live/variations/select", func(r *http.Request) (any, error) {
		var in struct {
			Thread  string `json:"thread"`
			Set     string `json:"set"`
			Variant string `json:"variant"`
		}
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		ss, err := open(r)
		if err != nil {
			return nil, err
		}
		view, err := s.selectVariation(r.Context(), ss.project.ID, in.Thread, in.Set, in.Variant)
		if err != nil {
			return nil, httpError{http.StatusBadRequest, err.Error()}
		}
		s.broadcastVariations(r.Context(), ss.project.ID, in.Thread, view.ID, &view.Active)
		return view, nil
	})
	s.handle("POST /live/variations/clear", func(r *http.Request) (any, error) {
		var in struct {
			Thread string `json:"thread"`
			Set    string `json:"set"`
			Keep   bool   `json:"keep"`
		}
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		ss, err := open(r)
		if err != nil {
			return nil, err
		}
		setID := strings.TrimSpace(in.Set)
		if setID != "" && !variationID.MatchString(setID) {
			return nil, httpError{http.StatusBadRequest, "Invalid set id."}
		}
		if _, err := s.cfg.Store.RemoveVariationSets(r.Context(), ss.project.ID, in.Thread, setID); err != nil {
			return nil, err
		}
		empty := ""
		var cleared *string
		if setID != "" && !in.Keep {
			cleared = &empty
		}
		s.broadcastVariations(r.Context(), ss.project.ID, in.Thread, setID, cleared)
		return s.listVariations(r.Context(), ss.project.ID, in.Thread)
	})
}

func (s *Server) saveVariationSet(ctx context.Context, project int64, thread, rawSet, rawTitle string, rawVariants []variation, rawShow string) (variationSetView, error) {
	setID := strings.TrimSpace(rawSet)
	if !variationID.MatchString(setID) {
		return variationSetView{}, tools.Mistake("set id must match ^[a-z0-9][a-z0-9-]{0,39}$.")
	}
	if len(rawVariants) == 0 {
		return variationSetView{}, tools.Mistake("Provide between 1 and 15 variants.")
	}
	if len(rawVariants) > maxVariants {
		return variationSetView{}, tools.Mistake(fmt.Sprintf("At most %d variants per set (got %d).", maxVariants, len(rawVariants)))
	}
	all := make([]variation, 0, len(rawVariants)+1)
	all = append(all, variation{ID: originalVariant, Name: "Original"})
	seen := map[string]bool{originalVariant: true}
	for i, v := range rawVariants {
		id := strings.TrimSpace(v.ID)
		if !variationID.MatchString(id) {
			return variationSetView{}, tools.Mistake(fmt.Sprintf("Variant %d id %q must match ^[a-z0-9][a-z0-9-]{0,39}$.", i+1, v.ID))
		}
		if id == originalVariant {
			return variationSetView{}, tools.Mistake(`"original" is reserved; omit it from variants (weft adds it automatically).`)
		}
		if seen[id] {
			return variationSetView{}, tools.Mistake(fmt.Sprintf("Duplicate variant id %q.", id))
		}
		seen[id] = true
		name := clipLabel(v.Name)
		if name == "" {
			return variationSetView{}, tools.Mistake(fmt.Sprintf("Variant %q needs a non-empty name.", id))
		}
		all = append(all, variation{ID: id, Name: name})
	}
	active := strings.TrimSpace(rawShow)
	if active == "" {
		active = all[1].ID
	} else if !seen[active] {
		return variationSetView{}, tools.Mistake(fmt.Sprintf("Variant %q is not in set %q.", active, setID))
	}
	title := clipLabel(rawTitle)
	if title == "" {
		title = setID
	}
	body, err := json.Marshal(all)
	if err != nil {
		return variationSetView{}, err
	}
	if err := s.cfg.Store.SaveVariationSet(ctx, project, store.VariationSet{
		ID:       setID,
		Thread:   thread,
		Title:    title,
		Variants: string(body),
		Active:   active,
	}); err != nil {
		return variationSetView{}, err
	}
	return variationSetView{
		ID:       setID,
		Thread:   thread,
		Title:    title,
		Variants: all,
		Active:   active,
		Updated:  s.now().UnixMilli(),
	}, nil
}

func (s *Server) selectVariation(ctx context.Context, project int64, thread, rawSet, rawVariant string) (variationSetView, error) {
	setID := strings.TrimSpace(rawSet)
	if !variationID.MatchString(setID) {
		return variationSetView{}, tools.Mistake("set id must match ^[a-z0-9][a-z0-9-]{0,39}$.")
	}
	variantID := strings.TrimSpace(rawVariant)
	if !variationID.MatchString(variantID) {
		return variationSetView{}, tools.Mistake("show must be a valid variant id.")
	}
	sets, err := s.listVariations(ctx, project, thread)
	if err != nil {
		return variationSetView{}, err
	}
	var target *variationSetView
	for i := range sets {
		if sets[i].ID == setID {
			target = &sets[i]
			break
		}
	}
	if target == nil {
		return variationSetView{}, tools.Mistake(fmt.Sprintf("No variation set %q found for this thread.", setID))
	}
	valid := false
	for _, v := range target.Variants {
		if v.ID == variantID {
			valid = true
			break
		}
	}
	if !valid {
		return variationSetView{}, tools.Mistake(fmt.Sprintf("Variant %q is not in set %q.", variantID, setID))
	}
	ok, err := s.cfg.Store.SelectVariation(ctx, project, thread, setID, variantID)
	if err != nil {
		return variationSetView{}, err
	}
	if !ok {
		return variationSetView{}, tools.Mistake(fmt.Sprintf("No variation set %q found for this thread.", setID))
	}
	target.Active = variantID
	return *target, nil
}

func (s *Server) listVariations(ctx context.Context, project int64, thread string) ([]variationSetView, error) {
	rows, err := s.cfg.Store.VariationSets(ctx, project, thread)
	if err != nil {
		return nil, err
	}
	out := make([]variationSetView, 0, len(rows))
	for _, r := range rows {
		var variants []variation
		if err := json.Unmarshal([]byte(r.Variants), &variants); err != nil {
			continue
		}
		out = append(out, variationSetView{
			ID:       r.ID,
			Thread:   r.Thread,
			Title:    r.Title,
			Variants: variants,
			Active:   r.Active,
			Updated:  r.Updated,
		})
	}
	return out, nil
}

func (s *Server) broadcastVariations(ctx context.Context, project int64, thread, set string, variant *string) {
	sets, err := s.listVariations(ctx, project, "")
	if err != nil {
		return
	}
	b, err := json.Marshal(variationEvent{Thread: thread, Set: set, Variant: variant, Sets: sets})
	if err != nil {
		return
	}
	s.mu.Lock()
	s.send(message{Type: "variations", Value: b})
	s.mu.Unlock()
}

func clipLabel(raw string) string {
	cleaned := strings.Join(strings.Fields(raw), " ")
	r := []rune(cleaned)
	if len(r) > maxVariationTitle {
		return string(r[:maxVariationTitle-1]) + "…"
	}
	return cleaned
}

// variationContract tells the agent what the code of the app has to do, so that the person can switch without a reload.
func variationContract(set string) string {
	return fmt.Sprintf("In the app: show the variant that localStorage['weft:variation:%[1]s'] names; missing or unknown means original. Look again on each window event 'weft:variation' (detail: {set, variant}), no timer and no reload. Put data-weft-variation=%[1]q and data-weft-variant=<id> on the root element of the part, original included.", set)
}

func formatVariationSet(v variationSetView) string {
	idx := 0
	name := v.Active
	for i, item := range v.Variants {
		if item.ID == v.Active {
			idx = i
			name = item.Name
			break
		}
	}
	label := "Original"
	if idx > 0 {
		label = fmt.Sprintf("%d of %d · %s", idx, len(v.Variants)-1, name)
	}
	return fmt.Sprintf("Variation set %q (%s) showing %s [localStorage['weft:variation:%s'] = %q].", v.ID, v.Title, label, v.ID, v.Active)
}
