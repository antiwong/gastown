package tmux

import (
	"testing"
	"time"
)

func TestParseActivity(t *testing.T) {
	at := time.Unix(1795868592, 0)
	state, got, ok := ParseActivity(FormatActivity(ActivityBusy, at))
	if !ok || state != ActivityBusy || !got.Equal(at) {
		t.Fatalf("round trip = %q %v %v", state, got, ok)
	}
	for _, bad := range []string{"", "busy", "busy@", "busy@x", "busy@0", "sleeping@1795868592", "@1795868592"} {
		if _, _, ok := ParseActivity(bad); ok {
			t.Errorf("ParseActivity(%q) should fail", bad)
		}
	}
}

func TestActivityVetoesIdle(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		v    string
		want bool
	}{
		{"fresh busy", FormatActivity(ActivityBusy, now.Add(-time.Minute)), true},
		{"stale busy (interrupted turn)", FormatActivity(ActivityBusy, now.Add(-ActivityBusyFreshness-time.Second)), false},
		{"idle", FormatActivity(ActivityIdle, now), false},
		{"waiting", FormatActivity(ActivityWaiting, now), false},
		{"unset", "", false},
		{"garbage", "busy@later", false},
		{"far future clock skew", FormatActivity(ActivityBusy, now.Add(time.Hour)), false},
	}
	for _, tc := range cases {
		if got := activityVetoesIdle(tc.v, now); got != tc.want {
			t.Errorf("%s: activityVetoesIdle(%q) = %v, want %v", tc.name, tc.v, got, tc.want)
		}
	}
}

// TestIsIdle_HookBusyVeto drives a real tmux session whose pane shows an idle
// prompt: a fresh hook-reported "busy" must make it non-idle, and an "idle"
// report must not change the pane-based answer.
func TestIsIdle_HookBusyVeto(t *testing.T) {
	tm := newTestTmux(t)
	session := "gt-test-activity-" + t.Name()
	_ = tm.KillSession(session)
	if err := tm.NewSession(session, ""); err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer func() { _ = tm.KillSession(session) }()
	if _, err := tm.run("send-keys", "-t", session, "clear; printf '"+DefaultReadyPromptPrefix+"\\n'", "Enter"); err != nil {
		t.Fatalf("send-keys: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !tm.IsIdle(session) {
		if time.Now().After(deadline) {
			t.Skip("pane never rendered an idle prompt in this environment")
		}
		time.Sleep(100 * time.Millisecond)
	}

	if err := tm.SetClaudeActivity(session, ActivityBusy); err != nil {
		t.Fatalf("SetClaudeActivity: %v", err)
	}
	if tm.IsIdle(session) {
		t.Error("fresh hook busy report must veto pane-based idle")
	}
	if tm.shouldSendEscape(session) {
		t.Error("fresh hook busy report must suppress the nudge Escape")
	}
	if err := tm.WaitForIdle(session, 600*time.Millisecond); err == nil {
		t.Error("WaitForIdle must not report idle while hooks say busy")
	}

	if err := tm.SetClaudeActivity(session, ActivityIdle); err != nil {
		t.Fatalf("SetClaudeActivity: %v", err)
	}
	if !tm.IsIdle(session) {
		t.Error("hook idle report must leave pane-based idle detection unchanged")
	}

	stale := FormatActivity(ActivityBusy, time.Now().Add(-ActivityBusyFreshness-time.Minute))
	if err := tm.SetEnvironment(session, EnvClaudeActivity, stale); err != nil {
		t.Fatalf("SetEnvironment: %v", err)
	}
	if !tm.IsIdle(session) {
		t.Error("stale busy report must fall back to the pane")
	}
}
