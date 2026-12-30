package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// What is left of the person's plan. Only the provider knows it. An agent hands it on with quota/status, a part of the protocol
// that the library does not have yet: https://agentclientprotocol.com/rfds/quotas-and-limits

// Quota is what the provider says of the account.
type Quota struct {
	Pools []Pool `json:"pools"`
}

// Pool is an allowance, such as the plan or credits.
type Pool struct {
	ID     string  `json:"poolId"`
	Label  string  `json:"label,omitempty"`
	About  string  `json:"description,omitempty"`
	URL    string  `json:"url,omitempty"`
	State  string  `json:"state,omitempty"`
	Meters []Meter `json:"meters"`
}

// Meter is one measure of a pool, such as the last five hours. What the provider did not say is nil or "".
type Meter struct {
	ID        string   `json:"meterId"`
	Label     string   `json:"label,omitempty"`
	Percent   *float64 `json:"usedPercent,omitempty"`
	Used      *float64 `json:"used,omitempty"`
	Limit     *float64 `json:"limit,omitempty"`
	Remaining *float64 `json:"remaining,omitempty"`
	Unit      string   `json:"unit,omitempty"`
	Window    string   `json:"window,omitempty"`
	Resets    string   `json:"resetsAt,omitempty"`
	Status    string   `json:"status,omitempty"`
}

const quotaWait = 30 * time.Second

const quotaID = "weft-quota-"

// aside takes out of what an agent says the messages about the quota, before the library reads them.
type aside struct {
	from *bufio.Reader
	told func(Quota) // the agent says by itself that it changed

	rest   []byte
	inside bool // of a line that is longer than the buffer
	met    bool // the answer that says what the agent can was there

	mu    sync.Mutex
	can   bool
	size  int         // of the message that is read now, as far as it is there
	huge  atomic.Bool // one was larger than the connection takes
	asked int
	waits map[string]chan quotaAnswer
	said  []byte // non-JSON stdout lines or JSON-RPC error text containing https://
}

type quotaAnswer struct {
	Result Quota
	Error  *struct {
		Code    int
		Message string
	}
}

const mostInMessage = 10<<20 - 256<<10 // the connection ends at 10 MB

func newAside(from io.Reader, told func(Quota)) *aside {
	return &aside{from: bufio.NewReaderSize(from, 256<<10), told: told, waits: map[string]chan quotaAnswer{}}
}

func (a *aside) Read(b []byte) (int, error) {
	for len(a.rest) == 0 {
		line, err := a.from.ReadSlice('\n')
		wasInside := a.inside
		whole := err == nil && !a.inside
		if a.inside = errors.Is(err, bufio.ErrBufferFull); !a.inside {
			a.size = 0
		} else if a.size += len(line); a.size > mostInMessage {
			a.huge.Store(true)
		}
		if len(line) == 0 {
			return 0, err
		}
		if (whole || errors.Is(err, io.EOF)) && !wasInside {
			a.note(line)
		}
		if !whole || !a.takes(line) {
			a.rest = line
		}
	}
	n := copy(b, a.rest)
	a.rest = a.rest[n:]
	return n, nil
}

// note keeps non-JSON stdout lines and JSON-RPC error payloads containing https:// URLs
// so SignIn can surface browser auth links even when an agent writes them to stdout.
func (a *aside) note(line []byte) {
	if !bytes.Contains(line, []byte("https://")) {
		return
	}
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return
	}
	if trimmed[0] == '{' {
		var msg struct {
			Error *struct {
				Message string `json:"message"`
				Data    any    `json:"data"`
			} `json:"error"`
		}
		if json.Unmarshal(trimmed, &msg) != nil || msg.Error == nil {
			return
		}
		data, _ := json.Marshal(msg.Error)
		trimmed = data
	}
	a.mu.Lock()
	a.said = append(a.said, trimmed...)
	a.said = append(a.said, '\n')
	if len(a.said) > 8<<10 {
		a.said = append([]byte(nil), a.said[len(a.said)-4<<10:]...)
	}
	a.mu.Unlock()
}

func (a *aside) text() string {
	if a == nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return string(a.said)
}

