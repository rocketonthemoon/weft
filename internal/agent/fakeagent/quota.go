package fakeagent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"
	"time"
)

// quota is the part of the protocol that the library does not have yet. With FAKE_QUOTA the agent tells what is left.
var quota struct {
	sync.Mutex
	out  io.Writer
	said string // a percentage, "none" or "broken"
}

type whole struct{ io.Writer }

func (w whole) Write(b []byte) (int, error) {
	quota.Lock()
	defer quota.Unlock()
	if _, err := w.Writer.Write(bytes.Replace(b, []byte(`"agentCapabilities":{`), []byte(`"agentCapabilities":{"quota":{},`), 1)); err != nil {
		return 0, err
	}
	return len(b), nil
}

func withQuota() (io.Writer, io.Reader) {
	quota.said = os.Getenv("FAKE_QUOTA")
	if quota.said == "" {
		return os.Stdout, os.Stdin
	}
	quota.out = whole{os.Stdout}
	r, w := io.Pipe()
	go func() {
		in := bufio.NewReader(os.Stdin)
		for {
			line, err := in.ReadBytes('\n')
			if err != nil {
				_ = w.CloseWithError(err)
				return
			}
			var m struct {
				ID     json.RawMessage
				Method string
			}
			if json.Unmarshal(line, &m) == nil && m.Method == "quota/status" {
				quota.Lock()
				said := quota.said
				quota.Unlock()
				if said == "broken" {
					_, _ = fmt.Fprintf(quota.out, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32603,"message":"The provider did not answer"}}`+"\n", m.ID)
				} else {
					_, _ = fmt.Fprintf(quota.out, `{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", m.ID, snapshot(said))
				}
				continue
			}
			_, _ = w.Write(line)
		}
	}()
	return quota.out, r
}

func snapshot(said string) string {
	if said == "none" {
		return `{"pools":[]}`
	}
	percent, _ := strconv.Atoi(said)
	state, status := "available", "ok"
	if percent >= 100 {
		state, status = "exhausted", "exceeded"
	} else if percent >= 90 {
		status = "warning"
	}
	at := func(d time.Duration) string { return time.Now().Add(d).Truncate(time.Minute).Format(time.RFC3339) }
	return fmt.Sprintf(`{"pools":[{"poolId":"plan","label":"Plan usage","url":"https://example.com/usage","state":%q,"meters":[`+
		`{"meterId":"five_hour","label":"5-hour limit","usedPercent":%d,"window":"PT5H","resetsAt":%q,"status":%q},`+
		`{"meterId":"seven_day","label":"Weekly limit","usedPercent":64,"window":"P7D","resetsAt":%q}]},`+
		`{"poolId":"extra","label":"Extra usage","meters":[{"meterId":"cap","label":"Monthly spend limit","used":12.4,"limit":50,"unit":"USD","usedPercent":24.8}]}]}`,
		state, percent, at(2*time.Hour), status, at(75*time.Hour))
}

func tellQuota(said string) {
	quota.Lock()
	quota.said = said
	quota.Unlock()
	if quota.out != nil && said != "broken" {
		_, _ = fmt.Fprintf(quota.out, `{"jsonrpc":"2.0","method":"quota/status_update","params":%s}`+"\n", snapshot(said))
	}
}
