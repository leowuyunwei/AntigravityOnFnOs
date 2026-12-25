package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

const runSubscriberBuffer = 512

var ErrRunAlreadyActive = errors.New("当前会话正在执行任务中，请等待完成或先停止生成")

type chatRunnerFunc func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error)

// ChatRunSnapshot represents the live state of an active (or just-finished) chat turn.
type ChatRunSnapshot struct {
	RunID          string                  `json:"run_id"`
	SessionID      string                  `json:"session_id"`
	Status         string                  `json:"status"` // running | done | error | cancelled
	ConversationID string                  `json:"conversation_id,omitempty"`
	Content        string                  `json:"content"`
	Thinking       string                  `json:"thinking,omitempty"`
	ToolCalls      []session.ToolCall      `json:"tool_calls,omitempty"`
	PendingPerms   []agy.PermissionRequest `json:"pending_permissions,omitempty"`
	Usage          *session.TokenUsage     `json:"usage,omitempty"`
	Error          string                  `json:"error,omitempty"`
	StartedAt      time.Time               `json:"started_at"`
	FinishedAt     *time.Time              `json:"finished_at,omitempty"`
	Seq            int64                   `json:"seq"`
}

// runStreamEvent is a backward-compatible superset of agy.ChatEvent with snapshot support.
type runStreamEvent struct {
	Type              string                 `json:"type"`
	RunID             string                 `json:"run_id,omitempty"`
	Seq               int64                  `json:"seq,omitempty"`
	ConversationID    string                 `json:"conversation_id,omitempty"`
	Delta             string                 `json:"delta,omitempty"`
	ToolCall          *session.ToolCall      `json:"tool_call,omitempty"`
	PermissionRequest *agy.PermissionRequest `json:"permission_request,omitempty"`
	Usage             *session.TokenUsage    `json:"usage,omitempty"`
	Error             string                 `json:"error,omitempty"`
	Snapshot          *ChatRunSnapshot       `json:"snapshot,omitempty"`
}

type runSubscriber struct {
	ch chan runStreamEvent
}

type chatRun struct {
	id        string
	sessionID string
	ctx       context.Context
	cancel    context.CancelFunc
	startedAt time.Time

	mu             sync.Mutex
	status         string
	conversationID string
	content        strings.Builder
	thinking       strings.Builder
	toolCalls      []session.ToolCall
	toolIndex      map[string]int
	pendingPerms   []agy.PermissionRequest
	usage          *session.TokenUsage
	errMsg         string
	errorEmitted   bool
	seq            int64
	finishedAt     *time.Time
	done           bool
	doneCh         chan struct{}
	subs           map[*runSubscriber]struct{}
}

