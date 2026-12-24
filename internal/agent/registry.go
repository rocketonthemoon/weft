package agent

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/disk"
)

// RegistryURL is the public list of agents that speak the protocol.
const RegistryURL = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"

// Registry reads the public list of agents and installs from it.
type Registry struct {
	URL    string // RegistryURL
	Dir    string // where downloaded agents go
	Agents *Agents
	Client *http.Client

	mu   sync.Mutex
	list []listed
	at   time.Time
}

// Offer is an agent of the registry, as the person sees it before adding it.
type Offer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	About    string `json:"about"`
	Website  string `json:"website,omitempty"`
	License  string `json:"license,omitempty"`
	Runs     string `json:"runs"`               // what weft would run
	Download string `json:"download,omitempty"` // what it would download first
	Checked  bool   `json:"checked"`            // the download has a checksum
	Missing  string `json:"missing,omitempty"`  // why it can't be added here
}

type listed struct {
	ID, Name, Version, Description, Website, Repository, License string
	Distribution                                                 struct {
		Binary   map[string]binary
		Npx, Uvx *packaged
	}
}

type binary struct {
	Archive, Cmd, Sha256 string
	Args                 []string
	Env                  map[string]string
}

type packaged struct {
	Package string
	Args    []string
	Env     map[string]string
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (r *Registry) load(ctx context.Context) ([]listed, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.list != nil && time.Since(r.at) < time.Hour {
		return r.list, nil
	}
	b, err := r.get(ctx, r.URL, 8<<20)
	if err != nil {
		return nil, Refused("The list of agents can't be reached: " + err.Error() + ". You can still add an agent by its command.")
	}
	var in struct{ Agents []listed }
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, Refused("The list of agents can't be read. You can still add an agent by its command.")
	}
	in.Agents = slices.DeleteFunc(in.Agents, func(a listed) bool { return !plainName.MatchString(a.ID) || !plainName.MatchString(a.Version) })
	r.list, r.at = in.Agents, time.Now()
	return r.list, nil
}

func (r *Registry) get(ctx context.Context, from string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return nil, err
	}
	client := *r.Client
	client.CheckRedirect = func(to *http.Request, via []*http.Request) error {
		if to.URL.Scheme != "https" && via[0].URL.Scheme == "https" {
			return errors.New("it leads to an address that is not safe")
		} else if len(via) >= 10 {
			return errors.New("it leads from one address to the next")
		}
		return nil
	}
	res, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // without the long address
		}
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("it is too large")
	}
	return b, err
}

func platform() string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	return runtime.GOOS + "-" + arch
}

// way decides how an agent is started here: its own program if the download can be checked, then a package.
func (a listed) way() (b *binary, c Config) {
	c = Config{Name: a.Name, Source: a.ID, Version: a.Version, Args: []string{}, Env: map[string]string{}}
	d := a.Distribution
	if x, ok := d.Binary[platform()]; ok && (x.Sha256 != "" || d.Npx == nil && d.Uvx == nil) {
		c.Command = strings.TrimPrefix(filepath.ToSlash(x.Cmd), "./")
		c.Args = append(c.Args, x.Args...)
		maps.Copy(c.Env, x.Env)
		return &x, c
	}
	p, first := d.Npx, []string{"-y"}
	c.Command = "npx"
	if p == nil {
		p, first, c.Command = d.Uvx, nil, "uvx"
	}
	if p == nil || p.Package == "" || strings.HasPrefix(p.Package, "-") {
		c.Command = ""
		return nil, c
	}
	c.Args = append(append(c.Args, first...), p.Package)
	c.Args = append(c.Args, p.Args...)
	maps.Copy(c.Env, p.Env)
	return nil, c
}

// settings is an environment as one would write it before a command.
func settings(env map[string]string) []string {
	out := []string{}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		out = append(out, k+"="+env[k])
	}
	return out
}

// Offers lists the agents that can be added.
func (r *Registry) Offers(ctx context.Context) ([]Offer, error) {
	list, err := r.load(ctx)
	if err != nil {
		return nil, err
	}
	out := []Offer{}
	for _, a := range list {
		b, c := a.way()
		o := Offer{ID: a.ID, Name: a.Name, Version: a.Version, About: a.Description, Website: a.Website, License: a.License,
			Runs: strings.Join(append(append(settings(c.Env), c.Command), c.Args...), " "), Checked: true}
		if o.Website == "" {
			o.Website = a.Repository
		}
		if b != nil {
			o.Download, o.Checked = b.Archive, b.Sha256 != ""
		}
		if c.Command == "" {
			o.Runs, o.Missing = "", "Not made for this computer"
		}
		out = append(out, o)
	}
	return out, nil
}

