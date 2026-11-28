package cmd

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/steveyegge/gastown/internal/quota"
	"github.com/steveyegge/gastown/internal/tmux"
	"github.com/steveyegge/gastown/internal/workspace"
)

var tapRateLimitCmd = &cobra.Command{
	Use:   "rate-limit",
	Short: "Record or clear a Claude rate-limit signal from hook input",
	Long: `Structured rate-limit detection for quota rotation.

Run from Claude Code hooks; reads the hook JSON on stdin:

  StopFailure (error=rate_limit)  records a signal for this tmux session
  Stop                            clears it (the turn succeeded)

` + "`gt quota scan/rotate/watch`" + ` and the stuck-agent check trust the signal before
scraping the tmux pane, so detection no longer depends on Claude's on-screen
wording. Signals are stored under <town>/.runtime/quota-signals/ and expire
after 6 hours.

Always exits 0 and prints nothing: a hook must never disturb the agent.`,
	RunE:         runTapRateLimit,
	SilenceUsage: true,
}

func init() {
	tapCmd.AddCommand(tapRateLimitCmd)
}

// rateLimitHookInput is the subset of Claude Code hook input this tap reads.
// StopFailure adds error, error_details and last_assistant_message to the
// common fields (Claude Code 2.1.332).
type rateLimitHookInput struct {
	SessionID            string          `json:"session_id"`
	HookEventName        string          `json:"hook_event_name"`
	Error                string          `json:"error"`
	ErrorDetails         json.RawMessage `json:"error_details"`
	LastAssistantMessage string          `json:"last_assistant_message"`
}

const tapRateLimitStdinTimeout = 2 * time.Second

func runTapRateLimit(cmd *cobra.Command, args []string) error {
	input := readRateLimitHookInput(os.Stdin, tapRateLimitStdinTimeout)
	if input == nil {
		return nil
	}
	session := os.Getenv("GT_SESSION")
	if session == "" {
		session = tmux.CurrentSessionName()
	}
	townRoot, _, _ := workspace.FindFromCwdWithFallback()
	if townRoot == "" {
		townRoot = os.Getenv("GT_TOWN_ROOT")
	}
	if session == "" || townRoot == "" {
		return nil // not a Gas Town agent session
	}
	applyRateLimitHook(townRoot, session, input, time.Now())
	return nil
}

// applyRateLimitHook records or clears the session's signal. Errors are
// dropped on purpose; quota scanning falls back to the pane when no signal
// exists.
func applyRateLimitHook(townRoot, session string, in *rateLimitHookInput, now time.Time) {
	switch in.HookEventName {
	case "StopFailure":
		if in.Error != "rate_limit" {
			return
		}
		text := in.LastAssistantMessage
		if details := rawJSONText(in.ErrorDetails); details != "" {
			text = strings.TrimSpace(text + "\n" + details)
		}
		_ = quota.WriteSignal(townRoot, quota.NewRateLimitSignal(session, in.SessionID, in.Error, text, now))
	case "Stop":
		_ = quota.ClearSignal(townRoot, session)
	}
}

// rawJSONText renders error_details whether Claude sends it as a JSON string
// or as an object.
func rawJSONText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return string(raw)
}

func readRateLimitHookInput(r *os.File, timeout time.Duration) *rateLimitHookInput {
	if stat, err := r.Stat(); err != nil || stat.Mode()&os.ModeCharDevice != 0 {
		return nil
	}
	ch := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(io.LimitReader(r, 4<<20))
		ch <- data
	}()
	var data []byte
	select {
	case data = <-ch:
	case <-time.After(timeout):
		return nil // runtime piped stdin but sent nothing; the reader goroutine dies with the process
	}
	var in rateLimitHookInput
	if err := json.Unmarshal(data, &in); err != nil {
		return nil
	}
	return &in
}
