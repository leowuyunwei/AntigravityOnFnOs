package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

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
