// Package remote serves Weft's isolated mobile PWA over loopback only, with explicit pairing, scoped SHA-256 device
// tokens, single-use approval nonces, mandatory secret redaction, opt-in screenshots, and append-only auditing.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/store"
)

const (
	// DefaultPort is the default loopback port for the remote PWA server.
	DefaultPort = 4747
	// MinPort and MaxPort bound user-configured remote ports.
	MinPort = 1024
	MaxPort = 65535

	// SessionCookie carries the random device token for browser/PWA requests.
	SessionCookie = "weft_remote_session"
	// CSRFHeader must be set to "1" on state-changing remote POST requests.
	CSRFHeader = "X-Weft-Remote"

	// PairingCodeLen is the length of a Crockford base32 pairing code.
	PairingCodeLen = 8
	// PairingTTL is how long a generated pairing code and pending approval stay valid.
	PairingTTL = 5 * time.Minute
	// MaxPairingFails is the global failed-attempt threshold that burns the active pairing code.
	MaxPairingFails = 5
	// NonceTTL is how long an issued approval nonce stays valid.
	NonceTTL = 10 * time.Minute

	// DefaultMaxDiffLines caps diff lines returned to mobile devices by default.
	DefaultMaxDiffLines = 120
	MinMaxDiffLines     = 20
	MaxMaxDiffLines     = 400

	// MaxProjectImageBytes caps a single project image served inline over GET /remote/api/file/raw (10 MiB).
	MaxProjectImageBytes = 10 << 20
	// InlineFileMaxBytes caps inline preview sizes for images and PDFs (10 MiB).
	InlineFileMaxBytes = 10 << 20
	// DownloadFileMaxBytes caps streaming file downloads over remote access (100 MiB).
	DownloadFileMaxBytes = 100 << 20
	// MaxDocTextBytes caps a single Markdown document served inline over GET /remote/api/file/doc (2 MiB).
	MaxDocTextBytes = 2 << 20
	// MaxDocBinaryBytes caps a single inline binary document (20 MiB legacy cap).
	MaxDocBinaryBytes = 20 << 20

	// ScopeRead allows status, project list, thread reading, redacted diffs, and opt-in screenshots.
	ScopeRead = "read"
	// ScopeApprove adds switching/opening projects, answering one-shot gates/questions, and stopping threads.
	ScopeApprove = "approve"
	// ScopePrompt adds creating new threads and sending prompts.
	ScopePrompt = "prompt"
)

var (
	// ErrNoWindow is returned when a screenshot is requested but no desktop window is connected.
	ErrNoWindow = errors.New("desktop window is not open")
	// ErrForbiddenAction is returned for hard-denied actions even under prompt scope.
	ErrForbiddenAction = errors.New("action is forbidden over remote access")
	// ErrGateGone is returned when a gate/question is no longer waiting for an answer.
	ErrGateGone = errors.New("gate is no longer waiting for an answer")
	// ErrProjectImageTooLarge is returned when a requested project image exceeds MaxProjectImageBytes.
	ErrProjectImageTooLarge = errors.New("image is larger than 10 MB")
	// ErrDocTooLarge is returned when a requested document exceeds its size limit.
	ErrDocTooLarge = errors.New("document is too large")
	// ErrForbiddenPath is returned when a requested path is blocked for remote access.
	ErrForbiddenPath = errors.New("file path is not allowed")
)

// ValidScope reports whether s is a valid remote device scope.
func ValidScope(s string) bool {
	return s == ScopeRead || s == ScopeApprove || s == ScopePrompt
}

// ScopeAllows reports whether have satisfies need.
func ScopeAllows(have, need string) bool {
	rank := func(s string) int {
		switch s {
		case ScopeRead:
			return 1
		case ScopeApprove:
			return 2
		case ScopePrompt:
			return 3
		default:
			return 0
		}
	}
	return rank(have) >= rank(need) && rank(need) > 0
}

// IsHardDeniedAction reports whether a logical action is permanently forbidden remotely even in prompt scope.
func IsHardDeniedAction(action string) bool {
	a := strings.ToLower(strings.TrimSpace(action))
	switch a {
	case "setaccess(full)", "access:full", "full",
		"weft:always", "allow_always", "reject_always",
		"disallow", "git/trust", "settings",
		"agent/crud", "agents/save", "agents/remove", "agents/install", "agents/default", "agents/try",
		"trash/forget", "trash/empty", "history/forget", "history/empty-trash",
		"remote/pair", "remote/device", "remote/settings",
		"schedule", "terminal/stdin":
		return true
	}
	return strings.HasPrefix(a, "agents/") || strings.HasPrefix(a, "schedule/") || strings.HasPrefix(a, "remote/device")
}

