// Package agent talks to coding agents over the Agent Client Protocol: it starts them, keeps the threads of a
// project, and answers what they ask for. It knows no agent by name; what an agent offers decides what is shown.
package agent

import (
	"encoding/json"
	"slices"

	acp "github.com/coder/acp-go-sdk"
)

// Config says how to start an agent. The person added it; a project can't.
type Config struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	// Secrets are names of variables whose values are in the system's key store.
	Secrets []string `json:"secrets"`
	// Source is the id in the public registry, or "" for an own command.
	Source  string `json:"source,omitempty"`
	Version string `json:"version,omitempty"`
}

// Status of a thread.
const (
	Starting = "starting"
	Idle     = "idle"
	Checking = "checking" // the agent is done, and weft looks at what it did
	Working  = "working"
	Asking   = "asking" // waits for the person
	SignIn   = "signin" // the agent wants the person to sign in first
	Broken   = "broken"
)

// Entry is one thing in a thread. Type decides which fields are set.
type Entry struct {
	shown   int    // how much of Text the interface has, in bytes; 0: it gets all
	shownAt int    // the same in UTF-16
	message string // the agent's name for this text; its next one is another
	textBuf []byte // accumulates streamed text without O(N^2) string copies
	ID      int    `json:"id"`
	Type    string `json:"type"` // user, text, thought, tool, plan, note, checks, goal, compact

	Text   string   `json:"text,omitempty"`
	From   string   `json:"from,omitempty"` // of a request: the agent that sent it, or Weft; "" is the person
	Auto   string   `json:"auto,omitempty"` // of a request of weft: why
	Ends   int      `json:"ends,omitempty"` // of what says that something behind the talk ended: the entry of that
	Images []Image  `json:"images,omitempty"`
	About  *About   `json:"about,omitempty"`
	Marks  []Mark   `json:"marks,omitempty"`
	Files  []string `json:"files,omitempty"`  // that went with a request
	Midway bool     `json:"midway,omitempty"` // a request that the agent read while it worked on the one before
	Undo   bool     `json:"undo,omitempty"`   // this request changed files, and that can be undone
	V      int      `json:"v"`                // grows with every change
	Began  int64    `json:"began,omitempty"`  // Unix milliseconds; 0 for one from before weft noted it
	Ended  int64    `json:"ended,omitempty"`
	Waited int64    `json:"waited,omitempty"` // milliseconds of that for the person
	Used   *Used    `json:"used,omitempty"`   // of a request: what its turn used

	Tool *Tool  `json:"tool,omitempty"`
	Sub  *Sub   `json:"sub,omitempty"` // it is a subagent, and Tool says how it goes
	Of   string `json:"of,omitempty"`  // the subagent that did this; "" is the agent
	// Checks are how the project's checks went after a turn. Repair: the person can send what failed to the agent.
	Checks []Check    `json:"checks,omitempty"`
	Unsure bool       `json:"unsure,omitempty"` // of a goal: only the agent says that it is reached
	Repair bool       `json:"repair,omitempty"`
	Plan   []PlanItem `json:"plan,omitempty"`

	Compact *Compact `json:"compact,omitempty"` // of a compact: Text is what the agent keeps

	saved int // V as it was saved, and one more; 0 if it never was
}

// Compact is how the agent summed up the talk, to have room again.
type Compact struct {
	id    string // as the agent names it
	From  int64  `json:"from,omitempty"` // tokens that it held before
	Is    string `json:"is"`             // running, done, failed, stopped
	Error string `json:"error,omitempty"`
}

func (e *Entry) text() string {
	if len(e.textBuf) > 0 {
		return string(e.textBuf)
	}
	return e.Text
}

func (e *Entry) MarshalJSON() ([]byte, error) {
	type alias Entry
	if len(e.textBuf) > 0 {
		cp := *e
		cp.Text = string(e.textBuf)
		return json.Marshal((*alias)(&cp))
	}
	return json.Marshal((*alias)(e))
}

