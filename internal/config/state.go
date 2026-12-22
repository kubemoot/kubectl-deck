package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/gofrs/flock"
)

const (
	envXDGState  = "XDG_STATE_HOME"
	stateName    = "state.json"
	stateLock    = ".state.lock"
	stateSubPath = ".local/state"
)

// StateDir returns the folder of deck's state: $XDG_STATE_HOME/kubectl-deck, or ~/.local/state/kubectl-deck. State is
// what deck remembers for the person (the page open last in each context); the settings is what the person
// wrote, and the runtime locks live in $XDG_RUNTIME_DIR. A relative $XDG_STATE_HOME is ignored.
func StateDir(getenv func(string) string) (string, error) {
	if x := getenv(envXDGState); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, appDir), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no state folder: set %s: %w", envXDGState, err)
	}
	return filepath.Join(home, filepath.FromSlash(stateSubPath), appDir), nil
}

type stateFile struct {
	// Pages maps a kube context to the page last open in it.
	Pages map[string]string `json:"pages,omitempty"`
	// DeclinedLogins maps a kube context to the names of the catalog entries whose login the person said no to, so deck
	// asks once per entry per context.
	DeclinedLogins map[string][]string `json:"declinedLogins,omitempty"`
}

func (s Store) statePath() string { return filepath.Join(s.StateDir, stateName) }

func (s Store) readState() stateFile {
	var st stateFile
	if s.StateDir == "" {
		return st
	}
	if data, err := os.ReadFile(s.statePath()); err == nil {
		_ = json.Unmarshal(data, &st) // a damaged state file is forgotten, never an error
	}
	return st
}

// Page returns the page last open in the kube context, or "".
func (s Store) Page(kubeContext string) string { return s.readState().Pages[kubeContext] }

// SetPage remembers the page open in the kube context. The write holds the state folder's own lock.
func (s Store) SetPage(kubeContext, page string) error {
	return s.updateState("the page", func(st *stateFile) bool {
		if st.Pages[kubeContext] == page {
			return false
		}
		if st.Pages == nil {
			st.Pages = map[string]string{}
		}
		st.Pages[kubeContext] = page
		return true
	})
}

// LoginDeclined says whether the person already answered no to the login question for the entry in the kube context.
func (s Store) LoginDeclined(kubeContext, name string) bool {
	return slices.Contains(s.readState().DeclinedLogins[kubeContext], name)
}

// DeclineLogin remembers the no, in the state and never in the settings: it is something deck remembers, not something
// the person wrote.
func (s Store) DeclineLogin(kubeContext, name string) error {
	return s.updateState("the answer", func(st *stateFile) bool {
		if slices.Contains(st.DeclinedLogins[kubeContext], name) {
			return false
		}
		if st.DeclinedLogins == nil {
			st.DeclinedLogins = map[string][]string{}
		}
		st.DeclinedLogins[kubeContext] = append(st.DeclinedLogins[kubeContext], name)
		return true
	})
}

// updateState changes the state under the state folder's own lock; change says whether it altered anything to write.
func (s Store) updateState(what string, change func(*stateFile) bool) error {
	if s.StateDir == "" {
		return fmt.Errorf("no state folder to remember %s in", what)
	}
	if err := os.MkdirAll(s.StateDir, dirMode); err != nil {
		return err
	}
	l := flock.New(filepath.Join(s.StateDir, stateLock))
	if err := l.Lock(); err != nil {
		return fmt.Errorf("locking the state folder: %w", err)
	}
	defer func() { _ = l.Unlock() }()
	st := s.readState()
	if !change(&st) {
		return nil
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.statePath(), append(data, '\n'))
}