// takes says whether a message is about the quota, and hands it on.
func (a *aside) takes(line []byte) bool {
	if !a.met && bytes.Contains(line, []byte(`"agentCapabilities"`)) {
		var m struct {
			Method string
			Result *struct {
				AgentCapabilities *struct{ Quota *struct{} }
			}
		}
		if json.Unmarshal(line, &m) == nil && m.Method == "" && m.Result != nil && m.Result.AgentCapabilities != nil {
			a.mu.Lock()
			a.met, a.can = true, m.Result.AgentCapabilities.Quota != nil
			a.mu.Unlock()
		}
		return false
	}
	if bytes.Contains(line, []byte(`"quota/status_update"`)) {
		var m struct {
			Method string
			Params Quota
		}
		if json.Unmarshal(line, &m) != nil || m.Method != "quota/status_update" {
			return false
		}
		a.told(m.Params)
		return true
	}
	if bytes.Contains(line, []byte(quotaID)) {
		var id struct {
			ID     any
			Method string
		}
		if json.Unmarshal(line, &id) != nil || id.Method != "" {
			return false
		}
		s, _ := id.ID.(string)
		a.mu.Lock()
		c := a.waits[s]
		delete(a.waits, s)
		a.mu.Unlock()
		if c == nil {
			return strings.HasPrefix(s, quotaID) // it came too late
		}
		var m quotaAnswer
		if err := json.Unmarshal(line, &m); err != nil {
			m.Error = &struct {
				Code    int
				Message string
			}{Message: "it could not be read"}
		}
		c <- m
		return true
	}
	return false
}

// errNoQuota means that the agent can't tell what is left.
var errNoQuota = errors.New("the agent does not tell the quota")

func (p *process) quota(ctx context.Context) (Quota, error) {
	a := p.aside
	a.mu.Lock()
	if !a.can {
		a.mu.Unlock()
		return Quota{}, errNoQuota
	}
	a.asked++
	id := fmt.Sprint(quotaID, a.asked)
	c := make(chan quotaAnswer, 1)
	a.waits[id] = c
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.waits, id)
		a.mu.Unlock()
	}()
	if _, err := fmt.Fprintf(p.stdin, `{"jsonrpc":"2.0","id":%q,"method":"quota/status","params":{}}`+"\n", id); err != nil {
		return Quota{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, quotaWait)
	defer cancel()
	select {
	case m := <-c:
		if m.Error != nil {
			return Quota{}, errors.New(m.Error.Message)
		}
		return m.Result, nil
	case <-p.conn.Done():
		return Quota{}, errors.New("it ended")
	case <-ctx.Done():
		return Quota{}, errors.New("it did not answer")
	}
}

func signFirst(t *thread, err error, m *Manager) error {
	var need *acp.RequestError
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.head.Status == SignIn || (errors.As(err, &need) && need.Code == -32000) {
		return Refused("Sign in first. Then weft can ask what is left.")
	}
	return Refused("The agent could not start: " + plain(err))
}

// reached says which limit is reached now, or "".
func (q *Quota) reached(now time.Time) string {
	if q == nil {
		return ""
	}
	for _, p := range q.Pools {
		for _, x := range p.Meters {
			if x.Status != "exceeded" {
				continue
			}
			name := x.Label
			if name == "" {
				name = "limit"
			}
			text := "Your " + name + " is reached."
			if at, err := time.Parse(time.RFC3339, x.Resets); err == nil {
				if !at.After(now) {
					continue
				}
				at = at.In(now.Location())
				if at.Format(time.DateOnly) == now.Format(time.DateOnly) {
					text += " It starts anew at " + at.Format("15:04") + "."
				} else {
					text += " It starts anew on " + at.Format("Monday, 2 January, 15:04") + "."
				}
			}
			return text
		}
	}
	return ""
}

// Quota asks the provider, through the agent of a thread, what is left. told is false if this agent can't say it.
func (m *Manager) Quota(ctx context.Context, id string) (told bool, err error) {
	if err := m.ready(ctx, id); err != nil {
		return false, err
	}
	m.mu.Lock()
	t, err := m.find(id)
	m.mu.Unlock()
	if err != nil {
		return false, err
	}
	if err := m.connect(t); err != nil {
		return false, signFirst(t, err, m)
	}
	m.mu.Lock()
	p := t.proc
	m.mu.Unlock()
	if p == nil {
		return false, Refused("The agent is not connected.")
	}
	q, err := p.quota(ctx)
	if errors.Is(err, errNoQuota) {
		return false, nil
	}
	if err != nil {
		return false, Refused("The agent could not say what is left: " + plain(err))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t.head.Quota = &q
	m.headChanged(t)
	return true, nil
}

func (c *client) quotaTold(q Quota) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	c.t.head.Quota = &q
	c.m.headChanged(c.t)
}
