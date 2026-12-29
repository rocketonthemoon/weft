// Package tools speaks the part of the Model Context Protocol that an agent needs to use weft's tools: it says which
// there are and calls them. Every request gets one answer, so nothing has to be remembered between them.
package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// Tool is something that an agent can do in weft.
type Tool struct {
	Name    string
	About   string // for the agent
	Looks   bool   // it changes nothing, so an agent can use several at the same time
	Risky   bool
	Outside bool // it only looks, but out of this computer
	Off     bool // the person turned it off: it is not offered
	Input   map[string]any
	Do      func(ctx context.Context, input json.RawMessage) (Result, error)
}

// Result is what the agent gets back.
type Result struct {
	Text string
	PNG  []byte
	PNGs [][]byte
}

// Mistake is an error that the agent is told in words.
type Mistake string

func (m Mistake) Error() string { return string(m) }

var versions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// Answer answers one message of an agent. It gives nil for a message that needs no answer.
func Answer(ctx context.Context, body []byte, version, about string, list []Tool) []byte {
	reply := func(id json.RawMessage, key string, v any) []byte {
		if id == nil {
			id = json.RawMessage("null")
		}
		b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, key: v})
		if err != nil {
			return nil
		}
		return b
	}
	fail := func(id json.RawMessage, code int, text string) []byte {
		return reply(id, "error", map[string]any{"code": code, "message": text})
	}
	var r request
	if json.Unmarshal(body, &r) != nil {
		return fail(nil, -32700, "This is not one JSON message.")
	}
	if len(r.ID) == 0 || string(r.ID) == "null" {
		return nil
	}
	switch r.Method {
	case "initialize":
		var in struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(r.Params, &in)
		if !slices.Contains(versions, in.ProtocolVersion) {
			in.ProtocolVersion = versions[0]
		}
		return reply(r.ID, "result", map[string]any{
			"protocolVersion": in.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "weft", "version": version}, "instructions": about,
		})
	case "ping":
		return reply(r.ID, "result", map[string]any{})
	case "tools/list":
		out := []map[string]any{}
		for _, t := range list {
			if t.Off {
				continue
			}
			out = append(out, map[string]any{"name": t.Name, "description": t.About, "inputSchema": t.Input,
				"annotations": map[string]any{"readOnlyHint": t.Looks || t.Outside, "destructiveHint": t.Risky && !t.Outside, "openWorldHint": t.Outside}})
		}
		return reply(r.ID, "result", map[string]any{"tools": out})
	case "tools/call":
		var in struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(r.Params, &in) != nil {
			return fail(r.ID, -32602, "The parameters can't be read.")
		}
		i := slices.IndexFunc(list, func(t Tool) bool { return t.Name == in.Name })
		if i < 0 {
			return fail(r.ID, -32602, "There is no tool "+in.Name+".")
		}
		if len(in.Arguments) == 0 || string(in.Arguments) == "null" {
			in.Arguments = json.RawMessage("{}")
		}
		var res Result
		err := error(Mistake("The person turned this off in this project. Do not try to do it in another way."))
		if !list[i].Off { // an agent can still have the list from before
			res, err = list[i].Do(ctx, in.Arguments)
		}
		if err != nil {
			res.Text = err.Error()
		}
		images := res.PNGs
		if len(images) == 0 && res.PNG != nil {
			images = [][]byte{res.PNG}
		}
		content := []map[string]any{}
		if res.Text != "" || len(images) == 0 {
			content = append(content, map[string]any{"type": "text", "text": res.Text})
		}
		for _, img := range images {
			content = append(content, map[string]any{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(img)})
		}
		return reply(r.ID, "result", map[string]any{"content": content, "isError": err != nil})
	}
	return fail(r.ID, -32601, "weft does not know "+r.Method+".")
}

// Read puts the input of a tool into v, a pointer to a struct. What the tool does not know is a mistake.
func Read(input json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(input))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return Mistake("The input does not fit this tool: " + strings.TrimPrefix(err.Error(), "json: "))
	}
	return fits(reflect.ValueOf(v).Elem())
}

