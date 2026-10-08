package agents

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Session au premier plan : l'app qui la contient (terminal, VS Code…) est
// celle que l'utilisateur regarde. Il voit déjà la session : rien n'est
// poussé au Beacon, et ce qui y est affiché est levé. Seul l'app compte, pas
// l'onglet ; une session sous tmux (détachée du terminal) n'est jamais au
// premier plan.

// focusTimeout : au-delà, l'app au premier plan est inconnue.
const focusTimeout = 500 * time.Millisecond

var lsappinfoPID = regexp.MustCompile(`"pid"=(\d+)`)

// frontApp : processus de l'app au premier plan (macOS, `lsappinfo`) ; 0 :
// inconnu (autre système, erreur).
func frontApp() int {
	ctx, cancel := context.WithTimeout(context.Background(), focusTimeout)
	defer cancel()
	asn, err := exec.CommandContext(ctx, "lsappinfo", "front").Output()
	if err != nil {
		return 0
	}
	out, err := exec.CommandContext(ctx, "lsappinfo", "info", "-only", "pid", strings.TrimSpace(string(asn))).Output()
	if err != nil {
		return 0
	}
	m := lsappinfoPID.FindSubmatch(out)
	if m == nil {
		return 0
	}
	pid, _ := strconv.Atoi(string(m[1]))
	return pid
}

// processParents : parent de chaque processus (`ps`) ; nil : inconnu.
func processParents() map[int]int {
	ctx, cancel := context.WithTimeout(context.Background(), focusTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	parents := map[int]int{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 == nil && err2 == nil {
			parents[pid] = ppid
		}
	}
	return parents
}

// ancestors : `pid` et ses ascendants, jusqu'à launchd exclu.
func ancestors(pid int, parents map[int]int) []int {
	var out []int
	for seen := 0; pid > 1 && seen < 64; seen++ {
		out = append(out, pid)
		next, ok := parents[pid]
		if !ok {
			break
		}
		pid = next
	}
	return out
}

// focus : ce qui dit, à un relevé, quelles sessions sont au premier plan.
// Les ascendants d'une session ne changent pas : relus une fois par
// processus, oubliés avec lui.
type focus struct {
	front   func() int           // nil : frontApp
	parents func() map[int]int   // nil : processParents
	lineage map[int]map[int]bool // session → ascendants
	app     int                  // app au premier plan à ce relevé ; 0 : inconnue
}

// refresh relit l'app au premier plan ; `pids` : sessions vues à ce relevé.
func (f *focus) refresh(pids []int) {
	front := f.front
	if front == nil {
		front = frontApp
	}
	f.app = front()
	kept := map[int]map[int]bool{}
	var parents map[int]int
	for _, pid := range pids {
		if line, ok := f.lineage[pid]; ok {
			kept[pid] = line
			continue
		}
		if parents == nil {
			read := f.parents
			if read == nil {
				read = processParents
			}
			if parents = read(); parents == nil {
				continue // réessayé au prochain relevé
			}
		}
		line := map[int]bool{}
		for _, p := range ancestors(pid, parents) {
			line[p] = true
		}
		kept[pid] = line
	}
	f.lineage = kept
}

// focused : vrai si la session `pid` est dans l'app au premier plan.
func (f *focus) focused(pid int) bool {
	return f.app > 1 && f.lineage[pid][f.app]
}
