package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func TestNoviceNoWorkspaceLifecycleAndChatRequest(t *testing.T) {
	srv, ts, cookie := setupUserTestServer(t, true)
	rootA := filepath.Join(t.TempDir(), "family-root")
	if err := os.MkdirAll(rootA, 0o755); err != nil {
		t.Fatalf("mkdir rootA: %v", err)
	}

	// Assign novice mode + scoped rootA to user 1002.
	putBody, _ := json.Marshal(map[string]any{
		"user_modes":      map[string]string{"1002": "novice"},
		"user_workspaces": map[string]string{"1002": rootA},
	})
	resp := doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", string(putBody))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/settings expected 200, got %d", resp.StatusCode)
	}

	// Stub chatRunner to capture requests and return a deterministic conversation ID.
	var (
		mu       sync.Mutex
		captured []agy.ChatRequest
	)
	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		mu.Lock()
		captured = append(captured, req)
		mu.Unlock()
		convID := "conv-nw-1"
		emit(agy.ChatEvent{Type: "meta", ConversationID: convID})
		emit(agy.ChatEvent{Type: "text", Delta: "你好！"})
		emit(agy.ChatEvent{Type: "done", ConversationID: convID})
		return &agy.ChatResult{
			ConversationID: convID,
			Message: session.Message{
				Role:    "assistant",
				Content: "你好！",
			},
		}, nil
	}

	// 1. Create a no-workspace session.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"日常闲聊","no_workspace":true}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("create no_workspace session expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var created session.Session
	_ = json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()
	if !created.NoWorkspace || created.Workspace != "" || created.WorkspaceLabel != "" {
		t.Fatalf("expected clean no_workspace session, got %+v", created)
	}

	// 2. GET /api/sessions keeps no_workspace=true and empty workspace/label.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions", cookie, "1002", "family", "false", "")
	var listResp struct {
		Sessions []session.Summary `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listResp)
	_ = resp.Body.Close()
	if len(listResp.Sessions) != 1 || !listResp.Sessions[0].NoWorkspace || listResp.Sessions[0].Workspace != "" || listResp.Sessions[0].WorkspaceLabel != "" {
		t.Fatalf("unexpected sessions list entry: %+v", listResp.Sessions)
	}

	// 3. Workspace files endpoint rejects no-workspace sessions with 400.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+created.ID+"/files", cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("files list on no_workspace session expected 400, got %d", resp.StatusCode)
	}

	// 4. First chat turn passes NoWorkspace=true, Workspace="", and prepends <chat_mode_context>.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+created.ID+"/chat", cookie, "1002", "family", "false", `{"prompt":"推荐一部电影"}`)
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat turn 1 expected 200, got %d", resp.StatusCode)
	}

	mu.Lock()
	if len(captured) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 captured chat request, got %d", len(captured))
	}
	req1 := captured[0]
	mu.Unlock()
	if !req1.NoWorkspace || req1.Workspace != "" {
		t.Fatalf("expected req1 NoWorkspace=true and empty Workspace, got %+v", req1)
	}
	if !strings.Contains(req1.Prompt, "<chat_mode_context>") {
		t.Fatalf("expected <chat_mode_context> on first turn, got %q", req1.Prompt)
	}

	// 5. Second chat turn with existing conversation ID does NOT duplicate <chat_mode_context>.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+created.ID+"/chat", cookie, "1002", "family", "false", `{"prompt":"再来一部"}`)
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat turn 2 expected 200, got %d", resp.StatusCode)
	}
	mu.Lock()
	if len(captured) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 captured chat requests, got %d", len(captured))
	}
	req2 := captured[1]
	mu.Unlock()
	if strings.Contains(req2.Prompt, "<chat_mode_context>") {
		t.Fatalf("did not expect duplicated <chat_mode_context> on turn 2, got %q", req2.Prompt)
	}

	// 6. Fork preserves no_workspace=true and does not clamp workspace to rootA.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+created.ID+"/fork", cookie, "1002", "family", "false", `{}`)
	if resp.StatusCode != http.StatusCreated {
		_ = resp.Body.Close()
		t.Fatalf("fork expected 201, got %d", resp.StatusCode)
	}
	var forked session.Session
	_ = json.NewDecoder(resp.Body).Decode(&forked)
	_ = resp.Body.Close()
	if !forked.NoWorkspace || forked.Workspace != "" || forked.WorkspaceLabel != "" {
		t.Fatalf("expected forked session to remain no_workspace, got %+v", forked)
	}

	// 7. Attach folder via PATCH (no_workspace:false, workspace_folder:"") -> enables files API and resets ConversationID.
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+created.ID, cookie, "1002", "family", "false", `{"no_workspace":false,"workspace_folder":""}`)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("PATCH attach folder expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var attached struct {
		session.Session
	}
	_ = json.NewDecoder(resp.Body).Decode(&attached)
	_ = resp.Body.Close()
	if attached.NoWorkspace || !strings.Contains(attached.WorkspaceLabel, "family-root") || attached.ConversationID != "" {
		t.Fatalf("expected attached session with family-root and reset conversation_id, got %+v", attached)
	}
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+created.ID+"/files", cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("files list after attach expected 200, got %d", resp.StatusCode)
	}

	// 8. Detach folder via PATCH (no_workspace:true) -> clears workspace, resets ConversationID, and blocks files API again.
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+created.ID, cookie, "1002", "family", "false", `{"no_workspace":true}`)
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("PATCH detach folder expected 200, got %d", resp.StatusCode)
	}
	var detached struct {
		session.Session
	}
	_ = json.NewDecoder(resp.Body).Decode(&detached)
	_ = resp.Body.Close()
	if !detached.NoWorkspace || detached.Workspace != "" || detached.WorkspaceLabel != "" || detached.ConversationID != "" {
		t.Fatalf("expected detached no_workspace session with reset conversation_id, got %+v", detached)
	}
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+created.ID+"/files", cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("files list after detach expected 400, got %d", resp.StatusCode)
	}
}
