package agent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/zalando/go-keyring"
)

// Agents are the agents that the person added. weft brings none, and a project can't add one.
type Agents struct {
	Store *store.Store

	mu   sync.Mutex
	revs map[string]int
}

// Rev counts the changes to how an agent is started. One that runs since before the last one is started again.
func (a *Agents) Rev(id string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.revs[id]
}

const (
	keyService   = "weft agents"
	defaultAgent = "agent.default"
)

var variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// List returns them, the first added first.
func (a *Agents) List(ctx context.Context) ([]Config, error) {
	texts, err := a.Store.Agents(ctx)
	if err != nil {
		return nil, err
	}
	out := []Config{}
	for _, s := range texts {
		var c Config
		if err := json.Unmarshal([]byte(s), &c); err != nil {
			log.Printf("[weft] an agent's settings can't be read: %v", err)
			continue // the others still work
		}
		out = append(out, c)
	}
	return out, nil
}

// Get finds an agent.
func (a *Agents) Get(id string) (Config, error) {
	list, err := a.List(context.Background())
	if err != nil {
		return Config{}, err
	}
	if i := slices.IndexFunc(list, func(c Config) bool { return c.ID == id }); i >= 0 {
		return list[i], nil
	}
	return Config{}, Refused("This thread's agent was removed. Add it again in the agent settings, or start a new thread.")
}

// Secret reads a value from the system's key store.
func (a *Agents) Secret(id, name string) (string, error) { return keyring.Get(keyService, id+"/"+name) }

// Save adds an agent, or changes it if c has an ID. values are new values of secrets; the others stay as they are.
func (a *Agents) Save(ctx context.Context, c Config, values map[string]string) (Config, error) {
	c.Name, c.Command = strings.TrimSpace(c.Name), strings.TrimSpace(c.Command)
	if c.Name == "" || c.Command == "" {
		return c, Refused("An agent needs a name and a command.")
	}
	for name := range c.Env {
		if !variable.MatchString(name) {
			return c, Refused(name + " can't be the name of a variable.")
		}
	}
	for _, name := range c.Secrets {
		if !variable.MatchString(name) {
			return c, Refused(name + " can't be the name of a variable.")
		}
	}
	var old Config
	if c.ID == "" {
		c.ID = rand.Text()
	} else {
		var err error
		if old, err = a.Get(c.ID); err != nil {
			return c, err
		}
	}
	for _, name := range c.Secrets {
		v, ok := values[name]
		if !ok || v == "" {
			if slices.Contains(old.Secrets, name) {
				continue
			}
			return c, Refused("Give a value for " + name + ".")
		}
		if err := keyring.Set(keyService, c.ID+"/"+name, v); err != nil {
			return c, Refused("The system's key store did not take the value of " + name + ": " + err.Error())
		}
	}
	for _, name := range old.Secrets {
		if !slices.Contains(c.Secrets, name) {
			_ = keyring.Delete(keyService, c.ID+"/"+name)
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	if err := a.Store.SaveAgent(ctx, c.ID, string(b)); err != nil {
		return c, err
	}
	given := slices.ContainsFunc(c.Secrets, func(name string) bool { return values[name] != "" })
	if given || old.Command != c.Command || !slices.Equal(old.Args, c.Args) || !maps.Equal(old.Env, c.Env) || !slices.Equal(old.Secrets, c.Secrets) {
		a.mu.Lock()
		if a.revs == nil {
			a.revs = map[string]int{}
		}
		a.revs[c.ID]++
		a.mu.Unlock()
	}
	return c, nil
}

// Remove forgets an agent and its secrets.
func (a *Agents) Remove(ctx context.Context, id string) error {
	c, err := a.Get(id)
	if err != nil {
		return err
	}
	for _, name := range c.Secrets {
		if err := keyring.Delete(keyService, id+"/"+name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return Refused("The system's key store did not delete " + name + ": " + err.Error())
		}
	}
	return a.Store.RemoveAgent(ctx, id)
}

// Default is the agent for new threads: the one that the person chose, or the only one there is.
func (a *Agents) Default(ctx context.Context) (string, error) {
	id, _, err := a.Store.Setting(ctx, defaultAgent)
	if err != nil {
		return "", err
	}
	list, err := a.List(ctx)
	if slices.ContainsFunc(list, func(c Config) bool { return c.ID == id }) {
		return id, err
	}
	if len(list) == 1 {
		return list[0].ID, err
	}
	return "", err
}

// SetDefault chooses it.
func (a *Agents) SetDefault(ctx context.Context, id string) error {
	if _, err := a.Get(id); err != nil {
		return err
	}
	return a.Store.SetSetting(ctx, defaultAgent, id)
}

// Try starts an agent in an empty folder and says how it calls itself.
func (a *Agents) Try(ctx context.Context, id, dir string) (string, error) {
	c, err := a.Get(id)
	if err != nil {
		return "", err
	}
	env, err := environment(c, a.Secret)
	if err != nil {
		return "", Refused(err.Error())
	}
	m := &Manager{dir: dir, roots: []string{dir}, closed: true, heads: map[*thread]bool{}, dirty: map[*thread]map[*Entry]bool{}} // it has no thread, so it gets nothing
	p, err := launch(ctx, c, dir, env, &client{m, newThread("", id)})
	if err != nil {
		return "", Refused(plain(err))
	}
	defer p.stop()
	if i := p.init.AgentInfo; i != nil {
		return strings.TrimSpace(i.Name + " " + i.Version), nil
	}
	return c.Name, nil
}
