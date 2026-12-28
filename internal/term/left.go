package term

import (
	"crypto/rand"
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// What weft started is noted in a file. If weft is killed, the next one ends what is left of it: a server that lives on
// would keep its port. Every program gets a mark in its environment that only this launch of weft has, so that another
// program that got the same number later is never touched.
const markName = "WEFT_LAUNCH"

type leftover struct {
	Mark string `json:"mark"`
	Pids []int  `json:"pids"`
}

var notes = struct {
	sync.Mutex
	file string
	mark string
	pids map[int]bool
}{mark: rand.Text(), pids: map[int]bool{}}

func marked(env []string) []string { return append(env, markName+"="+notes.mark) }

// note writes down that a program started or ended.
func note(pid int, runs bool) {
	notes.Lock()
	defer notes.Unlock()
	if runs {
		notes.pids[pid] = true
	} else {
		delete(notes.pids, pid)
	}
	if notes.file == "" {
		return
	}
	b, err := json.Marshal(leftover{notes.mark, slices.Sorted(maps.Keys(notes.pids))})
	if err != nil {
		return
	}
	if os.WriteFile(notes.file+".new", b, 0o600) == nil { // without it only the cleaning after a crash is missing
		_ = os.Rename(notes.file+".new", notes.file)
	}
}

// CleanUp ends what a weft that was killed left running, and from now on notes in file what this one starts.
func CleanUp(file string) {
	var old leftover
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &old) == nil && old.Mark != "" && old.Mark != notes.mark {
		endLeftovers(old)
	}
	_ = os.Remove(file)
	notes.Lock()
	notes.file = file
	notes.Unlock()
}

var taken = regexp.MustCompile(`(?i)EADDRINUSE|address already in use|port \d+ is (already )?(in use|taken|being used)|port is already (in use|allocated)|only one usage of each socket address`)
var portIn = regexp.MustCompile(`(?i)(?:port |localhost:|127\.0\.0\.1:|0\.0\.0\.0:|:::|\]:|\*:|address: .*?:)(\d{2,5})\b`)

func hasFold(hay []byte, needle string) bool {
	n := len(needle)
	if len(hay) < n {
		return false
	}
	first := needle[0]
	for i := 0; i <= len(hay)-n; i++ {
		c := hay[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		match := true
		for j := 1; j < n; j++ {
			cj := hay[i+j]
			if cj >= 'A' && cj <= 'Z' {
				cj += 'a' - 'A'
			}
			if cj != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// PortTaken tells whether a program ended because another one has its port, and which.
func PortTaken(output []byte) (port string, ok bool) {
	// Fast zero-alloc check on raw bytes before stripping ANSI escapes or lowercasing.
	if !hasFold(output, "eaddrinuse") && !hasFold(output, "address") && !hasFold(output, "port") && !hasFold(output, "socket") {
		return "", false
	}
	text := Plain(output)
	// This is asked again and again of a program that prints much. Looking for the words first is far quicker than the expression.
	low := strings.ToLower(text)
	if !slices.ContainsFunc([]string{"eaddrinuse", "address already", "port ", "socket address"}, func(w string) bool { return strings.Contains(low, w) }) {
		return "", false
	}
	at := taken.FindStringIndex(text)
	if at == nil {
		return "", false
	}
	// The number is near it, often on the same line.
	near := text[max(0, at[0]-200):min(len(text), at[1]+200)]
	if m := portIn.FindStringSubmatch(near); m != nil {
		return "port " + m[1], true
	}
	return "the port that this one needs", true
}