func (r *chatRun) onEvent(ev agy.ChatEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return
	}

	// Defer broadcasting "done" until executeChatRun persists the final message
	// and calls finish().
	if ev.Type == "done" {
		if ev.ConversationID != "" {
			r.conversationID = ev.ConversationID
		}
		if ev.Usage != nil {
			r.usage = cloneTokenUsage(ev.Usage)
		}
		return
	}

	out := runStreamEvent{
		Type:           ev.Type,
		RunID:          r.id,
		ConversationID: ev.ConversationID,
		Delta:          ev.Delta,
		Error:          ev.Error,
	}

	switch ev.Type {
	case "meta":
		if ev.ConversationID != "" {
			r.conversationID = ev.ConversationID
		}

	case "thinking":
		if ev.Delta != "" {
			r.thinking.WriteString(ev.Delta)
		}

	case "text":
		if ev.Delta != "" {
			r.content.WriteString(ev.Delta)
		}

	case "tool_call", "tool_result":
		if ev.ToolCall != nil {
			tc := *ev.ToolCall
			if tc.ID != "" {
				if idx, ok := r.toolIndex[tc.ID]; ok {
					existing := &r.toolCalls[idx]
					if tc.Name != "" {
						existing.Name = tc.Name
					}
					if tc.Input != "" {
						existing.Input = tc.Input
					}
					if tc.Output != "" {
						existing.Output = tc.Output
					}
					if tc.Status != "" {
						existing.Status = tc.Status
					}
					tc = *existing
				} else {
					r.toolIndex[tc.ID] = len(r.toolCalls)
					r.toolCalls = append(r.toolCalls, tc)
				}
			} else {
				r.toolCalls = append(r.toolCalls, tc)
			}
			tcCopy := tc
			out.ToolCall = &tcCopy
		}

	case "permission_request":
		if ev.PermissionRequest != nil {
			pr := clonePermissionRequest(*ev.PermissionRequest)
			replaced := false
			for i := range r.pendingPerms {
				if r.pendingPerms[i].RequestID == pr.RequestID {
					r.pendingPerms[i] = pr
					replaced = true
					break
				}
			}
			if !replaced {
				r.pendingPerms = append(r.pendingPerms, pr)
			}
			prCopy := clonePermissionRequest(pr)
			out.PermissionRequest = &prCopy
		}

	case "permission_resolved":
		if ev.PermissionRequest != nil {
			rid := ev.PermissionRequest.RequestID
			for i := range r.pendingPerms {
				if r.pendingPerms[i].RequestID == rid {
					r.pendingPerms = append(r.pendingPerms[:i], r.pendingPerms[i+1:]...)
					break
				}
			}
			prCopy := clonePermissionRequest(*ev.PermissionRequest)
			out.PermissionRequest = &prCopy
		}

	case "usage":
		if ev.Usage != nil {
			r.usage = cloneTokenUsage(ev.Usage)
			out.Usage = cloneTokenUsage(ev.Usage)
		}

	case "error":
		if ev.Error != "" {
			r.errMsg = ev.Error
		}
		r.errorEmitted = true
	}

	r.seq++
	out.Seq = r.seq
	r.broadcastLocked(out)
}

func (r *chatRun) finish(status, convID string, usage *session.TokenUsage, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return
	}

	now := time.Now()
	r.status = status
	r.finishedAt = &now
	r.pendingPerms = nil
	if convID != "" {
		r.conversationID = convID
	}
	if usage != nil {
		r.usage = cloneTokenUsage(usage)
	}
	if errMsg != "" {
		r.errMsg = errMsg
	}

	if r.errMsg != "" && !r.errorEmitted {
		r.seq++
		r.broadcastLocked(runStreamEvent{
			Type:  "error",
			RunID: r.id,
			Seq:   r.seq,
			Error: r.errMsg,
		})
		r.errorEmitted = true
	}

	r.seq++
	r.broadcastLocked(runStreamEvent{
		Type:           "done",
		RunID:          r.id,
		Seq:            r.seq,
		ConversationID: r.conversationID,
		Usage:          cloneTokenUsage(r.usage),
		Error:          r.errMsg,
	})

	r.done = true
	for sub := range r.subs {
		delete(r.subs, sub)
		close(sub.ch)
	}
	close(r.doneCh)
	r.cancel()
}

func (r *chatRun) broadcastLocked(ev runStreamEvent) {
	for sub := range r.subs {
		select {
		case sub.ch <- ev:
		default:
			// Slow or stalled client must never block the background ACP turn.
			delete(r.subs, sub)
			close(sub.ch)
		}
	}
}

func (r *chatRun) subscribe() (ChatRunSnapshot, *runSubscriber) {
	r.mu.Lock()
	defer r.mu.Unlock()

	snap := r.snapshotLocked()
	if r.done {
		return snap, nil
	}
	sub := &runSubscriber{ch: make(chan runStreamEvent, runSubscriberBuffer)}
	r.subs[sub] = struct{}{}
	return snap, sub
}

func (r *chatRun) unsubscribe(sub *runSubscriber) {
	if sub == nil {
		return
	}
	r.mu.Lock()
	// Do not close sub.ch here; only finish() and overflow eviction close it.
	delete(r.subs, sub)
	r.mu.Unlock()
}

func (r *chatRun) snapshot() ChatRunSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked()
}

