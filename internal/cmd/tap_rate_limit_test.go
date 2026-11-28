package cmd

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/steveyegge/gastown/internal/quota"
)

func TestApplyRateLimitHook(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	const sess = "gt-crew-bear"

	applyRateLimitHook(root, sess, &rateLimitHookInput{HookEventName: "StopFailure", Error: "server_error"}, now)
	if quota.ReadSignal(root, sess, now) != nil {
		t.Fatal("non-rate-limit StopFailure must not record a signal")
	}

	applyRateLimitHook(root, sess, &rateLimitHookInput{
		SessionID:            "claude-1",
		HookEventName:        "StopFailure",
		Error:                "rate_limit",
		LastAssistantMessage: "You've hit your limit · resets 7pm (America/Los_Angeles)",
	}, now)
	sig := quota.ReadSignal(root, sess, now)
	if sig == nil || sig.ResetsAt != "7pm (America/Los_Angeles)" || sig.ClaudeSessionID != "claude-1" {
		t.Fatalf("signal = %+v", sig)
	}

	applyRateLimitHook(root, sess, &rateLimitHookInput{HookEventName: "Stop"}, now)
	if quota.ReadSignal(root, sess, now) != nil {
		t.Fatal("Stop must clear the signal")
	}
}

func TestApplyRateLimitHook_ErrorDetailsOnly(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	applyRateLimitHook(root, "gt-witness", &rateLimitHookInput{
		HookEventName: "StopFailure",
		Error:         "rate_limit",
		ErrorDetails:  json.RawMessage(`"429: usage limit · resets 3:00 AM PST"`),
	}, now)
	sig := quota.ReadSignal(root, "gt-witness", now)
	if sig == nil || sig.ResetsAt != "3:00 AM PST" {
		t.Fatalf("signal = %+v", sig)
	}
}

func TestRawJSONText(t *testing.T) {
	cases := map[string]string{``: "", `null`: "", `" x "`: "x", `{"a":1}`: `{"a":1}`}
	for in, want := range cases {
		if got := rawJSONText(json.RawMessage(in)); got != want {
			t.Errorf("rawJSONText(%q) = %q, want %q", in, got, want)
		}
	}
}
