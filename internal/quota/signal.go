package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/steveyegge/gastown/internal/atomicfile"
	"github.com/steveyegge/gastown/internal/constants"
)

// Hook-reported rate-limit signals.
//
// Claude Code fires a StopFailure hook (matcher "rate_limit") when a turn ends
// on a rate limit. `gt tap rate-limit` records that as a per-session signal
// file, and the Scanner trusts it ahead of scraping the tmux pane, which breaks
// whenever Claude's on-screen wording changes. The pane regexes remain the
// fallback for non-Claude runtimes and for installs whose hooks are not synced.
//
// A signal is cleared by the session's next successful turn (Stop hook), by a
// rotation of that session, or by expiring after SignalMaxAge.

// SignalMaxAge bounds how long an uncleared signal is trusted. Claude usage
// windows are 5 hours, so a signal older than this cannot describe a current
// limit.
const SignalMaxAge = 6 * time.Hour

// Signal is a rate-limit report written by a Claude Code StopFailure hook.
type Signal struct {
	Session         string    `json:"session"`                     // tmux session name
	ClaudeSessionID string    `json:"claude_session_id,omitempty"` // Claude Code session_id
	Error           string    `json:"error"`                       // StopFailure error type, e.g. "rate_limit"
	Message         string    `json:"message,omitempty"`           // first line of Claude's error text
	ResetsAt        string    `json:"resets_at,omitempty"`         // parsed reset time, if present
	At              time.Time `json:"at"`
}

// SignalDir is where per-session signal files live.
func SignalDir(townRoot string) string {
	return filepath.Join(constants.TownRuntimePath(townRoot), "quota-signals")
}

func signalPath(townRoot, session string) (string, error) {
	if session == "" || strings.ContainsAny(session, `/\`) || strings.Contains(session, "..") {
		return "", fmt.Errorf("invalid session name %q", session)
	}
	return filepath.Join(SignalDir(townRoot), session+".json"), nil
}

// NewRateLimitSignal builds a Signal from the StopFailure error text, taking
// the first non-empty line as the message and parsing any "resets ..." time.
func NewRateLimitSignal(session, claudeSessionID, errType, text string, now time.Time) Signal {
	sig := Signal{Session: session, ClaudeSessionID: claudeSessionID, Error: errType, At: now.UTC()}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if sig.Message == "" {
			sig.Message = truncate(line, 300)
		}
		if sig.ResetsAt == "" {
			sig.ResetsAt = parseResetTime(line)
		}
	}
	return sig
}

// WriteSignal records sig for its session, replacing any earlier signal.
func WriteSignal(townRoot string, sig Signal) error {
	path, err := signalPath(townRoot, sig.Session)
	if err != nil {
		return err
	}
	return atomicfile.EnsureDirAndWriteJSON(path, sig)
}

// ReadSignal returns the session's current signal, or nil when there is none,
// it cannot be parsed, or it is older than SignalMaxAge relative to now.
func ReadSignal(townRoot, session string, now time.Time) *Signal {
	path, err := signalPath(townRoot, session)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var sig Signal
	if err := json.Unmarshal(data, &sig); err != nil {
		return nil
	}
	if sig.At.IsZero() || now.Sub(sig.At) > SignalMaxAge {
		return nil
	}
	return &sig
}

// ClearSignal removes the session's signal. Missing signals are not an error.
func ClearSignal(townRoot, session string) error {
	path, err := signalPath(townRoot, session)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
