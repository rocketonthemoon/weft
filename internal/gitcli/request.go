package gitcli

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/rocketonthemoon/weft/internal/term"
)

// Site is where a remote lives on the web.
type Site struct {
	Kind string `json:"kind"` // github or gitlab
	Host string `json:"host"`
	Repo string `json:"repo"` // owner/name
}

var scp = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):([^/].*)$`)

// SiteOf reads the address of a remote. ok is false if weft does not know how that site takes requests.
func SiteOf(remote string) (Site, bool) {
	remote = strings.TrimSpace(remote)
	host, name := "", ""
	if u, err := url.Parse(remote); err == nil && strings.Contains(remote, "://") {
		host, name = u.Hostname(), u.Path
	} else if m := scp.FindStringSubmatch(remote); m != nil {
		host, name = m[1], m[2]
	}
	s := Site{Host: strings.ToLower(host), Repo: strings.TrimSuffix(strings.Trim(name, "/"), ".git")}
	switch {
	case s.Host == "ssh.github.com":
		s.Kind, s.Host = "github", "github.com"
	case s.Host == "github.com" || strings.HasPrefix(s.Host, "github."):
		s.Kind = "github"
	case s.Host == "gitlab.com" || strings.HasPrefix(s.Host, "gitlab."):
		s.Kind = "gitlab"
	}
	return s, s.Kind != "" && strings.Contains(s.Repo, "/")
}

// NewRequest is the page where a pull request is written by hand.
func (s Site) NewRequest(base, branch, title, text string) string {
	u := url.URL{Scheme: "https", Host: s.Host}
	q := url.Values{}
	if len(text) > 4000 {
		text = "" // too long for an address
	}
	if s.Kind == "gitlab" {
		u.Path = "/" + s.Repo + "/-/merge_requests/new"
		q.Set("merge_request[source_branch]", branch)
		q.Set("merge_request[target_branch]", base)
		q.Set("merge_request[title]", title)
		q.Set("merge_request[description]", text)
	} else {
		u.Path = "/" + s.Repo + "/compare/" + base + "..." + branch
		q.Set("expand", "1")
		q.Set("title", title)
		q.Set("body", text)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Request is a pull request of the branch that is checked out, or what is needed to make one.
type Request struct {
	Site    *Site    `json:"site"` // null if there is none that weft knows
	Remote  string   `json:"remote"`
	Tool    string   `json:"tool"` // "ready", "out" (not signed in) or "missing"
	Base    string   `json:"base"`
	Bases   []string `json:"bases"`
	Commits []Commit `json:"commits"`
	Open    *Opened  `json:"open"`
}

// Opened is a pull request that exists.
type Opened struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	State  string `json:"state"`
}

func (r *Repo) site(ctx context.Context, remote string) (Site, bool) {
	if badArg(remote) {
		return Site{}, false
	}
	// First where git really goes, then what is written in the settings.
	for _, args := range [][]string{{"remote", "get-url", "--", remote}, {"config", "--get", "remote." + remote + ".url"}} {
		if out, err := r.run(ctx, nil, args...); err == nil {
			if s, ok := SiteOf(string(out)); ok {
				return s, true
			}
		}
	}
	return Site{}, false
}

// CanAsk says whether the branch, which goes to this remote, could become a pull request, without asking any other computer.
func (r *Repo) CanAsk(ctx context.Context, branch, remote string) bool {
	if badArg(remote) || badArg(branch) {
		return false
	}
	if _, ok := r.site(ctx, remote); !ok {
		return false
	}
	base, _ := r.bases(ctx, remote, branch)
	if badArg(base) || base == branch {
		return false
	}
	out, err := r.run(ctx, nil, "rev-list", "-n", "1", "HEAD", "--not", remote+"/"+base, "--")
	return err == nil && len(out) > 0
}

// bases gives the branches of a remote, and the one that work goes into.
func (r *Repo) bases(ctx context.Context, remote, branch string) (string, []string) {
	if badArg(remote) {
		return "", nil
	}
	out, err := r.run(ctx, nil, "for-each-ref", "--sort=-committerdate", "--format=%(refname)%00%(symref)", "refs/remotes/"+remote)
	if err != nil {
		return "", nil
	}
	base, list := "", []string{}
	at := "refs/remotes/" + remote + "/"
	for _, l := range strings.Split(string(out), "\n") {
		name, to, _ := strings.Cut(l, "\x00")
		if to != "" {
			base = strings.TrimPrefix(to, at)
		} else if n, ok := strings.CutPrefix(name, at); ok && n != branch {
			list = append(list, n)
		}
	}
	if base == "" {
		for _, n := range []string{"main", "master", "develop", "trunk"} {
			if n == branch || slices.Contains(list, n) {
				return n, list
			}
		}
		if len(list) > 0 {
			base = list[0]
		}
	}
	return base, list
}

// Request looks how a pull request of the branch can be made, and whether there is one.
func (r *Repo) Request(ctx context.Context, branch string) (Request, error) {
	q := Request{Bases: []string{}, Commits: []Commit{}, Tool: "missing"}
	var err error
	if q.Remote, err = r.Remote(ctx, branch); err != nil || badArg(q.Remote) {
		return q, err
	}
	q.Base, q.Bases = r.bases(ctx, q.Remote, branch)
	s, ok := r.site(ctx, q.Remote)
	if !ok {
		return q, nil
	}
	q.Site = &s
	if q.Commits, err = r.since(ctx, q.Remote+"/"+q.Base); err != nil {
		return q, err
	}
	if s.Kind != "github" {
		return q, nil
	}
	if _, err := term.Find("gh", r.env); err != nil {
		return q, nil
	}
	if q.Tool = "ready"; r.gh(ctx, nil, nil, "auth", "status", "--hostname", s.Host) != nil {
		q.Tool = "out"
		return q, nil
	}
	var o Opened
	if !badArg(branch) && r.gh(ctx, nil, &o, "pr", "view", "--repo", s.Host+"/"+s.Repo, "--json", "number,title,url,state", "--", branch) == nil && o.State == "OPEN" {
		q.Open = &o
	}
	return q, nil
}

func (r *Repo) gh(ctx context.Context, in *strings.Reader, to any, args ...string) error {
	var out []byte
	var err error
	if in == nil {
		out, err = r.program(ctx, "gh", nil, args...)
	} else {
		out, err = r.program(ctx, "gh", in, args...)
	}
	if err != nil || to == nil {
		return err
	}
	if s, ok := to.(*string); ok {
		*s = strings.TrimSpace(string(out))
		return nil
	}
	return json.Unmarshal(out, to)
}

func (r *Repo) since(ctx context.Context, base string) ([]Commit, error) {
	if badArg(base) {
		return []Commit{}, Error("git does not allow this name for a branch.")
	}
	list, err := r.Log(ctx, 100)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, nil, "rev-list", "-n", "100", "HEAD", "--not", base, "--")
	if err != nil {
		return []Commit{}, nil // the base is not known here
	}
	return slices.DeleteFunc(list, func(c Commit) bool { return !strings.Contains(string(out), c.ID) }), nil
}

// Ask makes a pull request with GitHub's own tool and gives its address.
func (r *Repo) Ask(ctx context.Context, s Site, base, branch, title, text string, draft bool) (string, error) {
	args := []string{"pr", "create", "--repo", s.Host + "/" + s.Repo, "--base=" + base, "--head=" + branch, "--title=" + title, "--body-file=-"}
	if draft {
		args = append(args, "--draft")
	}
	var out string
	if err := r.gh(ctx, strings.NewReader(text), &out, args...); err != nil {
		return "", err
	}
	lines := strings.Fields(out)
	if len(lines) == 0 || !strings.HasPrefix(lines[len(lines)-1], "https://") {
		return "", Error("The pull request was made, but its address is not known.")
	}
	return lines[len(lines)-1], nil
}

// About gathers what an agent needs to describe a commit (base is "") or a pull request. Files that may hold secrets
// are named, but not shown.
func (r *Repo) About(ctx context.Context, base string) (string, error) {
	if strings.HasPrefix(base, "-") {
		return "", Error("git does not allow this name for a branch.")
	}
	const most = 60 << 10
	var b strings.Builder
	log, err := r.Log(ctx, 12)
	if err != nil {
		return "", err
	}
	b.WriteString("The latest commits of this project, newest first:\n")
	for _, c := range log {
		b.WriteString("- " + c.Title + "\n")
	}
	args := append([]string{"diff"}, diffArgs...)
	names := []string{"diff", "--name-only", "-z"}
	switch st, err := r.Status(ctx); {
	case err != nil:
		return "", err
	case base != "":
		args, names = append(args, base+"...HEAD"), append(names, base+"...HEAD")
	case len(st.Staged) > 0:
		args, names = append(args, "--cached"), append(names, "--cached")
	default:
		if st.Commit != "" {
			args, names = append(args, "HEAD"), append(names, "HEAD")
		}
		for _, f := range st.Changes {
			if f.Kind != "new" || b.Len() > most {
				continue
			}
			b.WriteString("\nA new file: " + f.Path + "\n")
			if c, err := r.whole(Change{File: f}); err == nil && !c.Binary && len(c.Hunks) > 0 && !Doubtful(f.Path) {
				for i, l := range c.Hunks[0].Lines {
					if i > 80 || len(l.Text) > 1000 {
						b.WriteString("…\n")
						break
					}
					b.WriteString("+" + l.Text + "\n")
				}
			}
		}
	}
	out, err := r.run(ctx, nil, names...)
	if err != nil {
		return "", err
	}
	args = append(args, "--", ".")
	for _, n := range strings.Split(string(out), "\x00") {
		if n != "" && (Doubtful(n) || strings.HasSuffix(n, ".lock") || strings.HasSuffix(n, "package-lock.json")) {
			b.WriteString("\nChanged, not shown here: " + n + "\n")
			args = append(args, ":(exclude,top,literal)"+n)
		}
	}
	if out, err = r.run(ctx, nil, args...); err != nil {
		return "", err
	}
	b.WriteString("\n" + string(out))
	s := b.String()
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most], "") + "\n… (the rest is left out)\n"
	}
	return s, nil
}
