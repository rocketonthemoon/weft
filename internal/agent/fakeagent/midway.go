package fakeagent

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"

	acp "github.com/coder/acp-go-sdk"
)

// midway is what it got while it works.
type midway struct {
	sync.Mutex
	works bool
	lines []string
}

func (a *Agent) begin() {
	a.mid.Lock()
	defer a.mid.Unlock()
	a.mid.works, a.mid.lines = true, nil
}

// read gives what it got. last: if that is nothing, its work is over.
func (a *Agent) read(last bool) []string {
	a.mid.Lock()
	defer a.mid.Unlock()
	lines := a.mid.lines
	a.mid.lines = nil
	if last && len(lines) == 0 {
		a.mid.works = false
	}
	return lines
}

// HandleExtensionMethod implements acp.ExtensionMethodHandler, as the agents do it that take messages while they work.
func (a *Agent) HandleExtensionMethod(_ context.Context, method string, params json.RawMessage) (any, error) {
	if method != "_session/steering" || os.Getenv("FAKE_STEER") == "" {
		return nil, acp.NewMethodNotFound(method)
	}
	var r struct{ Prompt []acp.ContentBlock }
	if err := json.Unmarshal(params, &r); err != nil {
		return nil, acp.NewInvalidParams(nil)
	}
	a.mid.Lock()
	defer a.mid.Unlock()
	if !a.mid.works {
		return map[string]string{"outcome": "promptRequired"}, nil
	}
	if os.Getenv("FAKE_STEER") == "no" {
		return map[string]string{"outcome": "failed"}, nil
	}
	a.mid.lines = append(a.mid.lines, strings.Split(r.Prompt[0].Text.Text, "\n")...)
	return map[string]string{"outcome": "injected"}, nil
}
