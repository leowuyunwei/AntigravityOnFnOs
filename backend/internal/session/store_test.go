package session

import (
	"path/filepath"
	"testing"
	"time"
)

func TestCloneSessionDeepCopyIsolation(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "nested", "sessions.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	sess, err := store.Create("深拷贝测试", "/vol1", []string{"/vol2"}, "model-a", "high", "default")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	now := time.Now()
	sess, err = store.Update(sess.ID, func(cur *Session) {
		cur.Archived = true
		cur.ArchivedAt = &now
		cur.Messages = []Message{
			{
				ID:      "m1",
				Role:    "assistant",
				Content: "hello",
				Attachments: []Attachment{
					{ID: "a1", Name: "f.txt"},
				},
				ToolCalls: []ToolCall{
					{ID: "t1", Name: "run"},
				},
				Usage: &TokenUsage{InputTokens: 10, OutputTokens: 20, TotalTokens: 30},
			},
		}
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	// Mutate returned deep copy and verify store remains unaffected.
	sess.ExtraDirs[0] = "/mutated"
	sess.Messages[0].Attachments[0].Name = "hacked"
	sess.Messages[0].ToolCalls[0].Name = "hacked"
	sess.Messages[0].Usage.TotalTokens = 999
	*sess.ArchivedAt = now.Add(24 * time.Hour)

	fresh, err := store.Get(sess.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if fresh.ExtraDirs[0] != "/vol2" {
		t.Fatalf("ExtraDirs mutated: %v", fresh.ExtraDirs)
	}
	if fresh.Messages[0].Attachments[0].Name != "f.txt" {
		t.Fatalf("Attachments mutated: %+v", fresh.Messages[0].Attachments)
	}
	if fresh.Messages[0].ToolCalls[0].Name != "run" {
		t.Fatalf("ToolCalls mutated: %+v", fresh.Messages[0].ToolCalls)
	}
	if fresh.Messages[0].Usage.TotalTokens != 30 {
		t.Fatalf("Usage mutated: %+v", fresh.Messages[0].Usage)
	}
	if !fresh.ArchivedAt.Equal(now) {
		t.Fatalf("ArchivedAt mutated: got %v want %v", fresh.ArchivedAt, now)
	}
}

func TestUpdatePreserveTimestamp(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "sessions.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	sess, err := store.Create("ts", "/vol1", nil, "", "", "default")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	orig := sess.UpdatedAt
	time.Sleep(10 * time.Millisecond)

	updated, err := store.UpdatePreserveTimestamp(sess.ID, func(cur *Session) {
		cur.Archived = true
	})
	if err != nil {
		t.Fatalf("UpdatePreserveTimestamp: %v", err)
	}
	if !updated.Archived || !updated.UpdatedAt.Equal(orig) {
		t.Fatalf("expected UpdatedAt preserved (%v), got %v", orig, updated.UpdatedAt)
	}
}
