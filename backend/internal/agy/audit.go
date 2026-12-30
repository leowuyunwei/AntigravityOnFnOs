package agy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxAuditEntries = 200

// AutoApproveAuditEntry records a single safe auto-approve policy decision.
type AutoApproveAuditEntry struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	SessionID string    `json:"session_id,omitempty"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Decision  string    `json:"decision"` // approved | blocked
	Reason    string    `json:"reason,omitempty"`
	Workspace string    `json:"workspace,omitempty"`
}

type auditLog struct {
	mu       sync.Mutex
	filePath string
	loaded   bool
	entries  []AutoApproveAuditEntry
	seq      int64
}

func newAuditLog(filePath string) *auditLog {
	return &auditLog{filePath: filePath}
}

func (l *auditLog) loadLocked() {
	if l.loaded {
		return
	}
	l.loaded = true
	if l.filePath == "" {
		return
	}
	data, err := os.ReadFile(l.filePath)
	if err != nil {
		return
	}
	var list []AutoApproveAuditEntry
	if err := json.Unmarshal(data, &list); err != nil {
		return
	}
	if len(list) > maxAuditEntries {
		list = list[len(list)-maxAuditEntries:]
	}
	l.entries = list
}

func (l *auditLog) saveLocked() error {
	if l.filePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(l.filePath), 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l.entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := l.filePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.filePath)
}

func (l *auditLog) Record(e AutoApproveAuditEntry) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()

	l.seq++
	if e.ID == "" {
		e.ID = fmt.Sprintf("aud-%d-%d", time.Now().UnixNano(), l.seq)
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	l.entries = append(l.entries, e)
	if len(l.entries) > maxAuditEntries {
		l.entries = append([]AutoApproveAuditEntry(nil), l.entries[len(l.entries)-maxAuditEntries:]...)
	}
	_ = l.saveLocked()
}

func (l *auditLog) List(limit int) []AutoApproveAuditEntry {
	if l == nil {
		return []AutoApproveAuditEntry{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()

	if limit <= 0 || limit > maxAuditEntries {
		limit = 100
	}
	n := len(l.entries)
	if n == 0 {
		return []AutoApproveAuditEntry{}
	}
	if limit > n {
		limit = n
	}
	out := make([]AutoApproveAuditEntry, 0, limit)
	for i := n - 1; i >= n-limit; i-- {
		out = append(out, l.entries[i])
	}
	return out
}

func (l *auditLog) Clear() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loaded = true
	l.entries = nil
	return l.saveLocked()
}

func (m *Manager) recordAutoApproveAudit(e AutoApproveAuditEntry) {
	if m == nil || m.audit == nil {
		return
	}
	m.audit.Record(e)
}

func (m *Manager) ListAutoApproveAudit(limit int) []AutoApproveAuditEntry {
	if m == nil || m.audit == nil {
		return []AutoApproveAuditEntry{}
	}
	return m.audit.List(limit)
}

func (m *Manager) ClearAutoApproveAudit() error {
	if m == nil || m.audit == nil {
		return nil
	}
	return m.audit.Clear()
}
