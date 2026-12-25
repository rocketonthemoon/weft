package live

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/rocketonthemoon/weft/internal/gitcli"
	"github.com/rocketonthemoon/weft/internal/runplan"
)

// about is what the home screen says of a project. weft only reads files for it, and runs nothing.
type about struct {
	ID       int64    `json:"id"`
	Place    string   `json:"place"` // the folder as people write it: ~/code/harbor
	Gone     bool     `json:"gone"`  // the folder is not there now
	Branch   string   `json:"branch"`
	Kinds    []string `json:"kinds"`
	Commands []string `json:"commands"`
	Reads    []string `json:"reads"` // the files that say how it starts
}

const maxAbout = 50 // of the projects that were opened last

func (s *Server) home(r *http.Request) (any, error) {
	list, err := s.cfg.Store.Projects(r.Context())
	if err != nil {
		return nil, err
	}
	user, _ := os.UserHomeDir()
	all := make([]about, min(len(list), maxAbout))
	var wait sync.WaitGroup
	room := make(chan struct{}, 4)
	for i := range all {
		wait.Go(func() {
			room <- struct{}{}
			all[i] = tellAbout(list[i].Folder, user)
			all[i].ID = list[i].ID
			<-room
		})
	}
	wait.Wait()
	return all, nil
}

func tellAbout(folder, user string) about {
	a := about{Place: folder, Kinds: []string{}, Commands: []string{}, Reads: []string{}}
	if in, err := filepath.Rel(user, folder); user != "" && err == nil && in != ".." && !strings.HasPrefix(in, ".."+string(filepath.Separator)) {
		a.Place = filepath.Join("~", in)
	}
	plan, err := runplan.Detect(folder)
	if err != nil {
		a.Gone = true
		return a
	}
	a.Branch = gitcli.BranchOf(folder)
	a.Kinds = append(a.Kinds, runplan.Kinds(folder, plan)...)
	if files, _ := os.ReadDir(folder); slices.ContainsFunc(files, func(f os.DirEntry) bool { return !f.IsDir() && strings.EqualFold(filepath.Ext(f.Name()), ".weft") }) {
		a.Kinds = append(a.Kinds, "Design")
	}
	for _, p := range plan.Processes {
		if p.Command != "" {
			a.Commands = append(a.Commands, p.Command)
		}
		if p.FoundIn != "" && !slices.Contains(a.Reads, p.FoundIn) {
			a.Reads = append(a.Reads, p.FoundIn)
		}
	}
	return a
}

// closeProject goes back to the home screen. What ran for the project stops.
func (s *Server) closeProject(r *http.Request) (any, error) {
	s.opening.Lock()
	defer s.opening.Unlock()
	s.closeSession()
	return s.current(r.Context())
}