// IsChoiceForbidden reports whether a gate choice kind must never be offered or accepted remotely.
func IsChoiceForbidden(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "allow_always", "reject_always", "weft:always", "always":
		return true
	default:
		return false
	}
}

// IsGateActionForbidden checks if a gate/tool action is hard-denied remotely.
func IsGateActionForbidden(weftTool, terminalID, access string) bool {
	if strings.EqualFold(strings.TrimSpace(access), "full") {
		return true
	}
	if strings.TrimSpace(terminalID) != "" && strings.EqualFold(strings.TrimSpace(weftTool), "terminal") {
		return true
	}
	w := strings.ToLower(strings.TrimSpace(weftTool))
	switch w {
	case "schedule", "settings", "disallow", "git/trust", "git_trust", "remote", "agents_save", "agents_remove":
		return true
	}
	return false
}

// Config configures a remote Manager.
type Config struct {
	Store     *store.Store
	StateDir  string
	UI        fs.FS
	Host      Host
	Tailscale TailscaleRunner
	Now       func() time.Time
}

// Prefs are persisted privacy and listener preferences.
type Prefs struct {
	RedactSecrets    bool `json:"redactSecrets"`
	AllowScreenshots bool `json:"allowScreenshots"`
	MaxDiffLines     int  `json:"maxDiffLines"`
	Port             int  `json:"port"`
}

// TailscaleStatus is the read-only status of the local Tailscale daemon/CLI and optional Serve route.
type TailscaleStatus struct {
	Installed      bool   `json:"installed"`
	Running        bool   `json:"running"`
	BackendState   string `json:"backendState,omitempty"`
	Hostname       string `json:"hostname"`
	URL            string `json:"url"`
	ServeCmd       string `json:"serveCmd"`
	CertsEnabled   bool   `json:"certsEnabled,omitempty"`
	ServeActive    bool   `json:"serveActive,omitempty"`
	ServeOwned     bool   `json:"serveOwned,omitempty"`
	ServeURL       string `json:"serveUrl,omitempty"`
	ServePort      int    `json:"servePort,omitempty"`
	ServeTarget    string `json:"serveTarget,omitempty"`
	ServeHTTPSPort int    `json:"serveHttpsPort,omitempty"`
	ServeConflict  bool   `json:"serveConflict,omitempty"`
	ServeError     string `json:"serveError,omitempty"`
	FunnelEnabled  bool   `json:"funnelEnabled,omitempty"`
	UnserveCmd     string `json:"unserveCmd,omitempty"`
}

// Device is the safe public view of a paired remote device (never includes token hash).
type Device struct {
	ID        string `json:"id"`
	MaskedID  string `json:"maskedId"`
	Label     string `json:"label"`
	Scope     string `json:"scope"`
	State     string `json:"state"`
	Addr      string `json:"addr,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	LastSeen  int64  `json:"lastSeen"`
	RevokedAt int64  `json:"revokedAt,omitempty"`
}

// PendingPair is a pairing request awaiting explicit Trust confirmation on the desktop.
type PendingPair struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Addr        string `json:"addr"`
	UserAgent   string `json:"userAgent"`
	RequestedAt int64  `json:"requestedAt"`
	ExpiresAt   int64  `json:"expiresAt"`
}

// PairingSession is the active desktop pairing code state.
type PairingSession struct {
	Code           string `json:"code"`
	ExpiresAt      int64  `json:"expiresAt"`
	FailedAttempts int    `json:"failedAttempts"`
	MaxAttempts    int    `json:"maxAttempts"`
}

// AuditEntry is one audit event returned to desktop Settings.
type AuditEntry struct {
	ID     int64  `json:"id"`
	At     int64  `json:"at"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Target string `json:"target"`
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

// DesktopStatus is returned by GET /live/remote/status and desktop mutations.
type DesktopStatus struct {
	Enabled       bool            `json:"enabled"`
	State         string          `json:"state"` // off, listening, locked, error
	Running       bool            `json:"running"`
	Listening     bool            `json:"listening"`
	Locked        bool            `json:"locked"`
	Addr          string          `json:"addr"`
	Port          int             `json:"port"`
	Error         string          `json:"error,omitempty"`
	Prefs         Prefs           `json:"prefs"`
	Tailscale     TailscaleStatus `json:"tailscale"`
	Pairing       *PairingSession `json:"pairing"`
	Pending       []PendingPair   `json:"pending"`
	Devices       []Device        `json:"devices"`
	Audit         []AuditEntry    `json:"audit"`
	HasOlderAudit bool            `json:"hasOlderAudit,omitempty"`
}

// HealthResponse is returned by GET /remote/api/health.
type HealthResponse struct {
	OK          bool `json:"ok"`
	Locked      bool `json:"locked"`
	PairingOpen bool `json:"pairingOpen"`
}

// PairResponse is returned by POST /remote/api/pair.
type PairResponse struct {
	PendingID string `json:"pendingId"`
	PollToken string `json:"pollToken"`
	ExpiresAt int64  `json:"expiresAt"`
}

// PairStatusResponse is returned by GET /remote/api/pair/status.
type PairStatusResponse struct {
	State  string      `json:"state"` // pending, approved, denied, expired
	Token  string      `json:"token,omitempty"`
	Device *MeResponse `json:"device,omitempty"`
}

// MeResponse is returned by GET /remote/api/me.
type MeResponse struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	Scope            string `json:"scope"`
	Locked           bool   `json:"locked"`
	AllowScreenshots bool   `json:"allowScreenshots"`
	RedactSecrets    bool   `json:"redactSecrets"`
}