// Weft is who a request is from that weft sends by itself.
const Weft = "weft"

// Image is a picture that goes with a request.
type Image struct {
	Data string `json:"data"` // base64
	Mime string `json:"mime"`
	Name string `json:"name,omitempty"` // filename or label
	Page string `json:"page,omitempty"` // page or artboard context, if any
}

// About says what on the canvas a request is about.
type About struct {
	Page    string `json:"page"`              // /trips/[id]
	Address string `json:"address,omitempty"` // the address it showed
	Element string `json:"element,omitempty"` // what is there, in words for the agent
	Source  string `json:"source,omitempty"`  // component or file, if known
}

// Mark is a place on a page that the person marked, with its picture.
type Mark struct {
	About
	Label string `json:"label,omitempty"` // for the person
	Image *Image `json:"image,omitempty"`
	Note  string `json:"note,omitempty"` // what the person wrote about this place, beside its number
}

// PlanItem is a step that the agent plans.
type PlanItem struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

// Question is an interactive multiple-choice question that an agent asks the person.
type Question struct {
	Text    string   `json:"text"`
	Options []string `json:"options,omitempty"`
	Multi   bool     `json:"multi,omitempty"`
	Answer  string   `json:"answer,omitempty"`
}

// ElicitationOption is one choice in a single-select or multi-select elicitation field.
type ElicitationOption struct {
	Value       string `json:"value"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// ElicitationField is one validated field of an ACP elicitation.create form.
type ElicitationField struct {
	Name        string              `json:"name"`
	Type        string              `json:"type"` // string, number, integer, boolean, enum, multiselect
	Title       string              `json:"title,omitempty"`
	Description string              `json:"description,omitempty"`
	Required    bool                `json:"required,omitempty"`
	Default     any                 `json:"default,omitempty"`
	Options     []ElicitationOption `json:"options,omitempty"`
	MinLength   *int64              `json:"minLength,omitempty"`
	MaxLength   *int64              `json:"maxLength,omitempty"`
	Pattern     string              `json:"pattern,omitempty"`
	Format      string              `json:"format,omitempty"`
	Minimum     *float64            `json:"minimum,omitempty"`
	Maximum     *float64            `json:"maximum,omitempty"`
	MinItems    *int64              `json:"minItems,omitempty"`
	MaxItems    *int64              `json:"maxItems,omitempty"`
}

// Elicitation is a validated form-based elicitation request shown in the thread.
type Elicitation struct {
	ID          string             `json:"id,omitempty"`
	Message     string             `json:"message"`
	Title       string             `json:"title,omitempty"`
	Description string             `json:"description,omitempty"`
	Fields      []ElicitationField `json:"fields"`
	Action      string             `json:"action,omitempty"` // accept, decline, cancel
	Values      map[string]any     `json:"values,omitempty"` // submitted values when accepted
}

// Tool is something the agent does.
type Tool struct {
	ID               string          `json:"id"`
	Kind             string          `json:"kind"`
	Title            string          `json:"title"`
	Status           string          `json:"status"`          // pending, in_progress, completed, failed, rejected
	Never            bool            `json:"never,omitempty"` // it was not done: the person said no, or stopped the agent before they answered
	Files            []Place         `json:"files,omitempty"`
	Diffs            []Diff          `json:"diffs,omitempty"`
	Output           string          `json:"output,omitempty"`
	Images           []Image         `json:"images,omitempty"` // what it gave to look at
	Input            json.RawMessage `json:"input,omitempty"`  // what the agent gave it, if nothing else says so
	Terminal         string          `json:"-"`
	Choices          []Choice        `json:"choices,omitempty"`          // set while the agent waits for an answer
	Question         *Question       `json:"question,omitempty"`         // structured interactive question card
	QuestionFallback bool            `json:"questionFallback,omitempty"` // built-in question tool failed in headless ACP and fell back to text
	Elicitation      *Elicitation    `json:"elicitation,omitempty"`      // ACP elicitation.create form card
	Always           string          `json:"always,omitempty"`           // what "always" would cover, in words
	Words            string          `json:"words,omitempty"`            // what a tool of weft does, in weft's words
	Weft             string          `json:"weft,omitempty"`             // the name of that tool
	Design           string          `json:"design,omitempty"`           // the design file that it gives the person
	Why              string          `json:"why,omitempty"`              // the reason that the agent gives
	Waits            bool            `json:"waits,omitempty"`            // it waits for the person in weft's window: a site wants to know that there is one
	About            string          `json:"about,omitempty"`            // what a command is for, as the agent says it. Only to read: it can say anything
	Outside          bool            `json:"outside,omitempty"`          // it wants to leave its sandbox for this
	Command          string          `json:"command,omitempty"`          // what really runs, whatever the title says
	Dir              string          `json:"dir,omitempty"`              // where, if that is not the project's own folder
	More             string          `json:"more,omitempty"`             // what else belongs to it, such as an environment
	Back             string          `json:"back,omitempty"`             // of a command in the background: running, done, failed, stopped
	Code             int             `json:"code,omitempty"`             // with which it ended
	log              string          // the file that it prints to
	by               *process        // the agent that runs it
	weft             string          // which one it is
	guess            string          // the bare name of the tool, if weft made the title and the kind from its input
	stopped          bool            // the person stopped it, so it is no fault when it fails
}

// HandsOver says whether the step gave the person its files.
func (t *Tool) HandsOver() bool {
	return t.Weft == "" && t.Title == "SendUserFile" && t.Status == "completed"
}

// Place is a file, inside the project with /, or as the agent named it.
type Place struct {
	Path string `json:"path"`
	Line int64  `json:"line,omitempty"`
}

// Choice is an answer that the agent offers.
type Choice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
}

// Option is a setting of a thread that the agent offers, such as its model or mode.
type Option struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Category string        `json:"category,omitempty"`
	Value    string        `json:"value"`
	Values   []OptionValue `json:"values"`
	Asks     string        `json:"asks,omitempty"` // of the mode: the value with which the agent asks before every change and command
	mode     bool
	yesNo    bool
}

// OptionValue is one value of an option.
type OptionValue struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	About string `json:"about,omitempty"`
	// Locked is only said to a phone: this can be chosen on the computer alone.
	Locked bool `json:"locked,omitempty"`
}

// Command is a / command of the agent.
type Command struct {
	Name  string `json:"name"`
	About string `json:"about"`
	Hint  string `json:"hint,omitempty"`
}

// Way is a way to sign in that the agent offers.
type Way struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about,omitempty"`
	args  []string
	env   map[string]string
	term  bool
}

