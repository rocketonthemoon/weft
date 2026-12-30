package live

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/gitcli"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/tools"
)

// gitTools does what the buttons of Source Control do.
func (s *Server) gitTools() {
	type nothing struct{}
	add(s, "git_status", "Look at git", looks, "Gives the branch, what is changed or staged, the last commits and the other branches.", nil,
		func(ctx context.Context, u use, _ nothing) (tools.Result, error) {
			r, _, err := s.openGit(ctx, u.ss, false)
			if err != nil {
				return tools.Result{}, err
			}
			st, err := r.Status(ctx)
			if err != nil {
				return tools.Result{}, err
			}
			log, err := r.Log(ctx, 10)
			if err != nil {
				return tools.Result{}, err
			}
			branches, err := r.Branches(ctx)
			if err != nil {
				return tools.Result{}, err
			}
			var stagedStat, workStat map[string]gitcli.NumStat
			if len(st.Staged) > 0 {
				stagedStat, _ = r.Numstat(ctx, true)
			}
			if len(st.Changes) > 0 {
				workStat, _ = r.Numstat(ctx, false)
			}
			curHooks := r.HookState(ctx)
			s.mu.Lock()
			baseHooks := u.ss.git.hooksBase
			s.mu.Unlock()
			var hookFiles []string
			hookKeys := make([]string, 0, len(curHooks))
			for k := range curHooks {
				hookKeys = append(hookKeys, k)
			}
			slices.Sort(hookKeys)
			for _, k := range hookKeys {
				if baseSig, ok := baseHooks[k]; !ok || baseSig != curHooks[k] {
					if k == "core.hooksPath" {
						hookFiles = append(hookFiles, "core.hooksPath="+curHooks[k])
					} else {
						hookFiles = append(hookFiles, k)
					}
				}
			}
			hooksPrefix := ""
			if curHooks["core.hooksPath"] != "" {
				hooksPrefix = r.Hooks(ctx)
			}
			for _, f := range slices.Concat(st.Staged, st.Changes, st.Conflicts) {
				if name := history.From(r.Prefix, f.Path); (safe.Hook(f.Path) || hooksPrefix != "" && strings.HasPrefix(f.Path, hooksPrefix)) && !slices.Contains(hookFiles, name) {
					hookFiles = append(hookFiles, name)
				}
			}
			var b strings.Builder
			if st.Branch == "" {
				fmt.Fprintf(&b, "An old commit is checked out: %.10s\n", st.Commit)
			} else {
				fmt.Fprintf(&b, "Branch: %s\n", st.Branch)
			}
			if st.Upstream != "" && !st.Gone {
				fmt.Fprintf(&b, "Compared to %s: %s here only, %s there only\n", st.Upstream, count(st.Ahead, "commit"), count(st.Behind, "commit"))
			} else {
				b.WriteString("Not pushed yet.\n")
			}
			if st.Doing != "" {
				fmt.Fprintf(&b, "Not finished: %s\n", st.Doing)
			}
			if len(hookFiles) > 0 {
				fmt.Fprintf(&b, "hooksChanged: %s\n", strings.Join(hookFiles, ", "))
			}
			for _, l := range []struct {
				name  string
				files []gitcli.File
				stats map[string]gitcli.NumStat
			}{{"Conflicts", st.Conflicts, nil}, {"Staged", st.Staged, stagedStat}, {"Changed", st.Changes, workStat}} {
				if len(l.files) > 0 {
					fmt.Fprintf(&b, "%s:\n", l.name)
				}
				for i, f := range l.files {
					if i == 100 {
						fmt.Fprintf(&b, "  and %d more\n", len(l.files)-i)
						break
					}
					extra := ""
					if ns, ok := l.stats[f.Path]; ok {
						if ns.Binary {
							extra = " (binary)"
						} else {
							extra = fmt.Sprintf(" (+%d/-%d)", ns.Plus, ns.Minus)
						}
					}
					fmt.Fprintf(&b, "  %s %s%s\n", f.Kind, history.From(r.Prefix, f.Path), extra)
				}
			}
			b.WriteString("Last commits:\n")
			for _, c := range log {
				fmt.Fprintf(&b, "  %.8s %s (%s)\n", c.ID, oneLine(c.Title), oneLine(c.Who))
			}
			n := 0
			for _, x := range branches {
				if x.Here {
					continue
				}
				if n++; n == 1 {
					b.WriteString("Other branches:")
				} else if n > 20 {
					fmt.Fprintf(&b, " and %d more", len(branches)-21)
					break
				}
				b.WriteString(" " + branchName(x))
			}
			return tools.Result{Text: quoted("from git", b.String())}, nil
		})

	const maxGitDiff = 20_000
	type diffing struct {
		Files  []string `json:"files,omitempty"`
		Staged bool     `json:"staged,omitempty"`
		Stat   bool     `json:"stat,omitempty"`
	}
	add(s, "git_diff", "Diff in git", looks, "Diff or stat.", nil,
		func(ctx context.Context, u use, in diffing) (tools.Result, error) {
			r, _, err := s.openGit(ctx, u.ss, false)
			if err != nil {
				return tools.Result{}, err
			}
			repoFiles, err := inRepo(u.ss, r, in.Files)
			if err != nil {
				return tools.Result{}, err
			}
			text, cut, err := r.RawDiff(ctx, repoFiles, in.Staged, in.Stat, maxGitDiff)
			if err != nil {
				return tools.Result{}, err
			}
			if strings.TrimSpace(text) == "" {
				return tools.Result{Text: "No differences."}, nil
			}
			if cut {
				text += "\n… (diff truncated; narrow with files or stat:true)"
			}
			return tools.Result{Text: quoted("from git diff", text)}, nil
		})

	type saving struct {
		Message string   `json:"message"`
		Files   []string `json:"files,omitempty" about:"paths in the project; left out: what is staged, or else everything"`
	}
	add(s, "git_commit", "Commit", usual, "Commits changes on the branch that is checked out.",
		func(ctx context.Context, u use, in saving) (words, error) {
			if strings.TrimSpace(in.Message) == "" {
				return words{}, tools.Mistake("A commit needs a message.")
			}
			r, _, err := s.openGit(ctx, u.ss, false)
			if err != nil {
				return words{}, err
			}
			st, err := r.Status(ctx)
			if err != nil {
				return words{}, err
			}
			repoFiles, err := inRepo(u.ss, r, in.Files)
			if err != nil {
				return words{}, err
			}
			files, _, err := toCommit(st, repoFiles, true)
			if err != nil {
				return words{}, err
			}
			for _, f := range st.Staged {
				if !slices.Contains(files, f.Path) {
					files = append(files, f.Path)
				}
			}
			text := fmt.Sprintf("Commit %s to %s:\n%s\n\n%s", count(len(files), "file"), branchOr(st), strings.TrimSpace(in.Message), listed(r, files))
			if late := s.unsaved(ctx, u, r, files); len(late) > 0 {
				text += "\n\nNot in it, as it is only in the editor: new text in " + strings.Join(late, ", ")
			}
			changed := []string{}
			hooks := r.Hooks(ctx)
			for _, f := range slices.Concat(st.Staged, st.Changes, st.Conflicts) {
				if name := history.From(r.Prefix, f.Path); (safe.Hook(f.Path) || hooks != "" && strings.HasPrefix(f.Path, hooks)) && f.Kind != "deleted" && !slices.Contains(changed, name) {
					changed = append(changed, name)
				}
			}
			if len(changed) > 0 {
				// First: a long message would push it out of sight.
				text = "This commit can run what is in " + strings.Join(changed, ", ") + ", which changed since the last one.\n\n" + text
			}
			return words{text: text, exact: true, risky: len(changed) > 0}, nil
		},
		func(ctx context.Context, u use, in saving) (tools.Result, error) {
			r, done, err := s.openGit(ctx, u.ss, true)
			defer done()
			if err != nil {
				return tools.Result{}, err
			}
			ctx = context.WithoutCancel(ctx) // a stop must not leave half of it
			st, err := r.Status(ctx)
			if err != nil {
				return tools.Result{}, err
			}
			repoFiles, err := inRepo(u.ss, r, in.Files)
			if err != nil {
				return tools.Result{}, err
			}
			_, left, err := toCommit(st, repoFiles, true)
			if err != nil {
				return tools.Result{}, err
			}
			late := s.unsaved(ctx, u, r, nil)
			if err := s.commit(ctx, u.ss, r, in.Message, repoFiles, left, false); err != nil {
				return tools.Result{}, err
			}
			text := "Committed."
			if len(left) > 0 {
				text += " Left out, as such files rarely belong in the history: " + listed(r, left) + ". Name them if they do."
			}
			if len(late) > 0 {
				text += " The person has text in the editor that is not saved: " + strings.Join(late, ", ")
			}
			return tools.Result{Text: text}, nil
		})

	type change struct {
		Do     string   `json:"do" one:"switch|create|pull|push|discard|request"`
		Branch string   `json:"branch,omitempty" about:"to switch to or create; for a pull request: the one it goes to"`
		Files  []string `json:"files,omitempty" about:"to discard their changes"`
		Title  string   `json:"title,omitempty" about:"of the pull request"`
		Text   string   `json:"text,omitempty" about:"of the pull request, in Markdown"`
		Draft  bool     `json:"draft,omitempty"`
	}
	add(s, "git_change", "Change something in git", danger, "Switches or creates a branch, pulls, pushes (never forced), discards changes of files or opens a pull request.",
		func(ctx context.Context, u use, in change) (words, error) {
			r, _, err := s.openGit(ctx, u.ss, false)
			if err != nil {
				return words{}, err
			}
			st, err := r.Status(ctx)
			if err != nil {
				return words{}, err
			}
			w := words{exact: true}
			in.Branch = strings.TrimSpace(in.Branch)
			switch in.Do {
			case "switch":
				b, err := branchNamed(ctx, r, in.Branch)
				if err != nil {
					return w, err
				}
				if err := s.alone(u); err != nil {
					return w, err
				}
				w.text = "Switch from " + branchOr(st) + " to " + branchName(b)
			case "create":
				if in.Branch == "" {
					return w, tools.Mistake("A new branch needs a name.")
				}
				if err := s.alone(u); err != nil {
					return w, err
				}
				w.text = "Create the branch " + oneLine(in.Branch) + " from " + branchOr(st) + " and switch to it"
			case "pull":
				if st.Upstream == "" || st.Gone {
					return w, tools.Mistake("This branch has no other side to pull from.")
				}
				if err := s.alone(u); err != nil {
					return w, err
				}
				w.text = "Pull from " + st.Upstream + " into " + st.Branch
			case "push":
				if _, err := r.PushArgs(ctx); err != nil {
					return w, err
				}
				remote, err := r.Remote(ctx, st.Branch)
				if err != nil {
					return w, err
				}
				to := remote + "/" + r.There(ctx, st)
				where, id := r.Goes(ctx, remote)
				if st.Upstream == to && !st.Gone {
					if st.Ahead == 0 {
						return w, tools.Mistake("There is nothing to push.")
					}
					w.text = "Push " + count(st.Ahead, "commit") + " to " + to + where + ":" + titles(ctx, r, to)
				} else if list := titles(ctx, r, ""); list != "" {
					w.text = "Push the new branch " + st.Branch + " to " + to + where + ":" + list
				} else {
					w.text = "Push the new branch " + st.Branch + " to " + to + where + ". It has no new commits."
				}
				w.rule, w.always = "push "+to+" "+id, "Push to "+to+where
			case "discard":
				repoFiles, err := inRepo(u.ss, r, in.Files)
				if err != nil {
					return w, err
				}
				files, err := changed(st, repoFiles)
				if err != nil {
					return w, err
				}
				if err := s.alone(u); err != nil {
					return w, err
				}
				w.text = "Discard the changes in " + count(len(files), "file") + ":\n" + listed(r, files) + "\nYou can bring them back."
			case "request":
				q, err := s.canRequest(ctx, r, st, in.Branch, in.Title, in.Text)
				if err != nil {
					return w, err
				}
				kind := "a pull request"
				if in.Draft {
					kind = "a draft of a pull request"
				}
				w.text = fmt.Sprintf("Open %s in %s, from %s to %s:\n%s\n\n%s", kind, q.Site.Repo, r.There(ctx, st), in.Branch, oneLine(in.Title), strings.TrimSpace(in.Text))
			}
			return w, nil
		},
		func(ctx context.Context, u use, in change) (tools.Result, error) {
			r, done, err := s.openGit(ctx, u.ss, true)
			defer done()
			if err != nil {
				return tools.Result{}, err
			}
			ctx = context.WithoutCancel(ctx)
			says := func(text string) (tools.Result, error) { return tools.Result{Text: text}, nil }
			in.Branch = strings.TrimSpace(in.Branch)
			switch in.Do {
			case "switch":
				b, err := branchNamed(ctx, r, in.Branch)
				if err != nil {
					return tools.Result{}, err
				}
				if err := s.alone(u); err != nil {
					return tools.Result{}, err
				}
				inTheWay, err := s.switchTo(ctx, u.ss, r, b, false)
				if err != nil {
					return tools.Result{}, err
				}
				if inTheWay {
					return tools.Result{}, tools.Mistake("Changes that are not committed are in the way, so nothing was switched. Commit them, or ask the person: they can set them aside.")
				}
				return says("Now on " + b.Name + "." + s.planNow(ctx, u.ss, r))
			case "create":
				if err := s.alone(u); err != nil {
					return tools.Result{}, err
				}
				if err := r.Create(ctx, in.Branch); err != nil {
					return tools.Result{}, err
				}
				return says("Now on the new branch " + in.Branch + ".")
			case "pull":
				if err := s.alone(u); err != nil {
					return tools.Result{}, err
				}
				conflicts, err := s.pull(ctx, u.ss, r)
				if err != nil {
					return tools.Result{}, err
				}
				if conflicts {
					return says("Both sides changed the same lines. git marked them in the files; git_status lists these under Conflicts. Solve them, then commit.")
				}
				return says("Pulled." + s.planNow(ctx, u.ss, r))
			case "push":
				behind, err := s.push(ctx, u.ss, r)
				if err != nil {
					return tools.Result{}, err
				}
				if behind {
					return tools.Result{}, tools.Mistake("The other side has commits that are not here, so nothing was pushed. Pull first.")
				}
				return says("Pushed.")
			case "discard":
				if err := s.alone(u); err != nil {
					return tools.Result{}, err
				}
				st, err := r.Status(ctx)
				if err != nil {
					return tools.Result{}, err
				}
				repoFiles, err := inRepo(u.ss, r, in.Files)
				if err != nil {
					return tools.Result{}, err
				}
				files, err := changed(st, repoFiles)
				if err != nil {
					return tools.Result{}, err
				}
				_, by := u.Thread()
				if err := s.discard(ctx, u.ss, r, files, by); err != nil {
					return tools.Result{}, err
				}
				return says("Discarded. The person can bring it back.")
			}
			st, err := r.Status(ctx)
			if err != nil {
				return tools.Result{}, err
			}
			q, err := s.canRequest(ctx, r, st, in.Branch, in.Title, in.Text)
			if err != nil {
				return tools.Result{}, err
			}
			at, err := r.Ask(ctx, *q.Site, in.Branch, r.There(ctx, st), in.Title, in.Text, in.Draft)
			if err != nil {
				return tools.Result{}, err
			}
			return says("The pull request is open: " + at)
		})
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// titles lists the newest five commits that are not in base, or on no remote if base is "".
func titles(ctx context.Context, r *gitcli.Repo, base string) string {
	const most = 5
	list, all, err := r.New(ctx, base, most)
	if err != nil {
		return "\nweft can't read which ones."
	}
	var b strings.Builder
	for _, t := range list {
		b.WriteString("\n" + oneLine(t))
	}
	if all > most {
		fmt.Fprintf(&b, "\nand %d more", all-most)
	}
	return b.String()
}

func branchOr(st gitcli.Status) string {
	if st.Branch == "" {
		return fmt.Sprintf("the old commit %.8s", st.Commit)
	}
	return st.Branch
}

func branchName(b gitcli.Branch) string {
	if b.Remote != "" {
		return b.Remote + "/" + b.Name
	}
	return b.Name
}

func branchNamed(ctx context.Context, r *gitcli.Repo, name string) (gitcli.Branch, error) {
	list, err := r.Branches(ctx)
	if err != nil {
		return gitcli.Branch{}, err
	}
	for _, full := range []bool{true, false} { // "origin/x", or just "x" if it is only there
		for _, b := range list {
			if name == branchName(b) || !full && name == b.Name {
				if b.Here {
					return b, tools.Mistake(name + " is checked out already.")
				}
				return b, nil
			}
		}
	}
	return gitcli.Branch{}, tools.Mistake("There is no such branch. git_status lists them.")
}

// inRepo turns paths as an agent writes them into those of git.
func inRepo(ss *session, r *gitcli.Repo, files []string) ([]string, error) {
	out := make([]string, 0, len(files))
	for _, f := range files {
		if strings.TrimSpace(f) == "" {
			return nil, tools.Mistake("A file path can't be empty.")
		}
		if filepath.IsAbs(f) {
			in, err := filepath.Rel(ss.project.Folder, f)
			if err != nil || !filepath.IsLocal(in) {
				return nil, tools.Mistake(f + " is outside the project folder.")
			}
			f = in
		} else {
			clean := filepath.Clean(f)
			if !filepath.IsLocal(clean) {
				return nil, tools.Mistake(f + " is outside the project folder.")
			}
			f = clean
		}
		out = append(out, history.To(r.Prefix, filepath.ToSlash(f)))
	}
	return out, nil
}

// listed names files for the person: as many as fit on a card.
func listed(r *gitcli.Repo, files []string) string {
	const most = 30
	var out []string
	for i, f := range files {
		if i == most {
			out = append(out, fmt.Sprintf("and %d more", len(files)-most))
			break
		}
		out = append(out, history.From(r.Prefix, f))
	}
	return strings.Join(out, ", ")
}

func changed(st gitcli.Status, files []string) ([]string, error) {
	if len(files) == 0 {
		return nil, tools.Mistake("Which files? Give their paths.")
	}
	for _, f := range files {
		if !slices.ContainsFunc(st.Changes, func(c gitcli.File) bool { return c.Path == f }) {
			return nil, tools.Mistake(f + " has no changes that are not staged. git_status lists them.")
		}
	}
	return files, nil
}

// alone refuses what would change files under another agent.
func (s *Server) alone(u use) error {
	me, _ := u.Thread()
	if u.ss.threads.Busy(me) {
		return agent.Refused("Another agent is working in these files. Wait until it is done.")
	}
	return nil
}

// unsaved gives the files with text that is only in the person's editor. only may be nil.
func (s *Server) unsaved(ctx context.Context, u use, r *gitcli.Repo, only []string) []string {
	var got struct {
		Files []string `json:"files"`
	}
	if s.inWindow(ctx, u, "unsaved", struct{}{}, &got) != nil {
		return nil // no window, so no editor
	}
	return slices.DeleteFunc(got.Files, func(f string) bool { return only != nil && !slices.Contains(only, history.To(r.Prefix, f)) })
}

// planNow looks whether another branch runs in another way, and has to be allowed again.
func (s *Server) planNow(ctx context.Context, ss *session, r *gitcli.Repo) string {
	if err := s.moved(ctx, ss, r); err != nil {
		return " weft could not read how the app runs here."
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ss.approved {
		return " The app runs in another way here, so the person has to allow it first."
	}
	return ""
}

func (s *Server) canRequest(ctx context.Context, r *gitcli.Repo, st gitcli.Status, base, title, text string) (gitcli.Request, error) {
	if st.Branch == "" || base == "" || strings.TrimSpace(title) == "" {
		return gitcli.Request{}, tools.Mistake("A pull request needs a branch that is checked out, the branch it goes to, and a title.")
	}
	q, err := r.Request(ctx, st.Branch)
	switch {
	case err != nil:
		return q, err
	case q.Site == nil:
		return q, tools.Mistake("weft does not know how the place of this repository takes pull requests.")
	case q.Open != nil:
		return q, tools.Mistake("There is one already: " + q.Open.URL)
	case st.Upstream == "" || st.Gone || st.Ahead > 0:
		return q, tools.Mistake("Push the branch first.")
	case !slices.Contains(q.Bases, base):
		return q, tools.Mistake("It can go to: " + strings.Join(q.Bases, ", "))
	case q.Tool != "ready":
		return q, tools.Mistake("weft can't make it here. The person can, on this page: " + q.Site.NewRequest(base, r.There(ctx, st), title, text))
	}
	return q, nil
}