// ThreadSummary is a compact thread row for the mobile home view.
type ThreadSummary struct {
	// The files that the agent changed and that nobody looked through yet, and their lines.
	Changed        int             `json:"changed,omitempty"`
	Plus           int             `json:"plus,omitempty"`
	Minus          int             `json:"minus,omitempty"`
	ID             string          `json:"id"`
	Agent          string          `json:"agent"`
	Title          string          `json:"title"`
	Updated        int64           `json:"updated"`
	Status         string          `json:"status"`
	Focus          string          `json:"focus"`
	Problem        string          `json:"problem"`
	Pending        bool            `json:"pending"`
	PendingGates   int             `json:"pendingGates"`
	Turns          int             `json:"turns,omitempty"`
	SupportsImages bool            `json:"supportsImages,omitempty"`
	Met            bool            `json:"met,omitempty"`
	ParentID       string          `json:"parentId,omitempty"`
	Goal           string          `json:"goal,omitempty"`
	ChildCount     int             `json:"childCount"`
	ChildAsking    int             `json:"childAsking"`
	ChildWorking   int             `json:"childWorking"`
	Used           int64           `json:"used,omitempty"`
	Size           int64           `json:"size,omitempty"`
	Quota          *agent.Quota    `json:"quota,omitempty"`
	Commands       []agent.Command `json:"commands"`
	Access         string          `json:"access"`
	Options        []agent.Option  `json:"options"`
	Stopping       bool            `json:"stopping"`
	Queue          []agent.Waiting `json:"queue"`
}