// Install adds an agent of the registry, or brings the agent id up to date.
func (r *Registry) Install(ctx context.Context, source, id string) (Config, error) {
	list, err := r.load(ctx)
	if err != nil {
		return Config{}, err
	}
	i := slices.IndexFunc(list, func(a listed) bool { return a.ID == source })
	if i < 0 {
		return Config{}, Refused("That agent is not in the list any more.")
	}
	b, c := list[i].way()
	if c.Command == "" {
		return Config{}, Refused(c.Name + " is not made for this computer.")
	}
	if b != nil {
		if n, ok := disk.Least(r.Dir); ok && n < disk.None {
			return Config{}, Refused("Only " + disk.Words(n) + " is free on this disk. That is not enough to install " + c.Name + ". Make some room and try again.")
		}
		dir := filepath.Join(r.Dir, c.Source, c.Version+"-"+rand.Text()[:6])
		half := filepath.Join(r.Dir, halfName+rand.Text()[:10])
		defer func() { _ = os.RemoveAll(half) }()
		if c.Command, err = r.download(ctx, *b, half); err == nil { // only a whole one gets its place
			if err = os.MkdirAll(filepath.Dir(dir), 0o700); err == nil {
				err = moveDir(half, dir)
			}
			c.Command = filepath.Join(dir, strings.TrimPrefix(c.Command, half))
		}
		if err != nil {
			return Config{}, Refused(c.Name + " could not be installed: " + err.Error())
		}
	}
	if id != "" {
		old, err := r.Agents.Get(id)
		if err != nil {
			return Config{}, err
		}
		c.ID, c.Name, c.Secrets = old.ID, old.Name, old.Secrets
		maps.Copy(c.Env, old.Env)
	}
	return r.Agents.Save(ctx, c, nil)
}

const maxAgent = 1 << 30

const halfName = ".half-"

// moveDir renames a folder. On Windows a virus scanner may still look at the new files in it.
func moveDir(from, to string) error {
	for try := 0; ; try++ {
		err := os.Rename(from, to)
		if err == nil || try == 20 || runtime.GOOS != "windows" {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Tidy removes downloads that were cut off. It is for when weft starts and nothing is installed yet.
func (r *Registry) Tidy() {
	old, _ := filepath.Glob(filepath.Join(r.Dir, halfName+"*"))
	for _, dir := range old {
		_ = os.RemoveAll(dir)
	}
}

func (r *Registry) download(ctx context.Context, b binary, dir string) (string, error) {
	u, err := url.Parse(b.Archive)
	if err != nil || u.Scheme != "https" && !strings.HasPrefix(b.Archive, "http://127.0.0.1:") {
		return "", errors.New("its address is not safe")
	}
	cmd := filepath.FromSlash(strings.TrimPrefix(b.Cmd, "./"))
	if !filepath.IsLocal(cmd) {
		return "", errors.New("the list names a program outside of the download")
	}
	data, err := r.get(ctx, b.Archive, maxAgent)
	if err != nil {
		return "", err
	}
	if sum := sha256.Sum256(data); b.Sha256 != "" && !strings.EqualFold(hex.EncodeToString(sum[:]), b.Sha256) {
		return "", errors.New("the download is not what the list promises, so it was thrown away")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir) // nothing in the archive can get out of here
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	if err := unpack(root, data, cmd); err != nil {
		return "", err
	}
	if i, err := root.Stat(cmd); err != nil || i.IsDir() {
		return "", errors.New("the download does not have the program that the list names")
	}
	if err := root.Chmod(cmd, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, cmd), nil
}

// unpack writes an archive, whatever its name says it is. Anything else is the program itself.
func unpack(root *os.Root, data []byte, cmd string) error {
	left := int64(2 * maxAgent)
	put := func(name string, mode os.FileMode, from io.Reader) error {
		name = filepath.FromSlash(strings.TrimPrefix(path.Clean("/"+name), "/"))
		if name == "" {
			return nil
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode&0o755|0o600)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, io.LimitReader(from, left+1))
		if left -= n; left < 0 {
			err = errors.New("it is too large")
		}
		return errors.Join(err, f.Sync(), f.Close())
	}
	var stream io.Reader
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return err
		}
		for _, f := range z.File {
			if !f.Mode().IsRegular() {
				continue
			}
			from, err := f.Open()
			if err != nil {
				return err
			}
			err = put(f.Name, f.Mode(), from)
			_ = from.Close()
			if err != nil {
				return err
			}
		}
		return nil
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		g, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return err
		}
		stream = g
	case bytes.HasPrefix(data, []byte("BZh")):
		stream = bzip2.NewReader(bytes.NewReader(data))
	default:
		return put(filepath.ToSlash(cmd), 0o755, bytes.NewReader(data))
	}
	t := tar.NewReader(stream)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeReg:
			err = put(h.Name, os.FileMode(h.Mode), t)
		case tar.TypeSymlink:
			name := filepath.FromSlash(strings.TrimPrefix(path.Clean("/"+h.Name), "/"))
			if to := path.Join(path.Dir(path.Clean(h.Name)), h.Linkname); path.IsAbs(h.Linkname) || !filepath.IsLocal(filepath.FromSlash(to)) {
				return errors.New("it holds a link that leads outside")
			}
			if err = root.MkdirAll(filepath.Dir(name), 0o755); err == nil {
				err = root.Symlink(h.Linkname, name)
			}
		}
		if err != nil {
			return err
		}
	}
}