// File is a changed file that the person has not kept or rejected yet.
type File struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"` // added, changed, deleted
	Plus   int    `json:"plus"`
	Minus  int    `json:"minus"`
	Binary bool   `json:"binary,omitempty"`
}

// Review is a changed file with its changes. Rev says which state of the file was shown.
type Review struct {
	File
	Rev   string `json:"rev"`
	Hunks []Hunk `json:"hunks"`
}

// ToolReach tracks whether a thread's agent reached weft's MCP server/bridge.
type ToolReach struct {
	Offered   bool `json:"offered,omitempty"`
	Connected bool `json:"connected,omitempty"`
	Calls     int  `json:"calls,omitempty"`
	Hint      bool `json:"hint,omitempty"` // true once when a turn completes without reaching MCP
}

// Head is a thread without its entries.
type Head struct {
	ID        string     `json:"id"`
	V         int64      `json:"v"` // grows with every change, also after a new start: the interface keeps the newest
	Agent     string     `json:"agent"`
	Title     string     `json:"title"`
	Updated   int64      `json:"updated"`
	Status    string     `json:"status"`
	Problem   string     `json:"problem,omitempty"`
	Options   []Option   `json:"options"`
	Commands  []Command  `json:"commands"`
	Ways      []Way      `json:"ways,omitempty"`
	CanLogout bool       `json:"canLogout,omitempty"`
	Signing   string     `json:"signing,omitempty"`   // where the person signs in now: browser or terminal
	SignInURL string     `json:"signInUrl,omitempty"` // URL printed by the agent during browser sign-in, if any
	Stopping  bool       `json:"stopping,omitempty"`  // the person stopped it, and it is not over yet
	Halted    bool       `json:"halted,omitempty"`    // the person stopped the last turn
	Turns     int        `json:"turns"`               // how many ended since the project was opened
	Images    bool       `json:"images"`              // the agent can see pictures
	Midway    bool       `json:"midway,omitempty"`    // it reads messages while it works
	Met       bool       `json:"met,omitempty"`       // it has run, so it said what it can do
	Files     []File     `json:"files"`
	Look      int        `json:"look"` // grows when the changes that wait are others
	Queue     []Waiting  `json:"queue"`
	Parent    string     `json:"parent,omitempty"`  // the thread whose agent started this one
	Access    string     `json:"access"`            // what it may do with weft without a question
	Failing   []string   `json:"failing,omitempty"` // checks that failed at the end of the last turn
	Goal      *Goal      `json:"goal,omitempty"`
	Focus     string     `json:"focus,omitempty"` // live phase/focus line set by the agent
	Quota     *Quota     `json:"quota,omitempty"` // as the provider told it last
	Uses      int        `json:"uses,omitempty"`  // of weft's tools in this turn, once they are many
	Used      int64      `json:"used,omitempty"`  // of the agent's memory
	Size      int64      `json:"size,omitempty"`
	ToolReach *ToolReach `json:"toolReach,omitempty"` // MCP reachability summary and one-time hint
}