// SubagentSummary is a compact sanitized summary of a parent or child thread for the Subagents strip.
type SubagentSummary struct {
	ID           string   `json:"id"`
	Agent        string   `json:"agent"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	Focus        string   `json:"focus,omitempty"`
	Goal         string   `json:"goal,omitempty"`
	By           string   `json:"by,omitempty"`
	Scope        []string `json:"scope,omitempty"`
	WaitsOn      []string `json:"waitsOn,omitempty"`
	PendingGates int      `json:"pendingGates,omitempty"`
	Updated      int64    `json:"updated"`
}

// GateChoice is one allowed remote decision option (never allow_always/reject_always).
type GateChoice struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Nonce string `json:"nonce,omitempty"`
}

// GateQuestion is an interactive ask_question payload.
type GateQuestion struct {
	Text    string   `json:"text"`
	Options []string `json:"options,omitempty"`
	Multi   bool     `json:"multi,omitempty"`
	Answer  string   `json:"answer,omitempty"`
}

// GateView represents one pending approval gate or interactive question.
type GateView struct {
	ProjectID   int64              `json:"projectId"`
	ThreadID    string             `json:"threadId"`
	ThreadTitle string             `json:"threadTitle,omitempty"`
	EntryID     int                `json:"entryId"`
	Kind        string             `json:"kind"` // permission, question, form
	Verb        string             `json:"verb,omitempty"`
	Title       string             `json:"title,omitempty"`
	Action      string             `json:"action"`
	Command     string             `json:"command,omitempty"`
	Dir         string             `json:"dir,omitempty"`
	More        string             `json:"more,omitempty"` // what else belongs to the command, such as an environment
	Path        string             `json:"path,omitempty"`
	Paths       []string           `json:"paths,omitempty"`  // all files, if there are several
	Diffs       []agent.Diff       `json:"diffs,omitempty"`  // what would change, to the last line
	Hidden      bool               `json:"hidden,omitempty"` // a part can't be shown here, so only the computer can allow it
	Why         string             `json:"why,omitempty"`
	Text        string             `json:"text,omitempty"` // what the agent shows with its question, such as a plan
	Outside     bool               `json:"outside,omitempty"`
	Words       string             `json:"words"`
	WordsSHA256 string             `json:"wordsSha256"`
	Choices     []GateChoice       `json:"choices"`
	Question    *GateQuestion      `json:"question,omitempty"`
	Form        *agent.Elicitation `json:"form,omitempty"` // fields to fill in
	Nonce       string             `json:"nonce,omitempty"`
	ExpiresAt   int64              `json:"expiresAt,omitempty"`
	Forbidden   bool               `json:"-"` // internal: hard-denied remotely
}

// EntryView is a sanitized/redacted thread entry sent to mobile clients.
type EntryView struct {
	ID         int             `json:"id"`
	Type       string          `json:"type"`
	Text       string          `json:"text,omitempty"`
	From       string          `json:"from,omitempty"`
	Began      int64           `json:"began,omitempty"`
	Ended      int64           `json:"ended,omitempty"`
	Waited     int64           `json:"waited,omitempty"`  // for the person, in ms
	Midway     bool            `json:"midway,omitempty"`  // read while the agent worked on the message before
	Auto       string          `json:"auto,omitempty"`    // "woke": something ended behind the talk
	Ends       int             `json:"ends,omitempty"`    // what that was, as its entry
	Sub        json.RawMessage `json:"sub,omitempty"`     // it is a subagent, and Tool says how it goes
	Compact    json.RawMessage `json:"compact,omitempty"` // how the agent summed up the talk
	Of         string          `json:"of,omitempty"`      // the subagent that did this
	Tool       json.RawMessage `json:"tool,omitempty"`
	Plan       json.RawMessage `json:"plan,omitempty"`
	Checks     json.RawMessage `json:"checks,omitempty"`
	Files      []string        `json:"files,omitempty"`
	ImageCount int             `json:"imageCount,omitempty"`
	ImageNames []string        `json:"imageNames,omitempty"`
}

// DiffFileView is a redacted unified diff entry for mobile review.
type DiffFileView struct {
	Path      string `json:"path"`
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	Patch     string `json:"patch"`
	Redacted  bool   `json:"redacted"`
	Truncated bool   `json:"truncated"`
}

// AgentSummary is a safe read-only summary of a configured agent for the mobile New thread picker.
type AgentSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

// UploadResult is returned by POST /remote/api/file/upload.
type UploadResult struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int    `json:"size"`
}

// FileItem is one project file entry returned by GET /remote/api/files.
type FileItem struct {
	Path  string `json:"path"`
	Risky bool   `json:"risky,omitempty"`
}

// FolderEntry is one visible subdirectory returned by GET /remote/api/folders.
type FolderEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// FolderListResponse is returned by GET /remote/api/folders (always confined inside the user's home directory).
type FolderListResponse struct {
	Current string        `json:"current"`
	Parent  string        `json:"parent,omitempty"`
	CanGoUp bool          `json:"canGoUp"`
	Entries []FolderEntry `json:"entries"`
}

// RemoteState is returned by GET /remote/api/state.
type RemoteState struct {
	Project      *store.Project  `json:"project"`
	Projects     []store.Project `json:"projects"`
	Agents       []AgentSummary  `json:"agents"`
	Threads      []ThreadSummary `json:"threads"`
	PendingGates []GateView      `json:"pendingGates"`
	AppRunning   bool            `json:"appRunning"`
}

// ThreadDetail is returned by GET /remote/api/thread.
type ThreadDetail struct {
	Thread   ThreadSummary     `json:"thread"`
	Entries  []EntryView       `json:"entries"`
	Gates    []GateView        `json:"gates"`
	Parent   *SubagentSummary  `json:"parent,omitempty"`
	Children []SubagentSummary `json:"children,omitempty"`
}

// ThreadUsageResponse is returned by POST /remote/api/thread/usage.
type ThreadUsageResponse struct {
	Told   bool          `json:"told"`
	Thread ThreadSummary `json:"thread"`
}

// WSMessage is pushed over /remote/ws.
type WSMessage struct {
	Type string `json:"type"` // state, thread, entries, gate, locked, revoked
	Data any    `json:"data"`
}

// RawDiff is returned by Host.Diffs before redaction and line capping.
type RawDiff struct {
	Path    string
	Added   int
	Removed int
	Patch   string
}

// GateAnswerInput is passed to Host.AnswerGate after atomic nonce consumption and policy checks.
type GateAnswerInput struct {
	ProjectID   int64
	ThreadID    string
	EntryID     int
	ChoiceID    string
	WordsSHA256 string
	Text        string
	Selected    []string
	Values      map[string]any // of a form
}

// ImageAttachment is a validated, metadata-stripped image passed to Host.NewThread / Host.SendThread.
type ImageAttachment struct {
	Data string // raw base64 (no data: prefix)
	Mime string // sniffed from magic bytes: image/png, image/jpeg, image/webp
	Name string
}

// OpenedFile is a safely confined read-only file stream returned by Host.OpenFile.
type OpenedFile struct {
	Name   string
	Size   int64
	Reader io.ReadCloser
	Temp   bool // it lies in the computer's folder for temporary files
}

// TooLargeError reports that a file exceeded an inline or download limit, including its byte size.
type TooLargeError struct {
	Size int64
	Max  int64
}

func (e *TooLargeError) Error() string {
	return "file is too large"
}

// Host bridges package remote to the live desktop Server without creating an import cycle.
type Host interface {
	State(ctx context.Context) (RemoteState, error)
	OpenProject(ctx context.Context, folder string) (RemoteState, error)
	Thread(ctx context.Context, id string, redact bool) (ThreadDetail, error)
	// HandedFile opens a file that the agent handed over in a step.
	HandedFile(ctx context.Context, threadID string, entryID, idx int) (OpenedFile, error)
	// ThreadImage gives a picture of a message, or with step one that a step of the agent gave.
	ThreadImage(ctx context.Context, threadID string, entryID, idx int, step bool) ([]byte, string, error)
	// SiteIcon gives the logo of a site among the sources of a thread. It is empty if the site has none.
	SiteIcon(ctx context.Context, threadID, site string) ([]byte, string, error)
	PendingGate(ctx context.Context, projectID int64, threadID string, entryID int, redact bool) (GateView, bool, error)
	AnswerGate(ctx context.Context, in GateAnswerInput) error
	StopThread(ctx context.Context, id string) error
	StopSub(ctx context.Context, id, sub string) error
	// Printed is what a command in the background printed until now.
	Printed(ctx context.Context, id string, entry int, redact bool) (string, error)
	RefreshQuota(ctx context.Context, id string, redact bool) (ThreadUsageResponse, error)
	SetThreadOption(ctx context.Context, id, option, value string, redact bool) (ThreadSummary, error)
	SetThreadAccess(ctx context.Context, id, access string, redact bool) (ThreadSummary, error)
	NewThread(ctx context.Context, agentID, text string, images []ImageAttachment, files []string) (ThreadSummary, error)
	SendThread(ctx context.Context, id, text string, images []ImageAttachment, files []string, now bool) error
	QueueAction(ctx context.Context, id string, waiting int, send bool) error
	QueueTake(ctx context.Context, id string, waiting int, redact bool) (TakenMessage, error)
	ListFiles(ctx context.Context, query string) ([]FileItem, error)
	ReadProjectImage(ctx context.Context, relPath string) ([]byte, error)
	ReadThreadReferencedImage(ctx context.Context, threadID, absPath string) ([]byte, error)
	ReadDocument(ctx context.Context, threadID, filePath string, maxBytes int64) ([]byte, string, error)
	OpenFile(ctx context.Context, threadID, filePath string) (OpenedFile, error)
	SaveUpload(ctx context.Context, name string, data []byte) (UploadResult, error)
	ListFolders(ctx context.Context, dir string) (FolderListResponse, error)
	CreateProject(ctx context.Context, parent, name string) (RemoteState, error)
	Diffs(ctx context.Context, threadID string) ([]RawDiff, error)
	Screenshot(ctx context.Context) ([]byte, error)
}

// TakenMessage is a message that waited and goes back to the phone.
type TakenMessage struct {
	Text   string       `json:"text"`
	Images []TakenImage `json:"images,omitempty"`
	Files  []string     `json:"files,omitempty"`
}

// TakenImage is a picture of it.
type TakenImage struct {
	Data string `json:"data"`
	Mime string `json:"mime"`
	Name string `json:"name,omitempty"`
}
