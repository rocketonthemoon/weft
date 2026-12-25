package fakeagent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"

	acp "github.com/coder/acp-go-sdk"
)

func (a *Agent) take(list []acp.McpServer) {
	if len(list) > 0 {
		a.weft = &list[0]
	}
}

var given = regexp.MustCompile(`id "([A-Z0-9]+)"`)

// use uses a tool the way that agents do: it says hello, then calls it.
func (a *Agent) use(ctx context.Context, name, input string) (text string, ok bool) {
	if a.weft == nil {
		return "no tools", false
	}
	if input == "" {
		input = "{}"
	}
	input = strings.ReplaceAll(input, "*", a.last)
	hello := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"fake","version":"1"}}}`
	params, _ := json.Marshal(map[string]any{"name": name, "arguments": json.RawMessage(input)})
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":` + string(params) + `}`
	var out []byte
	var err error
	if a.weft.Http != nil {
		if _, err = a.post(ctx, hello); err == nil {
			out, err = a.post(ctx, call)
		}
	} else {
		out, err = a.pipe(ctx, hello, call)
	}
	if err != nil {
		return "no: " + err.Error(), false
	}
	var r struct {
		Result struct {
			IsError bool
			Content []struct{ Type, Text, Data string }
		}
		Error *struct{ Message string }
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return "no: " + err.Error() + " " + string(out), false
	}
	if r.Error != nil {
		return "no: " + r.Error.Message, false
	}
	for _, c := range r.Result.Content {
		text += c.Text
		if c.Type == "image" {
			text += "picture " + c.Data
			if f := os.Getenv("FAKE_PICTURE"); f != "" {
				_ = os.WriteFile(f, []byte(c.Data), 0o600)
				text = "picture"
			}
		}
	}
	if m := given.FindStringSubmatch(text); m != nil {
		a.last = m[1]
	}
	if r.Result.IsError {
		text = "no: " + text
	}
	return text, !r.Result.IsError
}

func (a *Agent) post(ctx context.Context, body string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, a.weft.Http.Url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	for _, h := range a.weft.Http.Headers {
		r.Header.Set(h.Name, h.Value)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	return io.ReadAll(res.Body)
}

func (a *Agent) pipe(ctx context.Context, hello, call string) ([]byte, error) {
	s := a.weft.Stdio
	cmd := exec.CommandContext(ctx, s.Command, s.Args...)
	cmd.Env = os.Environ()
	for _, e := range s.Env {
		cmd.Env = append(cmd.Env, e.Name+"="+e.Value)
	}
	cmd.Stdin, cmd.Stderr = strings.NewReader(hello+"\n"+call+"\n"), os.Stderr
	out, err := cmd.Output()
	r := bufio.NewScanner(bytes.NewReader(out))
	r.Buffer(nil, 32<<20)
	for r.Scan() {
		if bytes.Contains(r.Bytes(), []byte(`"id":2`)) {
			return bytes.Clone(r.Bytes()), nil
		}
	}
	return out, err
}
