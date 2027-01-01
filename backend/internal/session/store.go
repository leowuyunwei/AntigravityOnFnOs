package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
	NoWorkspace    bool      `json:"no_workspace,omitempty"`
	ExtraDirs      []string  `json:"extra_dirs,omitempty"`
	Model          string    `json:"model,omitempty"`
	Effort         string     `json:"effort,omitempty"`
	PermissionMode string     `json:"permission_mode,omitempty"`
	StudyMode      string     `json:"study_mode,omitempty"` // "" | "explore" | "review"
	StudyCourse    string     `json:"study_course,omitempty"`
	StudyExamDate  string     `json:"study_exam_date,omitempty"`
	StudyExamScope string     `json:"study_exam_scope,omitempty"`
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
	NoWorkspace    bool       `json:"no_workspace,omitempty"`
	ExtraDirs      []string   `json:"extra_dirs,omitempty"`
	Model          string     `json:"model,omitempty"`
	Effort         string     `json:"effort,omitempty"`
	PermissionMode string     `json:"permission_mode,omitempty"`
	StudyMode      string     `json:"study_mode,omitempty"`
	StudyCourse    string     `json:"study_course,omitempty"`
	Pinned         bool       `json:"pinned,omitempty"`
	Archived       bool       `json:"archived,omitempty"`
	ArchivedAt     *time.Time `json:"archived_at,omitempty"`
	MessageCount   int        `json:"message_count"`
	Running        bool       `json:"running,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// SearchHit describes a matching session returned by Store.Search.
type SearchHit struct {
	SessionID      string    `json:"session_id"`
	Title          string    `json:"title"`
	Channel        string    `json:"channel,omitempty"`
	Workspace      string    `json:"workspace,omitempty"`
	WorkspaceLabel string    `json:"workspace_label,omitempty"`
	NoWorkspace    bool      `json:"no_workspace,omitempty"`
	Archived       bool      `json:"archived,omitempty"`
	Pinned         bool      `json:"pinned,omitempty"`
	MessageID      string    `json:"message_id,omitempty"`
	MatchRole      string    `json:"match_role,omitempty"` // title | workspace | user | assistant
	Snippet        string    `json:"snippet,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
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
			NoWorkspace:    sess.NoWorkspace,
			ExtraDirs:      append([]string(nil), sess.ExtraDirs...),
			Model:          sess.Model,
			Effort:         sess.Effort,
			PermissionMode: sess.PermissionMode,
			StudyMode:      sess.StudyMode,
			StudyCourse:    sess.StudyCourse,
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
	return s.CreateWithOwnerAndMode(ownerID, ownerUsername, title, workspace, false, extraDirs, model, effort, permMode)
}

