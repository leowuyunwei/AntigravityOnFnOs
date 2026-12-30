package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/fsapi"
)

func TestWorkspaceFilesAPIAndSecurity(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)
	rootA := filepath.Join(t.TempDir(), "family-ws")
	outside := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.MkdirAll(filepath.Join(rootA, "docs"), 0o755)
	_ = os.WriteFile(outside, []byte("SECRET_DATA"), 0o644)
	_ = os.WriteFile(filepath.Join(rootA, "note.md"), []byte("# Hello fnOS\n世界"), 0o644)
	_ = os.WriteFile(filepath.Join(rootA, ".hidden"), []byte("hidden"), 0o644)
	_ = os.WriteFile(filepath.Join(rootA, "bin.dat"), []byte{0x00, 0x01, 0x02, 0xff}, 0o644)
	_ = os.Symlink(outside, filepath.Join(rootA, "escape_link.txt"))

	// Create big text file > 256KB to test truncation.
	bigText := strings.Repeat("abcdefghij", 30000)
	_ = os.WriteFile(filepath.Join(rootA, "docs", "big.txt"), []byte(bigText), 0o644)

	// Assign rootA to user 1002 and mark novice.
	putBody, _ := json.Marshal(map[string]any{
		"user_workspaces": map[string]string{"1002": rootA},
		"user_modes":      map[string]string{"1002": "novice"},
	})
	resp := doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", string(putBody))
	_ = resp.Body.Close()

	// Create session as user 1002 inside rootA.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"文件会话","workspace_folder":""}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create session expected 201, got %d", resp.StatusCode)
	}
	var sess struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&sess)
	_ = resp.Body.Close()

	// Cross-user access must return 404.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files", cookie, "1003", "other", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user files list expected 404, got %d", resp.StatusCode)
	}

	// List files hides .hidden (novice) and escaping symlink.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files?hidden=true", cookie, "1002", "family", "false", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list files expected 200, got %d", resp.StatusCode)
	}
	var listResp fsapi.WorkspaceFilesResponse
	_ = json.NewDecoder(resp.Body).Decode(&listResp)
	_ = resp.Body.Close()
	for _, e := range listResp.Entries {
		if e.Name == ".hidden" || e.Name == "escape_link.txt" {
			t.Fatalf("unexpected leaked entry in list: %+v", e)
		}
	}
	if len(listResp.Entries) != 3 { // docs, bin.dat, note.md
		t.Fatalf("expected 3 entries (docs, bin.dat, note.md), got %+v", listResp.Entries)
	}

	// Traversal and symlink preview/download must return 403.
	for _, bad := range []string{"../secret.txt", "/etc/passwd", "escape_link.txt"} {
		r := doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files/preview?path="+url.QueryEscape(bad), cookie, "1002", "family", "false", "")
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("preview %q expected 403, got %d", bad, r.StatusCode)
		}
	}

	// Preview text file.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files/preview?path=note.md", cookie, "1002", "family", "false", "")
	var prev fsapi.WorkspaceFilePreview
	_ = json.NewDecoder(resp.Body).Decode(&prev)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || prev.IsBinary || !strings.Contains(prev.Content, "Hello fnOS") {
		t.Fatalf("unexpected note.md preview: code=%d %+v", resp.StatusCode, prev)
	}

	// Preview binary file.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files/preview?path=bin.dat", cookie, "1002", "family", "false", "")
	prev = fsapi.WorkspaceFilePreview{}
	_ = json.NewDecoder(resp.Body).Decode(&prev)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !prev.IsBinary {
		t.Fatalf("expected bin.dat binary=true, got code=%d %+v", resp.StatusCode, prev)
	}

	// Preview big file is truncated.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files/preview?path="+url.QueryEscape("docs/big.txt"), cookie, "1002", "family", "false", "")
	prev = fsapi.WorkspaceFilePreview{}
	_ = json.NewDecoder(resp.Body).Decode(&prev)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !prev.Truncated || prev.IsBinary {
		t.Fatalf("expected big.txt truncated=true binary=false, got code=%d trunc=%v bin=%v", resp.StatusCode, prev.Truncated, prev.IsBinary)
	}

	// Download security headers.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sess.ID+"/files/download?path=note.md", cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download expected 200, got %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("expected attachment disposition, got %q", resp.Header.Get("Content-Disposition"))
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("expected sandbox CSP header, got %q", resp.Header.Get("Content-Security-Policy"))
	}

	// Mkdir works inside workspace.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+sess.ID+"/files/mkdir", cookie, "1002", "family", "false", `{"parent":"docs","name":"2026"}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("mkdir expected 201, got %d", resp.StatusCode)
	}
	if st, err := os.Stat(filepath.Join(rootA, "docs", "2026")); err != nil || !st.IsDir() {
		t.Fatalf("expected docs/2026 created")
	}

	// Non-regular file (FIFO) must be rejected immediately without blocking.
	fifoPath := filepath.Join(rootA, "pipe.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o644); err != nil {
		t.Fatalf("mkfifo failed: %v", err)
	}
	for _, ep := range []string{
		"/api/sessions/" + sess.ID + "/files/preview?path=pipe.fifo",
		"/api/sessions/" + sess.ID + "/files/download?path=pipe.fifo",
	} {
		r := doUserReq(t, http.MethodGet, ts.URL+ep, cookie, "1002", "family", "false", "")
		_ = r.Body.Close()
		if r.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s on FIFO expected 400, got %d", ep, r.StatusCode)
		}
	}
}