func (r *chatRun) snapshotLocked() ChatRunSnapshot {
	var toolCalls []session.ToolCall
	if len(r.toolCalls) > 0 {
		toolCalls = make([]session.ToolCall, len(r.toolCalls))
		copy(toolCalls, r.toolCalls)
	}

	var perms []agy.PermissionRequest
	if len(r.pendingPerms) > 0 {
		perms = make([]agy.PermissionRequest, len(r.pendingPerms))
		for i, p := range r.pendingPerms {
			perms[i] = clonePermissionRequest(p)
		}
	}

	var finishedAt *time.Time
	if r.finishedAt != nil {
		t := *r.finishedAt
		finishedAt = &t
	}

	return ChatRunSnapshot{
		RunID:          r.id,
		SessionID:      r.sessionID,
		Status:         r.status,
		ConversationID: r.conversationID,
		Content:        r.content.String(),
		Thinking:       r.thinking.String(),
		ToolCalls:      toolCalls,
		PendingPerms:   perms,
		Usage:          cloneTokenUsage(r.usage),
		Error:          r.errMsg,
		StartedAt:      r.startedAt,
		FinishedAt:     finishedAt,
		Seq:            r.seq,
	}
}

func (r *chatRun) isDone() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done
}

func (r *chatRun) Cancel() {
	r.cancel()
}

type chatRunManager struct {
	baseCtx    context.Context
	baseCancel context.CancelFunc

	mu     sync.Mutex
	active map[string]*chatRun
}

func newChatRunManager() *chatRunManager {
	baseCtx, baseCancel := context.WithCancel(context.Background())
	return &chatRunManager{
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
		active:     make(map[string]*chatRun),
	}
}

func (m *chatRunManager) Reserve(sessionID, initialConvID string) (*chatRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.active[sessionID]; ok && !existing.isDone() {
		return nil, ErrRunAlreadyActive
	}

	ctx, cancel := context.WithCancel(m.baseCtx)
	run := &chatRun{
		id:             newRunID(),
		sessionID:      sessionID,
		ctx:            ctx,
		cancel:         cancel,
		startedAt:      time.Now(),
		status:         "running",
		conversationID: initialConvID,
		toolIndex:      make(map[string]int),
		doneCh:         make(chan struct{}),
		subs:           make(map[*runSubscriber]struct{}),
	}
	m.active[sessionID] = run
	return run, nil
}

func (m *chatRunManager) Release(sessionID string, run *chatRun) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.active[sessionID]; ok && cur == run {
		delete(m.active, sessionID)
	}
}

func (m *chatRunManager) Get(sessionID string) *chatRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	run := m.active[sessionID]
	if run == nil || run.isDone() {
		return nil
	}
	return run
}

func (m *chatRunManager) IsRunning(sessionID string) bool {
	return m.Get(sessionID) != nil
}

func (m *chatRunManager) Snapshot(sessionID string) *ChatRunSnapshot {
	run := m.Get(sessionID)
	if run == nil {
		return nil
	}
	snap := run.snapshot()
	if snap.Status != "running" {
		return nil
	}
	return &snap
}

func (m *chatRunManager) Cancel(sessionID string) bool {
	run := m.Get(sessionID)
	if run == nil {
		return false
	}
	run.Cancel()
	return true
}

func (m *chatRunManager) Close() {
	m.mu.Lock()
	m.baseCancel()
	waitChs := make([]chan struct{}, 0, len(m.active))
	for _, run := range m.active {
		waitChs = append(waitChs, run.doneCh)
	}
	m.mu.Unlock()

	if len(waitChs) == 0 {
		return
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for _, ch := range waitChs {
		select {
		case <-ch:
		case <-timer.C:
			return
		}
	}
}

func cloneTokenUsage(u *session.TokenUsage) *session.TokenUsage {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

func clonePermissionRequest(pr agy.PermissionRequest) agy.PermissionRequest {
	cp := pr
	if len(pr.Options) > 0 {
		cp.Options = make([]agy.PermissionOption, len(pr.Options))
		copy(cp.Options, pr.Options)
	}
	return cp
}

func newRunID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "run-" + hex.EncodeToString(b)
}