func options(modes *acp.SessionModeState, list []acp.SessionConfigOption) []Option {
	out := []Option{}
	for _, o := range list {
		switch {
		case o.Select != nil:
			s := o.Select
			x := Option{ID: string(s.Id), Name: s.Name, Value: string(s.CurrentValue)}
			if s.Category != nil {
				if b, err := json.Marshal(s.Category); err == nil {
					_ = json.Unmarshal(b, &x.Category)
				}
			}
			add := func(l []acp.SessionConfigSelectOption) {
				for _, v := range l {
					x.Values = append(x.Values, OptionValue{Value: string(v.Value), Name: v.Name, About: deref(v.Description)})
				}
			}
			if s.Options.Ungrouped != nil {
				add(*s.Options.Ungrouped)
			}
			if s.Options.Grouped != nil {
				for _, g := range *s.Options.Grouped {
					add(g.Options)
				}
			}
			out = append(out, x)
		case o.Boolean != nil:
			b := o.Boolean
			v := "off"
			if b.CurrentValue {
				v = "on"
			}
			out = append(out, Option{ID: string(b.Id), Name: b.Name, Value: v, yesNo: true,
				Values: []OptionValue{{Value: "on", Name: "On"}, {Value: "off", Name: "Off"}}})
		}
	}
	// Agents that offer both mean the same by them.
	if modes != nil && !slices.ContainsFunc(out, func(o Option) bool { return o.Category == "mode" }) {
		x := Option{ID: "mode", Name: "Mode", Category: "mode", Value: string(modes.CurrentModeId), mode: true}
		for _, m := range modes.AvailableModes {
			x.Values = append(x.Values, OptionValue{Value: string(m.Id), Name: m.Name, About: deref(m.Description)})
		}
		out = append([]Option{x}, out...)
	}
	for i := range out {
		if o := &out[i]; o.Category == "mode" {
			for _, id := range careful {
				if o.Asks == "" && slices.ContainsFunc(o.Values, func(v OptionValue) bool { return v.Value == id }) {
					o.Asks = id
				}
			}
		}
	}
	return out
}

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}
