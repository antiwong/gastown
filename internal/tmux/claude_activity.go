package tmux

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Hook-reported agent activity (Claude Code).
//
// Idle detection scrapes the pane for the "esc to interrupt" status text
// (busyIndicators). If Claude changes that wording the check fails open and
// nudges start sending Escape into busy agents (gastownhall/gastown#4240).
// Claude's own lifecycle hooks report the same thing structurally:
// UserPromptSubmit / PostToolUse mean a turn is running, Stop / StopFailure /
// Notification(idle_prompt) mean it ended. `gt tap activity <state>` stores
// the latest report in this session environment variable as "<state>@<unix>".
//
// The report is only used as a veto: a fresh "busy" makes IsIdle,
// WaitForIdle and the nudge Escape gate treat the agent as busy even when the
// pane looks idle. It never declares an agent idle on its own, so a missing
// or stale report falls back to exactly the pane behaviour that existed
// before.

// EnvClaudeActivity holds the latest hook-reported activity for a session.
const EnvClaudeActivity = "GT_CLAUDE_ACTIVITY"

// Activity states reported by hooks.
const (
	ActivityBusy    = "busy"    // a turn is running
	ActivityIdle    = "idle"    // the turn ended; at the prompt
	ActivityWaiting = "waiting" // blocked on a permission prompt or user input
)

// ActivityBusyFreshness bounds how long a "busy" report is trusted without a
// refresh. PostToolUse refreshes it on every tool call, so a working agent
// stays fresh; an interrupted turn (no Stop hook) stops vetoing after this.
const ActivityBusyFreshness = 5 * time.Minute

// ValidActivityState reports whether s is a state hooks may record.
func ValidActivityState(s string) bool {
	return s == ActivityBusy || s == ActivityIdle || s == ActivityWaiting
}

// FormatActivity encodes a report for EnvClaudeActivity.
func FormatActivity(state string, at time.Time) string {
	return fmt.Sprintf("%s@%d", state, at.Unix())
}

// ParseActivity decodes an EnvClaudeActivity value.
func ParseActivity(v string) (state string, at time.Time, ok bool) {
	state, ts, found := strings.Cut(strings.TrimSpace(v), "@")
	if !found || !ValidActivityState(state) {
		return "", time.Time{}, false
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sec <= 0 {
		return "", time.Time{}, false
	}
	return state, time.Unix(sec, 0), true
}

// activityVetoesIdle reports whether an EnvClaudeActivity value says the agent
// is busy, recently enough to trust.
func activityVetoesIdle(v string, now time.Time) bool {
	state, at, ok := ParseActivity(v)
	if !ok || state != ActivityBusy {
		return false
	}
	age := now.Sub(at)
	return age >= -time.Minute && age < ActivityBusyFreshness
}

// SetClaudeActivity records a hook-reported activity state on a session.
func (t *Tmux) SetClaudeActivity(session, state string) error {
	if !ValidActivityState(state) {
		return fmt.Errorf("invalid activity state %q", state)
	}
	return t.SetEnvironment(session, EnvClaudeActivity, FormatActivity(state, time.Now()))
}

// hookReportsBusy reports whether the session's hooks say a turn is running.
// Any lookup failure returns false so callers fall back to pane scraping.
func (t *Tmux) hookReportsBusy(session string) bool {
	v, err := t.GetEnvironment(session, EnvClaudeActivity)
	if err != nil {
		return false
	}
	return activityVetoesIdle(v, time.Now())
}
