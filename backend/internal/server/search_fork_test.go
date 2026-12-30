package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func TestSessionSearchIsolationNoviceAndScoped(t *testing.T) {
	srv, ts, cookie := setupUserTestServer(t, true)
	rootA := filepath.Join(t.TempDir(), "family-root")

	// Configure user 1002 as novice + scoped to rootA.
	putBody, _ := json.Marshal(map[string]any{
		"user_modes":      map[string]string{"1002": "novice"},
		"user_workspaces": map[string]string{"1002": rootA},
	})
	resp := doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", string(putBody))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin PUT /api/settings expected 200, got %d", resp.StatusCode)
	}

	sBob := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "部署记录")
	_, _ = srv.sessStore.AppendMessage(sBob.ID, session.Message{
		Role:     "assistant",
		Content:  "已经配置好了独一无二的关键词 AlphaSearch",
		Thinking: "内部思考 SecretThinkToken",
		ToolCalls: []session.ToolCall{
			{ID: "t1", Name: "run_secret_tool", Status: "done"},
		},
	})

	sFam := createSessionAsUser(t, ts.URL, cookie, "1002", "family", "false", "旅游计划")
	_, _ = srv.sessStore.AppendMessage(sFam.ID, session.Message{
		Role:     "assistant",
		Content:  "周末去杭州看西湖",
		Thinking: "隐藏思考 FamilyThinkOnly",
		ToolCalls: []session.ToolCall{
			{ID: "t2", Name: "hidden_family_tool", Status: "done"},
		},
	})

	searchAs := func(uid, name, q string) []session.SearchHit {
		r := doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/search?q="+url.QueryEscape(q), cookie, uid, name, "false", "")
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("search %q as %s expected 200, got %d", q, uid, r.StatusCode)
		}
		var out struct {
			Hits []session.SearchHit `json:"hits"`
		}
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatalf("decode search: %v", err)
		}
		return out.Hits
	}

	// Bob finds message content + thinking + tool name.
	hits := searchAs("1001", "bob", "alphasearch")
	if len(hits) != 1 || hits[0].SessionID != sBob.ID || hits[0].MessageID == "" {
		t.Fatalf("expected Bob content hit, got %+v", hits)
	}
	if len(searchAs("1001", "bob", "SecretThinkToken")) != 1 {
		t.Fatalf("expected expert Bob to match thinking")
	}
	if len(searchAs("1001", "bob", "run_secret_tool")) != 1 {
		t.Fatalf("expected expert Bob to match tool name")
	}

	// Family user 1002 cannot see Bob's session.
	if len(searchAs("1002", "family", "AlphaSearch")) != 0 {
		t.Fatalf("expected user isolation on search")
	}

	// Novice user 1002 does NOT match hidden thinking or tool name.
	if len(searchAs("1002", "family", "FamilyThinkOnly")) != 0 {
		t.Fatalf("expected novice search to exclude thinking")
	}
	if len(searchAs("1002", "family", "hidden_family_tool")) != 0 {
		t.Fatalf("expected novice search to exclude tool names")
	}

	// Scoped user 1002 finds own content with raw workspace hidden and label populated.
	famHits := searchAs("1002", "family", "西湖")
	if len(famHits) != 1 || famHits[0].SessionID != sFam.ID {
		t.Fatalf("expected family hit, got %+v", famHits)
	}
	if famHits[0].Workspace != "" {
		t.Fatalf("expected raw workspace hidden for scoped user, got %q", famHits[0].Workspace)
	}
	if !strings.Contains(famHits[0].WorkspaceLabel, "family-root") {
		t.Fatalf("expected workspace_label populated, got %q", famHits[0].WorkspaceLabel)
	}
	// Searching by raw root parent path must not leak.
	if len(searchAs("1002", "family", filepath.Base(filepath.Dir(rootA)))) != 0 {
		t.Fatalf("expected raw parent path not searchable by scoped user")
	}
}

func TestSessionForkClearAndContextPrefix(t *testing.T) {
	srv, ts, cookie := setupUserTestServer(t, true)
	orig := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "主线讨论")
	_, _ = srv.sessStore.Update(orig.ID, func(s *session.Session) {
		s.ConversationID = "conv-orig-1"
	})
	_, _ = srv.sessStore.AppendMessage(orig.ID, session.Message{ID: "m1", Role: "user", Content: "第一问"})
	_, _ = srv.sessStore.AppendMessage(orig.ID, session.Message{ID: "m2", Role: "assistant", Content: "第一答"})
	_, _ = srv.sessStore.AppendMessage(orig.ID, session.Message{ID: "m3", Role: "user", Content: "第二问"})

	// Cross-user fork must return 404.
	resp := doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+orig.ID+"/fork", cookie, "1002", "carol", "false", `{}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user fork expected 404, got %d", resp.StatusCode)
	}

	// Fork up to m2.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+orig.ID+"/fork", cookie, "1001", "bob", "false", `{"up_to_message_id":"m2"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("fork expected 201, got %d", resp.StatusCode)
	}
	var forked session.Session
	_ = json.NewDecoder(resp.Body).Decode(&forked)
	_ = resp.Body.Close()
	if forked.ID == orig.ID || forked.ConversationID != "" {
		t.Fatalf("expected new session ID and empty conversation_id, got %+v", forked)
	}
	if len(forked.Messages) != 2 || forked.Messages[1].ID != "m2" {
		t.Fatalf("expected 2 messages up to m2, got %+v", forked.Messages)
	}
	if !strings.Contains(forked.Title, "分支") {
		t.Fatalf("expected fork suffix in title, got %q", forked.Title)
	}

	prefix := buildForkContextPrefix(forked.Messages)
	if !strings.Contains(prefix, "第一问") || !strings.Contains(prefix, "第一答") {
		t.Fatalf("unexpected fork context prefix: %q", prefix)
	}

	// Clear messages on forked session.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+forked.ID+"/clear", cookie, "1001", "bob", "false", `{}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear expected 200, got %d", resp.StatusCode)
	}
	var cleared session.Session
	_ = json.NewDecoder(resp.Body).Decode(&cleared)
	_ = resp.Body.Close()
	if len(cleared.Messages) != 0 || cleared.ConversationID != "" {
		t.Fatalf("expected cleared messages and empty conversation_id, got %+v", cleared)
	}
	if cleared.Title != forked.Title {
		t.Fatalf("expected title preserved after clear, got %q vs %q", cleared.Title, forked.Title)
	}
}