func fits(s reflect.Value) error {
	for i := range s.NumField() {
		f := s.Type().Field(i)
		name, extra, _ := strings.Cut(f.Tag.Get("json"), ",")
		if extra == "" && s.Field(i).IsZero() && f.Type.Kind() != reflect.Bool {
			return Mistake("The input needs " + name + ".")
		}
		if one := f.Tag.Get("one"); one != "" && !s.Field(i).IsZero() {
			v := s.Field(i)
			for v.Kind() == reflect.Pointer {
				v = v.Elem()
			}
			if !slices.Contains(strings.Split(one, "|"), v.String()) {
				return Mistake(name + " has to be one of " + strings.ReplaceAll(one, "|", ", ") + ".")
			}
		}
		if f.Type.Kind() == reflect.Slice && f.Type.Elem().Kind() == reflect.Struct {
			for n := range s.Field(i).Len() {
				if err := fits(s.Field(i).Index(n)); err != nil {
					return Mistake(fmt.Sprintf("%s, number %d: %s", name, n+1, err))
				}
			}
		}
	}
	return nil
}

// Schema describes a struct for the agent. Its fields say in their tags what they are: json (omitempty if it can be
// left out), about, and one for the values it can have.
func Schema(v any) map[string]any { return schema(reflect.TypeOf(v)) }

func schema(t reflect.Type) map[string]any {
	props, need := map[string]any{}, []string{}
	for i := range t.NumField() {
		f := t.Field(i)
		name, extra, _ := strings.Cut(f.Tag.Get("json"), ",")
		p := map[string]any{}
		if about := f.Tag.Get("about"); about != "" {
			p["description"] = about
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch ft.Kind() {
		case reflect.String:
			p["type"] = "string"
		case reflect.Int:
			p["type"] = "integer"
		case reflect.Bool:
			p["type"] = "boolean"
		case reflect.Slice:
			p["type"], p["items"] = "array", map[string]any{"type": "string"}
			if ft.Elem().Kind() == reflect.Struct {
				p["items"] = schema(ft.Elem())
			}
		default:
			panic(fmt.Sprintf("tools: no schema for %s", f.Type))
		}
		if one := f.Tag.Get("one"); one != "" {
			p["enum"] = strings.Split(one, "|")
		}
		props[name] = p
		if extra == "" {
			need = append(need, name)
		}
	}
	return map[string]any{"type": "object", "properties": props, "required": need, "additionalProperties": false}
}

// Bridge is for agents that can only start a program: it passes the lines of in on to weft and writes the answers.
func Bridge(in io.Reader, out io.Writer, address, key string) error {
	if address == "" || key == "" {
		return errors.New("weft starts this for an agent; it does nothing by itself")
	}
	client := &http.Client{Transport: &http.Transport{}} // no proxy: weft is on this computer
	var one sync.Mutex
	var open sync.WaitGroup
	defer open.Wait()
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			open.Go(func() {
				got, perr := post(client, address, key, line)
				var q request
				if perr != nil && json.Unmarshal(line, &q) == nil && len(q.ID) > 0 {
					got, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": q.ID, "error": map[string]any{"code": -32000, "message": perr.Error()}})
				}
				if got = bytes.TrimSpace(got); len(got) > 0 {
					one.Lock()
					defer one.Unlock()
					_, _ = out.Write(append(got, '\n'))
				}
			})
		}
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
	}
}

func post(client *http.Client, address, key string, line []byte) ([]byte, error) {
	q, err := http.NewRequest(http.MethodPost, address, bytes.NewReader(line))
	if err != nil {
		return nil, err
	}
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Authorization", "Bearer "+key)
	res, err := client.Do(q)
	if err != nil {
		return nil, errors.New("weft does not answer. It may have been closed")
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		return nil, errors.New("weft refused: " + strings.TrimSpace(string(b)))
	}
	return b, nil
}
