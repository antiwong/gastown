package cmd

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/steveyegge/gastown/internal/tmux"
)

var tapActivityCmd = &cobra.Command{
	Use:   "activity <busy|idle|waiting>",
	Short: "Record hook-reported Claude activity on this tmux session",
	Long: `Lets Claude Code's lifecycle hooks report whether a turn is running, so
idle detection does not depend only on scraping "esc to interrupt" from the
pane (gastownhall/gastown#4240).

  UserPromptSubmit, PostToolUse           busy
  Stop, StopFailure, Notification(idle)   idle
  Notification(permission / input)        waiting

The state is stored in the session environment (GT_CLAUDE_ACTIVITY). A fresh
"busy" vetoes pane-based idle detection; nothing else changes. This command
skips gt's per-command pre-run work (heartbeat, branch check) because it runs
on every tool call, and it never touches the polecat lifecycle heartbeat.

Always exits 0 and prints nothing.`,
	Args:         cobra.ExactArgs(1),
	RunE:         runTapActivity,
	SilenceUsage: true,
}

func init() {
	tapCmd.AddCommand(tapActivityCmd)
}

func runTapActivity(cmd *cobra.Command, args []string) error {
	state := args[0]
	if !tmux.ValidActivityState(state) || os.Getenv("TMUX") == "" {
		return nil
	}
	session := os.Getenv("GT_SESSION")
	if session == "" {
		session = tmux.CurrentSessionName()
	}
	if session == "" {
		return nil
	}
	_ = tmux.NewTmux().SetClaudeActivity(session, state)
	return nil
}

// isHookHotPath reports whether cmd runs on every tool call and must skip
// persistentPreRun's heavier work.
func isHookHotPath(cmd *cobra.Command) bool {
	return cmd == tapActivityCmd
}
