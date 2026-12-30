package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// CheckTailscale inspects local Tailscale state read-only using `tailscale status --json`.
// It never runs privileged or mutating Tailscale commands.
func CheckTailscale(ctx context.Context, port int) TailscaleStatus {
	if port <= 0 {
		port = DefaultPort
	}
	st := TailscaleStatus{
		ServeCmd: fmt.Sprintf("tailscale serve --bg http://127.0.0.1:%d", port),
	}
	bin, err := exec.LookPath("tailscale")
	if err != nil {
		return st
	}
	st.Installed = true
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, bin, "status", "--json").Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			st.Installed = false
		}
		return st
	}
	var parsed struct {
		BackendState string `json:"BackendState"`
		Self         struct {
			DNSName  string `json:"DNSName"`
			HostName string `json:"HostName"`
		} `json:"Self"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return st
	}
	st.Running = strings.EqualFold(parsed.BackendState, "Running")
	dns := strings.TrimSuffix(strings.TrimSpace(parsed.Self.DNSName), ".")
	if dns != "" {
		st.Hostname = dns
		if st.Running {
			st.URL = "https://" + dns
		}
	} else if h := strings.TrimSpace(parsed.Self.HostName); h != "" {
		st.Hostname = h
	}
	return st
}
