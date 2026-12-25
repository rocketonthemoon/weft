package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/rocketonthemoon/weft/internal/term"
)

// process is a running agent with the connection to it.
type process struct {
	conn  *acp.ClientSideConnection
	init  acp.InitializeResponse
	group *term.Group
	gone  chan struct{}
	stdin io.Closer

	mu   sync.Mutex
	said []byte // the end of what it wrote to its error output
}

const startWait = 90 * time.Second // the first start may download it

func environment(c Config, secret func(id, name string) (string, error)) ([]string, error) {
	env := term.BrowserEnv() // it opens the page where the person signs in
	for k, v := range c.Env {
		env = append(env, k+"="+v)
	}
	for _, name := range c.Secrets {
		v, err := secret(c.ID, name)
		if err != nil {
			return nil, fmt.Errorf("the saved value of %s can't be read from the system's key store: %w", name, err)
		}
		env = append(env, name+"="+v)
	}
	// weft's tools are on this computer: an agent that uses a proxy must not send them there.
	proxy, not := false, ""
	for _, v := range env {
		k, v, _ := strings.Cut(v, "=")
		switch strings.ToUpper(k) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY":
			proxy = proxy || v != ""
		case "NO_PROXY":
			not = v + ","
		}
	}
	if proxy {
		env = append(env, "NO_PROXY="+not+"127.0.0.1,localhost", "no_proxy="+not+"127.0.0.1,localhost")
	}
	return env, nil
}

func launch(ctx context.Context, c Config, dir string, env []string, client acp.Client) (*process, error) {
	bin, err := term.Find(c.Command, env)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, c.Args...)
	cmd.Dir, cmd.Env = dir, env
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &process{gone: make(chan struct{}), stdin: in}
	cmd.Stderr = p
	cmd.WaitDelay = 2 * time.Second
	if p.group, err = term.StartGroup(cmd); err != nil {
		return nil, err
	}
	paced := newPace(client, out)
	p.conn = acp.NewClientSideConnection(paced, in, paced)
	go func() {
		<-p.conn.Done() // it closed its output: read everything before Wait closes the pipe
		p.group.Ask()
		late := time.AfterFunc(3*time.Second, p.group.Kill)
		_ = cmd.Wait()
		late.Stop()
		p.group.Kill()
		p.group.Close()
		close(p.gone)
	}()
	ctx, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()
	p.init, err = p.conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo:      &acp.Implementation{Name: "weft", Title: acp.Ptr("weft"), Version: "0.4.0"},
		ClientCapabilities: acp.ClientCapabilities{
			Auth:     acp.AuthCapabilities{Terminal: true},
			Fs:       acp.FileSystemCapabilities{ReadTextFile: true, WriteTextFile: true},
			Terminal: true,
		},
	})
	if err == nil && p.init.ProtocolVersion != acp.ProtocolVersionNumber {
		err = fmt.Errorf("it speaks version %d of the protocol, weft speaks version %d", p.init.ProtocolVersion, acp.ProtocolVersionNumber)
	}
	if err != nil {
		p.stop()
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.New("it did not answer")
		}
		return nil, p.explain(err)
	}
	return p, nil
}

// Write takes what the agent writes to its error output.
func (p *process) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.said = append(p.said, b...)
	if len(p.said) > 8<<10 {
		p.said = append([]byte(nil), p.said[len(p.said)-4<<10:]...)
	}
	return len(b), nil
}

// explain adds the last words of an agent that has ended.
func (p *process) explain(err error) error {
	select {
	case <-p.gone:
	default:
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := strings.TrimSpace(string(p.said)); s != "" {
		lines := strings.Split(s, "\n")
		return fmt.Errorf("it ended: %s", strings.Join(lines[max(0, len(lines)-6):], "\n"))
	}
	return errors.New("it ended without saying why")
}

func (p *process) stop() {
	_ = p.stdin.Close()
	select {
	case <-p.gone:
		return
	case <-time.After(300 * time.Millisecond):
	}
	p.group.Ask()
	select {
	case <-p.gone:
	case <-time.After(3 * time.Second):
		p.group.Kill()
		select {
		case <-p.gone:
		case <-time.After(3 * time.Second): // nothing more can be done
		}
	}
}
