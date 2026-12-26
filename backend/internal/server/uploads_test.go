package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func TestCopyWithLimit(t *testing.T) {
	var dst bytes.Buffer
	n, err := copyWithLimit(&dst, bytes.NewReader([]byte("12345")), 5)
	if err != nil || n != 5 {
		t.Fatalf("exact limit expected ok (5), got n=%d err=%v", n, err)
	}
	dst.Reset()
	if _, err := copyWithLimit(&dst, bytes.NewReader([]byte("123456")), 5); !errors.Is(err, errUploadTooLarge) {
		t.Fatalf("over limit expected errUploadTooLarge, got %v", err)
	}
}

func TestDeleteSessionCleansUploadsAndClampsBypass(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)

	// Create session attempting bypass while allow_dangerous_skip is false -> clamped to default.
	resp := doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1001", "bob", "false", `{"title":"权限测试","permission_mode":"bypass"}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("create session expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var sess session.Session
	_ = json.NewDecoder(resp.Body).Decode(&sess)
	_ = resp.Body.Close()
	if sess.PermissionMode != "default" {
		t.Fatalf("expected bypass clamped to default, got %q", sess.PermissionMode)
	}

	// Patching to bypass must also clamp to default.
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+sess.ID, cookie, "1001", "bob", "false", `{"permission_mode":"bypass"}`)
	var patched sessionDetailResponse
	_ = json.NewDecoder(resp.Body).Decode(&patched)
	_ = resp.Body.Close()
	if patched.PermissionMode != "default" {
		t.Fatalf("expected patched bypass clamped to default, got %q", patched.PermissionMode)
	}

	// Upload a file into session and confirm deleting session removes its upload folder.
	up := uploadFileAsUser(t, ts.URL, cookie, "1001", "bob", "false", sess.ID, "temp.txt", "hello")
	var att session.Attachment
	_ = json.NewDecoder(up.Body).Decode(&att)
	_ = up.Body.Close()
	if _, err := os.Stat(att.Path); err != nil {
		t.Fatalf("expected uploaded file to exist: %v", err)
	}

	del := doUserReq(t, http.MethodDelete, ts.URL+"/api/sessions/"+sess.ID, cookie, "1001", "bob", "false", "")
	_ = del.Body.Close()
	if del.StatusCode != http.StatusOK {
		t.Fatalf("delete session expected 200, got %d", del.StatusCode)
	}
	if _, err := os.Stat(filepath.Dir(att.Path)); !os.IsNotExist(err) {
		t.Fatalf("expected upload directory removed on session delete, err=%v", err)
	}
}

func TestChatAttachmentPathSanitizationAndScopedExtraDir(t *testing.T) {
	srv, ts, cookie := setupUserTestServer(t, true)
	sessA := createSessionAsUser(t, ts.URL, cookie, "1000", "alice", "true", "Alice Chat")
	sessB := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "Bob Chat")

	upA := uploadFileAsUser(t, ts.URL, cookie, "1000", "alice", "true", sessA.ID, "note.txt", "hello-alice")
	var attA session.Attachment
	_ = json.NewDecoder(upA.Body).Decode(&attA)
	_ = upA.Body.Close()

	upB := uploadFileAsUser(t, ts.URL, cookie, "1001", "bob", "false", sessB.ID, "secret.txt", "hello-bob")
	var attB session.Attachment
	_ = json.NewDecoder(upB.Body).Decode(&attB)
	_ = upB.Body.Close()

	var capturedExtraDirs []string
	srv.chatRunner = func(_ context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		capturedExtraDirs = append([]string(nil), req.ExtraDirs...)
		emit(agy.ChatEvent{Type: "done"})
		return &agy.ChatResult{
			Message: session.Message{Role: "assistant", Content: "ok"},
		}, nil
	}

	// 1. Spoofed absolute path without URL must be rejected with 400.
	spoofPayload, _ := json.Marshal(map[string]any{
		"prompt": "read this",
		"attachments": []session.Attachment{
			{ID: "x", Name: "passwd", Path: "/etc/passwd"},
		},
	})
	resp := doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+sessA.ID+"/chat", cookie, "1000", "alice", "true", string(spoofPayload))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("spoofed path expected 400, got %d", resp.StatusCode)
	}

	// 2. Cross-session attachment URL must be rejected with 400.
	crossPayload, _ := json.Marshal(map[string]any{
		"prompt": "steal bob file",
		"attachments": []session.Attachment{
			{ID: attB.ID, Name: attB.Name, URL: attB.URL, Path: attB.Path},
		},
	})
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+sessA.ID+"/chat", cookie, "1000", "alice", "true", string(crossPayload))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("cross-session attachment expected 400, got %d", resp.StatusCode)
	}

	// 3. Valid attachment with tampered Path & IsImage must be sanitized and scoped to session dir only.
	tampered := attA
	tampered.Path = "/etc/passwd"
	tampered.IsImage = true
	validPayload, _ := json.Marshal(map[string]any{
		"prompt":      "check my file",
		"attachments": []session.Attachment{tampered},
	})
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+sessA.ID+"/chat", cookie, "1000", "alice", "true", string(validPayload))
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid attachment chat expected 200, got %d", resp.StatusCode)
	}

	wantDir := filepath.Join(srv.uploadsBaseDir(), sessA.ID)
	foundWantDir := false
	for _, d := range capturedExtraDirs {
		if d == srv.uploadsBaseDir() {
			t.Fatalf("expected session-scoped upload dir, must not pass shared uploadsBaseDir %q", d)
		}
		if d == wantDir {
			foundWantDir = true
		}
	}
	if !foundWantDir {
		t.Fatalf("expected ExtraDirs to include %q, got %v", wantDir, capturedExtraDirs)
	}

	stored, err := srv.sessStore.Get(sessA.ID)
	if err != nil || len(stored.Messages) == 0 || len(stored.Messages[0].Attachments) != 1 {
		t.Fatalf("unexpected stored session messages: err=%v msgs=%+v", err, stored)
	}
	gotAtt := stored.Messages[0].Attachments[0]
	if gotAtt.Path != attA.Path {
		t.Fatalf("expected canonical attachment path %q, got %q", attA.Path, gotAtt.Path)
	}
	if gotAtt.IsImage {
		t.Fatalf("expected non-image txt attachment to have IsImage=false")
	}
}
