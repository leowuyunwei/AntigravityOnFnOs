package agy

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoApproveExtraBlocked(t *testing.T) {
	tmpRoot := t.TempDir()
	workspace := filepath.Join(tmpRoot, "ws")

	rawFFmpeg, _ := json.Marshal(map[string]string{"command": "ffmpeg -i a.mov b.mp4"})
	rawLS, _ := json.Marshal(map[string]string{"command": "ls -la"})

	d1 := evaluateSafeAutoApprove(safeApproveInput{
		Kind:         "execute",
		RawInput:     rawFFmpeg,
		Workspace:    workspace,
		ExtraBlocked: []string{"ffmpeg"},
	})
	if d1.Allowed {
		t.Fatalf("expected ffmpeg blocked by ExtraBlocked")
	}
	if !strings.Contains(d1.Reason, "拦截名单") {
		t.Fatalf("expected admin blocklist reason, got %q", d1.Reason)
	}

	d2 := evaluateSafeAutoApprove(safeApproveInput{
		Kind:         "execute",
		RawInput:     rawLS,
		Workspace:    workspace,
		ExtraBlocked: []string{"ffmpeg"},
	})
	if !d2.Allowed {
		t.Fatalf("expected ls allowed despite ExtraBlocked=[ffmpeg], got %q", d2.Reason)
	}
}

func TestAuditLogPersistenceCapAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auto_approve_audit.json")
	log1 := newAuditLog(path)

	for i := 0; i < 215; i++ {
		decision := "approved"
		reason := ""
		if i%2 == 0 {
			decision = "blocked"
			reason = "系统危险指令"
		}
		log1.Record(AutoApproveAuditEntry{
			SessionID: "sess-1",
			Title:     fmt.Sprintf("op-%d", i),
			Decision:  decision,
			Reason:    reason,
		})
	}

	list := log1.List(200)
	if len(list) != maxAuditEntries {
		t.Fatalf("expected capped at %d entries, got %d", maxAuditEntries, len(list))
	}
	if list[0].Title != "op-214" {
		t.Fatalf("expected newest entry op-214 first, got %q", list[0].Title)
	}
	if list[len(list)-1].Title != "op-15" {
		t.Fatalf("expected oldest retained entry op-15 last, got %q", list[len(list)-1].Title)
	}

	// Reload from disk.
	log2 := newAuditLog(path)
	reloaded := log2.List(5)
	if len(reloaded) != 5 || reloaded[0].Title != "op-214" {
		t.Fatalf("unexpected reloaded entries: %+v", reloaded)
	}

	if err := log2.Clear(); err != nil {
		t.Fatalf("clear failed: %v", err)
	}
	log3 := newAuditLog(path)
	if got := log3.List(10); len(got) != 0 {
		t.Fatalf("expected empty after clear and reload, got %d", len(got))
	}
}
