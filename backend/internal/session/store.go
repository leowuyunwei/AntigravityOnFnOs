package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

var ErrNotFound = errors.New("session not found")

type ToolCall struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
	Status string `json:"status"` // running | done | error
}

type TokenUsage struct {
	InputTokens  int `json:"input_tokens,omitempty"`
	OutputTokens int `json:"output_tokens,omitempty"`
	TotalTokens  int `json:"total_tokens,omitempty"`
}

type Attachment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	URL      string `json:"url"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
	IsImage  bool   `json:"is_image"`
}

type Message struct {
	ID          string       `json:"id"`
	Role        string       `json:"role"` // user | assistant
	Content     string       `json:"content"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Thinking    string       `json:"thinking,omitempty"`
	ToolCalls   []ToolCall   `json:"tool_calls,omitempty"`
	Usage       *TokenUsage  `json:"usage,omitempty"`
	Error       string       `json:"error,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
}

type Session struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Channel        string    `json:"channel,omitempty"`
	OwnerID        string    `json:"owner_id,omitempty"`
	OwnerUsername  string    `json:"owner_username,omitempty"`
	ConversationID string    `json:"conversation_id,omitempty"`
	Workspace      string    `json:"workspace"`
	WorkspaceLabel string    `json:"workspace_label,omitempty"`
	ExtraDirs      []string  `json:"extra_dirs,omitempty"`
	Model          string    `json:"model,omitempty"`
	Effort         string     `json:"effort,omitempty"`
	PermissionMode string     `json:"permission_mode,omitempty"`
	Pinned         bool       `json:"pinned,omitempty"`
	Archived       bool       `json:"archived,omitempty"`
	ArchivedAt     *time.Time `json:"archived_at,omitempty"`
	Messages       []Message  `json:"messages"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Summary is a lightweight projection for sidebar listing.
