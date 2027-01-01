package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnswerErrorDropsPNG(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G'}
	list := []Tool{
		{
			Name: "fail_with_png",
			Do: func(context.Context, json.RawMessage) (Result, error) {
				return Result{Text: "partial", PNG: png}, Mistake("boom")
			},
		},
		{
			Name: "ok_with_png",
			Do: func(context.Context, json.RawMessage) (Result, error) {
				return Result{Text: "ok", PNG: png}, nil
			},
		},
	}

	var failResp struct {
		Result struct {
			IsError bool             `json:"isError"`
			Content []map[string]any `json:"content"`
		} `json:"result"`
	}
	raw := Answer(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fail_with_png","arguments":{}}}`), "1", "about", list)
	if err := json.Unmarshal(raw, &failResp); err != nil {
		t.Fatal(err)
	}
	if !failResp.Result.IsError {
		t.Fatalf("want isError=true, got %s", raw)
	}
	if len(failResp.Result.Content) != 1 || failResp.Result.Content[0]["type"] != "text" || failResp.Result.Content[0]["text"] != "boom" {
		t.Fatalf("unexpected error content: %+v", failResp.Result.Content)
	}

	var okResp struct {
		Result struct {
			IsError bool             `json:"isError"`
			Content []map[string]any `json:"content"`
		} `json:"result"`
	}
	raw = Answer(t.Context(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ok_with_png","arguments":{}}}`), "1", "about", list)
	if err := json.Unmarshal(raw, &okResp); err != nil {
		t.Fatal(err)
	}
	if okResp.Result.IsError {
		t.Fatalf("want isError=false, got %s", raw)
	}
	if len(okResp.Result.Content) != 2 || okResp.Result.Content[1]["type"] != "image" || okResp.Result.Content[1]["mimeType"] != "image/png" || okResp.Result.Content[1]["data"] != base64.StdEncoding.EncodeToString(png) {
		t.Fatalf("unexpected ok content: %+v", okResp.Result.Content)
	}

	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}
	jpegList := []Tool{{
		Name: "ok_with_jpeg",
		Do: func(context.Context, json.RawMessage) (Result, error) {
			return Result{Text: "motion", PNG: jpeg}, nil
		},
	}}
	raw = Answer(t.Context(), []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ok_with_jpeg","arguments":{}}}`), "1", "about", jpegList)
	var jpegResp struct {
		Result struct {
			IsError bool             `json:"isError"`
			Content []map[string]any `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &jpegResp); err != nil {
		t.Fatal(err)
	}
	if jpegResp.Result.IsError || len(jpegResp.Result.Content) != 2 || jpegResp.Result.Content[1]["mimeType"] != "image/jpeg" {
		t.Fatalf("unexpected jpeg content: %+v", jpegResp.Result.Content)
	}
}

func TestAnswerIgnoresNotifications(t *testing.T) {
	for _, msg := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`,
	} {
		if got := Answer(t.Context(), []byte(msg), "1", "about", nil); got != nil {
			t.Errorf("for %s: want nil, got %s", msg, got)
		}
	}
}

func TestAnswerRejectsUnknownField(t *testing.T) {
	type input struct {
		Name string `json:"name"`
	}
	list := []Tool{{
		Name: "greet",
		Do: func(_ context.Context, raw json.RawMessage) (Result, error) {
			var in input
			if err := Read(raw, &in); err != nil {
				return Result{}, err
			}
			return Result{Text: "hi " + in.Name}, nil
		},
	}}
	raw := Answer(t.Context(), []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"greet","arguments":{"name":"a","extra":1}}}`), "1", "about", list)
	var resp struct {
		Result struct {
			IsError bool             `json:"isError"`
			Content []map[string]any `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Result.IsError {
		t.Fatalf("want isError=true, got %s", raw)
	}
	if text, _ := resp.Result.Content[0]["text"].(string); !strings.Contains(text, "unknown field") {
		t.Fatalf("unexpected error text: %q", text)
	}
}

func TestReadFitsRequiredZeroAndNestedStructs(t *testing.T) {
	type inner struct {
		Count int    `json:"count"`
		Label string `json:"label"`
	}
	type outer struct {
		Index int   `json:"index"`
		Flag  bool  `json:"flag"`
		Req   inner `json:"req"`
		Opt   inner `json:"opt,omitempty"`
		Items []struct {
			Port int `json:"port"`
		} `json:"items,omitempty"`
	}

	var got outer
	if err := Read(json.RawMessage(`{"index":0,"flag":false,"req":{"count":0,"label":"ok"},"items":[{"port":0}]}`), &got); err != nil {
		t.Fatalf("valid zero values rejected: %v", err)
	}
	if got.Index != 0 || got.Flag || got.Req.Count != 0 || got.Req.Label != "ok" {
		t.Fatalf("unexpected decoded struct: %+v", got)
	}

	cases := []struct {
		name string
		json string
		want string
	}{
		{"missing required int", `{"flag":false,"req":{"count":0,"label":"ok"}}`, "needs index"},
		{"null required int", `{"index":null,"flag":false,"req":{"count":0,"label":"ok"}}`, "needs index"},
		{"missing required bool", `{"index":0,"req":{"count":0,"label":"ok"}}`, "needs flag"},
		{"missing required nested struct", `{"index":0,"flag":false}`, "needs req"},
		{"missing field inside required nested struct", `{"index":0,"flag":false,"req":{"count":0}}`, "req: The input needs label"},
		{"missing field inside optional nested struct", `{"index":0,"flag":false,"req":{"count":0,"label":"ok"},"opt":{"count":1}}`, "opt: The input needs label"},
		{"missing int inside slice element", `{"index":0,"flag":false,"req":{"count":0,"label":"ok"},"items":[{}]}`, "items, number 1: The input needs port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var v outer
			err := Read(json.RawMessage(tc.json), &v)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSchema(t *testing.T) {
	type item struct {
		ID int `json:"id" about:"item id"`
	}
	type spec struct {
		Mode  string   `json:"mode" about:"which mode" one:"fast|safe"`
		Count int      `json:"count,omitempty"`
		Rate  *float64 `json:"rate,omitempty"`
		Dry   bool     `json:"dry,omitempty"`
		Tags  []string `json:"tags,omitempty"`
		Items []item   `json:"items"`
	}
	s := Schema(spec{})
	if s["type"] != "object" || s["additionalProperties"] != false {
		t.Fatalf("unexpected top-level schema: %+v", s)
	}
	req := s["required"].([]string)
	if len(req) != 2 || req[0] != "mode" || req[1] != "items" {
		t.Fatalf("unexpected required: %+v", req)
	}
	props := s["properties"].(map[string]any)
	mode := props["mode"].(map[string]any)
	if mode["type"] != "string" || mode["description"] != "which mode" {
		t.Fatalf("unexpected mode schema: %+v", mode)
	}
	if enum := mode["enum"].([]string); len(enum) != 2 || enum[0] != "fast" || enum[1] != "safe" {
		t.Fatalf("unexpected enum: %+v", enum)
	}
	if props["count"].(map[string]any)["type"] != "integer" {
		t.Fatalf("unexpected count schema: %+v", props["count"])
	}
	if props["rate"].(map[string]any)["type"] != "number" {
		t.Fatalf("unexpected rate schema: %+v", props["rate"])
	}
	if props["dry"].(map[string]any)["type"] != "boolean" {
		t.Fatalf("unexpected dry schema: %+v", props["dry"])
	}
	if props["tags"].(map[string]any)["items"].(map[string]any)["type"] != "string" {
		t.Fatalf("unexpected tags schema: %+v", props["tags"])
	}
	itemSchema := props["items"].(map[string]any)["items"].(map[string]any)
	if itemSchema["type"] != "object" || itemSchema["properties"].(map[string]any)["id"].(map[string]any)["type"] != "integer" {
		t.Fatalf("unexpected items schema: %+v", itemSchema)
	}
}

func TestBridgeNotificationsAndLineLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()

	var out bytes.Buffer
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":7,"method":"ping"}`,
		"",
	}, "\n")
	if err := bridge(strings.NewReader(in), &out, srv.URL, "secret", 1024); err != nil {
		t.Fatalf("bridge returned unexpected error: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("want exactly 1 reply (notifications ignored), got %d: %q", len(lines), out.String())
	}
	var resp struct {
		ID    int            `json:"id"`
		Error map[string]any `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.ID != 7 || resp.Error == nil {
		t.Fatalf("unexpected error reply: %+v", resp)
	}

	out.Reset()
	oversized := strings.Repeat("a", 200) + "\n"
	if err := bridge(strings.NewReader(oversized), &out, srv.URL, "secret", 100); err == nil {
		t.Fatal("want error for oversized line, got nil")
	}
	if out.Len() != 0 {
		t.Fatalf("expected no output for oversized line, got %q", out.String())
	}
}

func TestAnswerToolMetaAndBridgePreservation(t *testing.T) {
	list := []Tool{
		{Name: "hot", About: "hot tool", Input: Schema(struct{}{}), Meta: map[string]any{"anthropic/alwaysLoad": true}},
		{Name: "cold", About: "cold tool", Input: Schema(struct{}{})},
	}
	raw := Answer(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`), "1", "about", list)
	var resp struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Result.Tools) != 2 {
		t.Fatalf("want 2 tools, got %d", len(resp.Result.Tools))
	}
	hotMeta, ok := resp.Result.Tools[0]["_meta"].(map[string]any)
	if !ok || hotMeta["anthropic/alwaysLoad"] != true {
		t.Fatalf("hot tool missing alwaysLoad _meta: %+v", resp.Result.Tools[0])
	}
	if _, hasMeta := resp.Result.Tools[1]["_meta"]; hasMeta {
		t.Fatalf("cold tool must omit _meta, got %+v", resp.Result.Tools[1])
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(Answer(r.Context(), buf.Bytes(), "1", "about", list))
	}))
	defer srv.Close()

	var out bytes.Buffer
	if err := Bridge(strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n"), &out, srv.URL, "secret"); err != nil {
		t.Fatal(err)
	}
	var bridged struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &bridged); err != nil {
		t.Fatalf("bad bridged JSON %q: %v", out.String(), err)
	}
	bMeta, ok := bridged.Result.Tools[0]["_meta"].(map[string]any)
	if !ok || bMeta["anthropic/alwaysLoad"] != true {
		t.Fatalf("bridge dropped _meta: %+v", bridged.Result.Tools[0])
	}
	if _, hasMeta := bridged.Result.Tools[1]["_meta"]; hasMeta {
		t.Fatalf("bridge added _meta to cold tool: %+v", bridged.Result.Tools[1])
	}
}
