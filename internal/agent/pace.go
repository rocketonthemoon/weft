package agent

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

const (
	mostAhead = 512              // updates that are read and not handled yet
	paceWait  = 10 * time.Second // without any being handled
)

var update = []byte(`"session/update"`)

// pace reads what an agent says only as fast as weft handles it. The connection keeps 1024 updates in a queue and ends
// when there are more. An agent that tells a long thread again, or says much while weft is busy, would be cut off.
type pace struct {
	acp.Client
	from *bufio.Reader

	mu     sync.Mutex
	ahead  int
	moved  chan struct{} // something was handled
	inside bool          // of a line that was counted; only Read uses it
}

func newPace(client acp.Client, from io.Reader) *pace {
	return &pace{Client: client, from: bufio.NewReaderSize(from, 64<<10), moved: make(chan struct{}, 1)}
}

// SessionUpdate implements acp.Client.
func (p *pace) SessionUpdate(ctx context.Context, n acp.SessionNotification) error {
	defer func() {
		p.mu.Lock()
		p.ahead = max(0, p.ahead-1)
		p.mu.Unlock()
		select {
		case p.moved <- struct{}{}:
		default:
		}
	}()
	return p.Client.SessionUpdate(ctx, n)
}

// Read gives at most one line, one message, at a time.
func (p *pace) Read(b []byte) (int, error) {
	p.wait()
	if _, err := p.from.Peek(1); err != nil {
		return 0, err
	}
	some, _ := p.from.Peek(min(len(b), p.from.Buffered()))
	end := bytes.IndexByte(some, '\n')
	if end >= 0 {
		some = some[:end+1]
	}
	if !p.inside && bytes.Contains(some, update) {
		p.inside = true
		p.mu.Lock()
		p.ahead++
		p.mu.Unlock()
	}
	if end >= 0 {
		p.inside = false
	}
	n := copy(b, some)
	_, err := p.from.Discard(n)
	return n, err
}

func (p *pace) wait() {
	for {
		p.mu.Lock()
		over := p.ahead >= mostAhead
		p.mu.Unlock()
		if !over {
			return
		}
		select {
		case <-p.moved:
		case <-time.After(paceWait): // these were no updates after all
			p.mu.Lock()
			p.ahead = 0
			p.mu.Unlock()
		}
	}
}