type Summary struct {
	ID             string     `json:"id"`
	Title          string     `json:"title"`
	Channel        string     `json:"channel,omitempty"`
	OwnerID        string     `json:"owner_id,omitempty"`
	OwnerUsername  string     `json:"owner_username,omitempty"`
	ConversationID string     `json:"conversation_id,omitempty"`
	Workspace      string     `json:"workspace"`
	WorkspaceLabel string     `json:"workspace_label,omitempty"`
	ExtraDirs      []string   `json:"extra_dirs,omitempty"`
	Model          string     `json:"model,omitempty"`
	Effort         string     `json:"effort,omitempty"`
	PermissionMode string     `json:"permission_mode,omitempty"`
	Pinned         bool       `json:"pinned,omitempty"`
	Archived       bool       `json:"archived,omitempty"`
	ArchivedAt     *time.Time `json:"archived_at,omitempty"`
	MessageCount   int        `json:"message_count"`
	Running        bool       `json:"running,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type Store struct {
	mu       sync.RWMutex
	filePath string
	sessions map[string]*Session
}

func NewStore(filePath string) (*Store, error) {
	s := &Store{
		filePath: filePath,
		sessions: make(map[string]*Session),
	}
	if err := s.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *Store) List() []Summary {
	return s.ListFiltered(nil)
}

func (s *Store) ListFiltered(include func(*Session) bool) []Summary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	list := make([]Summary, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if include != nil && !include(sess) {
			continue
		}
		var archivedAt *time.Time
		if sess.ArchivedAt != nil {
			t := *sess.ArchivedAt
			archivedAt = &t
		}
		list = append(list, Summary{
			ID:             sess.ID,
			Title:          sess.Title,
			Channel:        sess.Channel,
			OwnerID:        sess.OwnerID,
			OwnerUsername:  sess.OwnerUsername,
			ConversationID: sess.ConversationID,
			Workspace:      sess.Workspace,
			ExtraDirs:      append([]string(nil), sess.ExtraDirs...),
			Model:          sess.Model,
			Effort:         sess.Effort,
			PermissionMode: sess.PermissionMode,
			Pinned:         sess.Pinned,
			Archived:       sess.Archived,
			ArchivedAt:     archivedAt,
			MessageCount:   len(sess.Messages),
			CreatedAt:      sess.CreatedAt,
			UpdatedAt:      sess.UpdatedAt,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Pinned != list[j].Pinned {
			return list[i].Pinned
		}
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
	return list
}

func (s *Store) Get(id string) (*Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneSession(sess), nil
}

func (s *Store) Create(title, workspace string, extraDirs []string, model, effort, permMode string) (*Session, error) {
	return s.CreateWithOwner("", "", title, workspace, extraDirs, model, effort, permMode)
}

func (s *Store) CreateWithOwner(ownerID, ownerUsername, title, workspace string, extraDirs []string, model, effort, permMode string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if title == "" {
		title = "新对话"
	}
	sess := &Session{
		ID:             newID(),
		Title:          title,
		OwnerID:        ownerID,
		OwnerUsername:  ownerUsername,
		Workspace:      workspace,
		ExtraDirs:      append([]string(nil), extraDirs...),
		Model:          model,
		Effort:         effort,
		PermissionMode: permMode,
		Messages:       []Message{},
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.sessions[sess.ID] = sess
	if err := s.saveLocked(); err != nil {
		delete(s.sessions, sess.ID)
		return nil, err
	}
	return cloneSession(sess), nil
}

func (s *Store) Update(id string, fn func(*Session)) (*Session, error) {
	return s.updateInternal(id, true, fn)
}

// UpdatePreserveTimestamp modifies a session without changing UpdatedAt (used for archive/pin metadata).
func (s *Store) UpdatePreserveTimestamp(id string, fn func(*Session)) (*Session, error) {
	return s.updateInternal(id, false, fn)
}

func (s *Store) updateInternal(id string, touchUpdated bool, fn func(*Session)) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.sessions[id]
	if !ok {
		return nil, ErrNotFound
	}
	prev := cloneSession(sess)
	fn(sess)
	if touchUpdated {
		sess.UpdatedAt = time.Now()
	}
	if err := s.saveLocked(); err != nil {
		s.sessions[id] = prev
		return nil, err
	}
	return cloneSession(sess), nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.sessions[id]
	if !ok {
		return ErrNotFound
	}
	delete(s.sessions, id)
	if err := s.saveLocked(); err != nil {
		s.sessions[id] = prev
		return err
	}
	return nil
}

func (s *Store) AppendMessage(id string, msg Message) (*Session, error) {
	if msg.ID == "" {
		msg.ID = newID()
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now()
	}
	return s.Update(id, func(sess *Session) {
		sess.Messages = append(sess.Messages, msg)
	})
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		return err
	}
	var list []*Session
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	for _, sess := range list {
		if sess.ID != "" {
			if sess.Messages == nil {
				sess.Messages = []Message{}
			}
			s.sessions[sess.ID] = sess
		}
	}
	return nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.filePath), 0o750); err != nil {
		return err
	}
	list := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, sess)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

func cloneSession(src *Session) *Session {
	if src == nil {
		return nil
	}
	dst := *src
	if src.ArchivedAt != nil {
		t := *src.ArchivedAt
		dst.ArchivedAt = &t
	}
	if src.ExtraDirs != nil {
		dst.ExtraDirs = append([]string(nil), src.ExtraDirs...)
	}
	if src.Messages != nil {
		dst.Messages = make([]Message, len(src.Messages))
		for i, m := range src.Messages {
			cm := m
			if m.Attachments != nil {
				cm.Attachments = append([]Attachment(nil), m.Attachments...)
			}
			if m.ToolCalls != nil {
				cm.ToolCalls = append([]ToolCall(nil), m.ToolCalls...)
			}
			if m.Usage != nil {
				u := *m.Usage
				cm.Usage = &u
			}
			dst.Messages[i] = cm
		}
	} else {
		dst.Messages = []Message{}
	}
	return &dst
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