func (s *Store) CreateWithOwnerAndMode(ownerID, ownerUsername, title, workspace string, noWorkspace bool, extraDirs []string, model, effort, permMode string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if title == "" {
		title = "新对话"
	}
	if noWorkspace {
		workspace = ""
		extraDirs = nil
	}
	sess := &Session{
		ID:             newID(),
		Title:          title,
		OwnerID:        ownerID,
		OwnerUsername:  ownerUsername,
		Workspace:      workspace,
		NoWorkspace:    noWorkspace,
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

// Search performs a case-insensitive substring search across accessible sessions,
// returning at most one best hit per session sorted by recency.
func (s *Store) Search(query string, include func(*Session) bool, includeHiddenProcess bool, limit int) []SearchHit {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	if limit <= 0 {
		limit = 30
	}
	lq := strings.ToLower(q)

	s.mu.RLock()
	defer s.mu.RUnlock()

	hits := make([]SearchHit, 0, limit)
	for _, sess := range s.sessions {
		if include != nil && !include(sess) {
			continue
		}
		var (
			matched   bool
			msgID     string
			matchRole string
			snippet   string
		)

		// Prefer title match first.
		if strings.Contains(strings.ToLower(sess.Title), lq) {
			matched = true
			matchRole = "title"
			snippet = sess.Title
		}

		// Search messages newest-first so recent context surfaces first.
		if !matched {
			for i := len(sess.Messages) - 1; i >= 0; i-- {
				m := sess.Messages[i]
				if m.Content != "" && strings.Contains(strings.ToLower(m.Content), lq) {
					matched = true
					msgID = m.ID
					matchRole = m.Role
					snippet = makeSearchSnippet(m.Content, lq, 45, 55)
					break
				}
				for _, att := range m.Attachments {
					if att.Name != "" && strings.Contains(strings.ToLower(att.Name), lq) {
						matched = true
						msgID = m.ID
						matchRole = m.Role
						snippet = "附件: " + att.Name
						break
					}
				}
				if matched {
					break
				}
				if includeHiddenProcess {
					if m.Thinking != "" && strings.Contains(strings.ToLower(m.Thinking), lq) {
						matched = true
						msgID = m.ID
						matchRole = m.Role
						snippet = "思考: " + makeSearchSnippet(m.Thinking, lq, 40, 50)
						break
					}
					for _, tc := range m.ToolCalls {
						if tc.Name != "" && strings.Contains(strings.ToLower(tc.Name), lq) {
							matched = true
							msgID = m.ID
							matchRole = m.Role
							snippet = "工具: " + tc.Name
							break
						}
					}
					if matched {
						break
					}
				}
			}
		}

		if !matched && !sess.NoWorkspace && sess.Workspace != "" && strings.Contains(strings.ToLower(sess.Workspace), lq) {
			matched = true
			matchRole = "workspace"
			snippet = sess.Workspace
		}

		if !matched {
			continue
		}

		hits = append(hits, SearchHit{
			SessionID:   sess.ID,
			Title:       sess.Title,
			Channel:     sess.Channel,
			Workspace:   sess.Workspace,
			NoWorkspace: sess.NoWorkspace,
			Archived:    sess.Archived,
			Pinned:    sess.Pinned,
			MessageID: msgID,
			MatchRole: matchRole,
			Snippet:   snippet,
			UpdatedAt: sess.UpdatedAt,
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		return hits[i].UpdatedAt.After(hits[j].UpdatedAt)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func makeSearchSnippet(text, lowerQuery string, beforeRunes, afterRunes int) string {
	clean := strings.ReplaceAll(text, "\r\n", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	clean = strings.TrimSpace(clean)
	lowerClean := strings.ToLower(clean)
	byteIdx := strings.Index(lowerClean, lowerQuery)
	if byteIdx < 0 {
		rs := []rune(clean)
		if len(rs) > beforeRunes+afterRunes {
			return string(rs[:beforeRunes+afterRunes]) + "…"
		}
		return clean
	}
	matchStartRune := len([]rune(lowerClean[:byteIdx]))
	matchLenRune := len([]rune(lowerQuery))
	rs := []rune(clean)
	start := matchStartRune - beforeRunes
	if start < 0 {
		start = 0
	}
	end := matchStartRune + matchLenRune + afterRunes
	if end > len(rs) {
		end = len(rs)
	}
	var sb strings.Builder
	if start > 0 {
		sb.WriteString("…")
	}
	sb.WriteString(string(rs[start:end]))
	if end < len(rs) {
		sb.WriteString("…")
	}
	return sb.String()
}

// Fork creates a new independent session cloned from sourceID (optionally stopping after upToMessageID).
func (s *Store) Fork(sourceID, newTitle, upToMessageID string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	src, ok := s.sessions[sourceID]
	if !ok {
		return nil, ErrNotFound
	}
	cloned := cloneSession(src)
	now := time.Now()
	cloned.ID = newID()
	cloned.ConversationID = ""
	cloned.Channel = ""
	cloned.Pinned = false
	cloned.Archived = false
	cloned.ArchivedAt = nil
	cloned.CreatedAt = now
	cloned.UpdatedAt = now
	if newTitle != "" {
		cloned.Title = newTitle
	} else {
		base := strings.TrimSpace(src.Title)
		if base == "" {
			base = "新对话"
		}
		cloned.Title = base + " (分支)"
	}

	if upToMessageID != "" {
		cut := -1
		for i, m := range cloned.Messages {
			if m.ID == upToMessageID {
				cut = i
				break
			}
		}
		if cut >= 0 {
			cloned.Messages = cloned.Messages[:cut+1]
		}
	}

	s.sessions[cloned.ID] = cloned
	if err := s.saveLocked(); err != nil {
		delete(s.sessions, cloned.ID)
		return nil, err
	}
	return cloneSession(cloned), nil
}

// ClearMessages removes all messages and resets ConversationID while preserving session settings.
func (s *Store) ClearMessages(id string) (*Session, error) {
	return s.Update(id, func(sess *Session) {
		sess.Messages = []Message{}
		sess.ConversationID = ""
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
