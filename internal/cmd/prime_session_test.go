package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestReadHookSessionID_EnvTakesPriority verifies GT_SESSION_ID env var is
// returned without touching stdin or persisted files.
func TestReadHookSessionID_EnvTakesPriority(t *testing.T) {
	want := "env-session-abc123"
	t.Setenv("GT_SESSION_ID", want)
	t.Setenv("CLAUDE_SESSION_ID", "should-not-use-this")

	id, _ := readHookSessionID()
	if id != want {
		t.Errorf("readHookSessionID() = %q, want %q", id, want)
	}
}

// TestReadHookSessionID_ClaudeSessionIDFallback verifies CLAUDE_SESSION_ID
// is used when GT_SESSION_ID is unset.
func TestReadHookSessionID_ClaudeSessionIDFallback(t *testing.T) {
	want := "claude-session-xyz"
	t.Setenv("GT_SESSION_ID", "")
	t.Setenv("CLAUDE_SESSION_ID", want)

	id, _ := readHookSessionID()
	if id != want {
		t.Errorf("readHookSessionID() = %q, want %q", id, want)
	}
}

// TestReadHookSessionID_PersistedFileFallback verifies the persisted
// .runtime/session_id file is used when env vars are unset.
func TestReadHookSessionID_PersistedFileFallback(t *testing.T) {
	want := "persisted-session-456"
	t.Setenv("GT_SESSION_ID", "")
	t.Setenv("CLAUDE_SESSION_ID", "")

	// Write a persisted session file in cwd (ReadPersistedSessionID checks cwd first)
	dir := t.TempDir()
	runtimeDir := filepath.Join(dir, ".runtime")
	if err := os.MkdirAll(runtimeDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	content := fmt.Sprintf("%s\n%s\n", want, time.Now().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(runtimeDir, "session_id"), []byte(content), 0644); err != nil {
		t.Fatalf("write session_id: %v", err)
	}

	// Change to the temp dir so ReadPersistedSessionID finds it via cwd
	origDir, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { os.Chdir(origDir) })

	id, _ := readHookSessionID()
	if id != want {
		t.Errorf("readHookSessionID() = %q, want %q", id, want)
	}
}

// TestReadHookSessionID_SourceFromEnv verifies GT_HOOK_SOURCE env var
// populates the source return value.
func TestReadHookSessionID_SourceFromEnv(t *testing.T) {
	t.Setenv("GT_SESSION_ID", "some-id")
	t.Setenv("GT_HOOK_SOURCE", "compact")

	_, source := readHookSessionID()
	if source != "compact" {
		t.Errorf("source = %q, want %q", source, "compact")
	}
}

// TestReadHookSessionID_AutoGeneratesFallback verifies a UUID is generated
// when no env vars, stdin, or persisted file are available.
func TestReadHookSessionID_AutoGeneratesFallback(t *testing.T) {
	t.Setenv("GT_SESSION_ID", "")
	t.Setenv("CLAUDE_SESSION_ID", "")

	// Use a temp dir with no .runtime/session_id
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { os.Chdir(origDir) })

	id, _ := readHookSessionID()
	if id == "" {
		t.Error("readHookSessionID() returned empty string, want auto-generated UUID")
	}
	// Should look like a UUID (36 chars with hyphens)
	if len(id) != 36 {
		t.Errorf("auto-generated id %q doesn't look like a UUID (len=%d)", id, len(id))
	}
}

// withHookStdin feeds payload to os.Stdin through a pipe for the duration of fn,
// mimicking how Claude Code delivers hook input.
func withHookStdin(t *testing.T, payload string, fn func()) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	if _, err := w.WriteString(payload); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old; r.Close() }()
	fn()
}

// TestReadHookSessionID_ClaudePreCompactDetected verifies the hook event name is
// captured so a Claude PreCompact prime can be suppressed. The payload mirrors
// what Claude Code 2.1.332 actually sends: "trigger", and no "source".
func TestReadHookSessionID_ClaudePreCompactDetected(t *testing.T) {
	t.Setenv("GT_SESSION_ID", "")
	t.Setenv("CLAUDE_SESSION_ID", "")
	t.Setenv("GT_HOOK_SOURCE", "")

	cases := []struct {
		name, payload string
		want          bool
	}{
		{"claude PreCompact", `{"session_id":"s1","hook_event_name":"PreCompact","trigger":"auto"}`, true},
		{"claude SessionStart compact", `{"session_id":"s1","hook_event_name":"SessionStart","source":"compact"}`, false},
		{"gemini PreCompress", `{"session_id":"s1","hook_event_name":"PreCompress"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withHookStdin(t, tc.payload, func() {
				id, _ := readHookSessionID()
				if id != "s1" {
					t.Fatalf("session id = %q, want s1", id)
				}
			})
			if got := isClaudePreCompactHook(); got != tc.want {
				t.Errorf("isClaudePreCompactHook() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestHandlePrimeHookMode_ClaudePreCompactSilent verifies a Claude PreCompact
// hook prints nothing: whatever it prints is carried into the compacted context.
func TestHandlePrimeHookMode_ClaudePreCompactSilent(t *testing.T) {
	t.Setenv("GT_SESSION_ID", "")
	t.Setenv("CLAUDE_SESSION_ID", "")
	t.Setenv("GT_HOOK_SOURCE", "")
	t.Setenv("TMUX", "")
	oldDry := primeDryRun
	primeDryRun = true
	defer func() { primeDryRun = oldDry }()

	dir := t.TempDir()
	var out string
	withHookStdin(t, `{"session_id":"s2","hook_event_name":"PreCompact","trigger":"manual"}`, func() {
		out = captureStdout(t, func() { handlePrimeHookMode(dir, dir) })
	})
	if out != "" {
		t.Errorf("PreCompact hook produced output %q, want none", out)
	}

	withHookStdin(t, `{"session_id":"s3","hook_event_name":"SessionStart","source":"compact"}`, func() {
		out = captureStdout(t, func() { handlePrimeHookMode(dir, dir) })
	})
	if out == "" {
		t.Error("SessionStart(compact) hook should still print session beacon lines")
	}
}
