package quota

import (
	"testing"
	"time"
)

func TestSignal_WriteReadClear(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	sig := NewRateLimitSignal("gt-crew-bear", "abc", "rate_limit",
		"\nYou've hit your limit · resets 7pm (America/Los_Angeles)\nmore", now)
	if sig.Message != "You've hit your limit · resets 7pm (America/Los_Angeles)" {
		t.Errorf("Message = %q", sig.Message)
	}
	if sig.ResetsAt != "7pm (America/Los_Angeles)" {
		t.Errorf("ResetsAt = %q", sig.ResetsAt)
	}
	if err := WriteSignal(root, sig); err != nil {
		t.Fatal(err)
	}
	got := ReadSignal(root, "gt-crew-bear", now.Add(time.Minute))
	if got == nil || got.ClaudeSessionID != "abc" || got.Error != "rate_limit" {
		t.Fatalf("ReadSignal = %+v", got)
	}
	if ReadSignal(root, "gt-other", now) != nil {
		t.Error("signal leaked to another session")
	}
	if err := ClearSignal(root, "gt-crew-bear"); err != nil {
		t.Fatal(err)
	}
	if ReadSignal(root, "gt-crew-bear", now) != nil {
		t.Error("signal survived ClearSignal")
	}
	if err := ClearSignal(root, "gt-crew-bear"); err != nil {
		t.Errorf("clearing a missing signal should not error: %v", err)
	}
}

func TestSignal_Expires(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	if err := WriteSignal(root, NewRateLimitSignal("gt-witness", "", "rate_limit", "limit", now)); err != nil {
		t.Fatal(err)
	}
	if ReadSignal(root, "gt-witness", now.Add(SignalMaxAge-time.Minute)) == nil {
		t.Error("signal should still be valid just inside SignalMaxAge")
	}
	if ReadSignal(root, "gt-witness", now.Add(SignalMaxAge+time.Minute)) != nil {
		t.Error("signal older than SignalMaxAge must be ignored")
	}
}

func TestSignal_RejectsPathTraversal(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"", "../x", "a/b", `a\b`} {
		if err := WriteSignal(root, Signal{Session: bad, At: time.Now()}); err == nil {
			t.Errorf("WriteSignal(%q) should fail", bad)
		}
	}
}

func TestScanSession_HookSignalBeatsCleanPane(t *testing.T) {
	setupTestRegistry(t)
	root := t.TempDir()
	tm := &mockTmux{
		sessions:    []string{"gt-crew-bear", "gt-witness"},
		paneContent: map[string]string{"gt-crew-bear": "⏺ all good", "gt-witness": "⏺ all good"},
	}
	s, err := NewScanner(tm, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.WithSignalRoot(root)
	if err := WriteSignal(root, NewRateLimitSignal("gt-crew-bear", "", "rate_limit",
		"Limit reached · resets 3:00 AM PST", time.Now())); err != nil {
		t.Fatal(err)
	}
	results, err := s.ScanAll()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ScanResult{}
	for _, r := range results {
		byName[r.Session] = r
	}
	if r := byName["gt-crew-bear"]; !r.RateLimited || r.ResetsAt != "3:00 AM PST" {
		t.Errorf("signalled session: %+v", r)
	}
	if byName["gt-witness"].RateLimited {
		t.Error("unsignalled session with a clean pane must not be rate-limited")
	}
}

func TestScanSession_PaneFallbackWithoutSignal(t *testing.T) {
	setupTestRegistry(t)
	tm := &mockTmux{
		sessions:    []string{"gt-witness"},
		paneContent: map[string]string{"gt-witness": "You've hit your limit · resets 9pm (America/Los_Angeles)"},
	}
	s, err := NewScanner(tm, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.WithSignalRoot(t.TempDir())
	results, err := s.ScanAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].RateLimited {
		t.Errorf("pane fallback should still detect the limit: %+v", results)
	}
}
