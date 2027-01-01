package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/fsapi"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func uploadMultipartFile(t *testing.T, urlStr string, cookie *http.Cookie, uid, username, isAdmin, parent, filename, content string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if parent != "" {
		if err := mw.WriteField("parent", parent); err != nil {
			t.Fatalf("write parent field: %v", err)
		}
	}
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatalf("write file content: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, urlStr, &buf)
	if err != nil {
		t.Fatalf("new upload request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	req.Header.Set("X-Remote-User-Id", uid)
	req.Header.Set("X-Remote-User", username)
	req.Header.Set("X-Remote-User-Admin", isAdmin)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload request failed: %v", err)
	}
	return resp
}

func TestStudyModeLifecycleAndTextbookUpload(t *testing.T) {
	srv, ts, cookie := setupUserTestServer(t, true)
	rootA := filepath.Join(t.TempDir(), "student-root")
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

	// Stub chatRunner to capture prompts and assign conversation IDs.
	var (
		mu       sync.Mutex
		captured []agy.ChatRequest
	)
	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		mu.Lock()
		captured = append(captured, req)
		idx := len(captured)
		mu.Unlock()
		convID := "conv-study-1"
		if idx > 1 {
			convID = "conv-study-2"
		}
		emit(agy.ChatEvent{Type: "meta", ConversationID: convID})
		emit(agy.ChatEvent{Type: "text", Delta: "收到。"})
		emit(agy.ChatEvent{Type: "done", ConversationID: convID})
		return &agy.ChatResult{
			ConversationID: convID,
			Message:        session.Message{Role: "assistant", Content: "收到。"},
		}, nil
	}

	// 1. Course folder creation rejects traversal.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/workspace/course-folder", cookie, "1002", "student", "false", `{"course_name":"../escape"}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("course-folder traversal expected 400, got %d", resp.StatusCode)
	}

	// 2. Create course folder "高等数学" (masked raw workspace for scoped user).
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/workspace/course-folder", cookie, "1002", "student", "false", `{"course_name":"高等数学"}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("create course-folder expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var cf1 struct {
		CourseName      string `json:"course_name"`
		Workspace       string `json:"workspace"`
		WorkspaceFolder string `json:"workspace_folder"`
		WorkspaceLabel  string `json:"workspace_label"`
		Created         bool   `json:"created"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&cf1)
	_ = resp.Body.Close()
	if !cf1.Created || cf1.CourseName != "高等数学" || cf1.WorkspaceFolder != "高等数学" || cf1.Workspace != "" || !strings.Contains(cf1.WorkspaceLabel, "高等数学") {
		t.Fatalf("unexpected course-folder result: %+v", cf1)
	}

	// Calling again is idempotent (created=false, 200 OK).
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/workspace/course-folder", cookie, "1002", "student", "false", `{"course_name":"高等数学"}`)
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("idempotent course-folder expected 200, got %d", resp.StatusCode)
	}
	var cf2 struct {
		Created bool `json:"created"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&cf2)
	_ = resp.Body.Close()
	if cf2.Created {
		t.Fatalf("expected created=false on second call")
	}

	// 3. Invalid study_mode rejected with 400.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "student", "false", `{"study_mode":"invalid"}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid study_mode expected 400, got %d", resp.StatusCode)
	}

	// 4. Create explore study session bound to course folder.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "student", "false", `{"title":"高等数学学习","workspace_folder":"高等数学","study_mode":"explore","study_course":"高等数学"}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("create study session expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var sess session.Session
	_ = json.NewDecoder(resp.Body).Decode(&sess)
	_ = resp.Body.Close()
	if sess.StudyMode != "explore" || sess.StudyCourse != "高等数学" || sess.NoWorkspace {
		t.Fatalf("unexpected study session: %+v", sess)
	}

	// Verify GET /api/sessions exposes study_mode & study_course.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions", cookie, "1002", "student", "false", "")
	var listResp struct {
		Sessions []session.Summary `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listResp)
	_ = resp.Body.Close()
	if len(listResp.Sessions) != 1 || listResp.Sessions[0].StudyMode != "explore" || listResp.Sessions[0].StudyCourse != "高等数学" {
		t.Fatalf("unexpected summary list: %+v", listResp.Sessions)
	}

	// 5. Upload Chinese-named textbook (preserves name, auto-suffixes duplicate, blocks traversal).
	resp = uploadMultipartFile(t, ts.URL+"/api/sessions/"+sess.ID+"/files/upload", cookie, "1002", "student", "false", "../", "evil.txt", "nope")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("upload traversal parent expected 403, got %d", resp.StatusCode)
	}

	resp = uploadMultipartFile(t, ts.URL+"/api/sessions/"+sess.ID+"/files/upload", cookie, "1002", "student", "false", "", "高等数学（第七版）.pdf", "PDF_DATA_1")
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("upload textbook 1 expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var up1 fsapi.WorkspaceFileEntry
	_ = json.NewDecoder(resp.Body).Decode(&up1)
	_ = resp.Body.Close()
	if up1.Name != "高等数学（第七版）.pdf" {
		t.Fatalf("expected preserved Chinese filename, got %q", up1.Name)
	}

	resp = uploadMultipartFile(t, ts.URL+"/api/sessions/"+sess.ID+"/files/upload", cookie, "1002", "student", "false", "", "高等数学（第七版）.pdf", "PDF_DATA_2")
	if resp.StatusCode != http.StatusCreated {
		_ = resp.Body.Close()
		t.Fatalf("upload textbook 2 expected 201, got %d", resp.StatusCode)
	}
	var up2 fsapi.WorkspaceFileEntry
	_ = json.NewDecoder(resp.Body).Decode(&up2)
	_ = resp.Body.Close()
	if up2.Name != "高等数学（第七版） (1).pdf" {
		t.Fatalf("expected auto-suffixed filename, got %q", up2.Name)
	}

	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files", cookie, "1002", "student", "false", "")
	var filesResp fsapi.WorkspaceFilesResponse
	_ = json.NewDecoder(resp.Body).Decode(&filesResp)
	_ = resp.Body.Close()
	if len(filesResp.Entries) != 2 {
		t.Fatalf("expected 2 uploaded textbooks, got %+v", filesResp.Entries)
	}

	// 6. First chat turn in explore mode injects <study_mode_context mode="explore">, course, and textbook name.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+sess.ID+"/chat", cookie, "1002", "student", "false", `{"prompt":"请介绍极限的定义"}`)
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("explore chat expected 200, got %d", resp.StatusCode)
	}
	mu.Lock()
	req1 := captured[0]
	mu.Unlock()
	if !strings.Contains(req1.Prompt, `<study_mode_context mode="explore">`) ||
		!strings.Contains(req1.Prompt, "高等数学") ||
		!strings.Contains(req1.Prompt, "高等数学（第七版）.pdf") {
		t.Fatalf("explore prompt missing expected context: %q", req1.Prompt)
	}

	// 7. Switch to review mode with exam date and scope -> resets conversation_id and injects direct-feedback rules + prior context.
	patchBody, _ := json.Marshal(map[string]any{
		"study_mode":       "review",
		"study_exam_date":  "2027-01-15",
		"study_exam_scope": "第1章至第3章（极限、导数、微分中值定理）",
	})
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+sess.ID, cookie, "1002", "student", "false", string(patchBody))
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("PATCH review mode expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var updated struct {
		session.Session
	}
	_ = json.NewDecoder(resp.Body).Decode(&updated)
	_ = resp.Body.Close()
	if updated.StudyMode != "review" || updated.ConversationID != "" || updated.StudyExamDate != "2027-01-15" {
		t.Fatalf("unexpected updated review session: %+v", updated)
	}

	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+sess.ID+"/chat", cookie, "1002", "student", "false", `{"prompt":"请开始复习"}`)
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("review chat expected 200, got %d", resp.StatusCode)
	}
	mu.Lock()
	req2 := captured[1]
	mu.Unlock()
	if !strings.Contains(req2.Prompt, `<study_mode_context mode="review">`) ||
		!strings.Contains(req2.Prompt, "2027-01-15") ||
		!strings.Contains(req2.Prompt, "极限、导数、微分中值定理") ||
		!strings.Contains(req2.Prompt, "禁止硬夸") ||
		!strings.Contains(req2.Prompt, "<prior_conversation_context>") {
		t.Fatalf("review prompt missing expected context: %q", req2.Prompt)
	}
}
