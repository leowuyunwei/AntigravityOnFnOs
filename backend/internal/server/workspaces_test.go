package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/fsapi"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func TestParsePasswdUsers(t *testing.T) {
	sample := strings.Join([]string{
		"root:x:0:0:root:/root:/bin/bash",
		"daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin",
		"antigravity-cli:x:977:971::/home/antigravity-cli:/usr/sbin/nologin",
		"admin:x:1000:1000::/home/admin:/usr/sbin/nologin",
		"Leo:x:1001:1001::/home/Leo:/usr/sbin/nologin",
		"family:x:1002:1002::/home/family:/usr/sbin/nologin",
		"libvirt-qemu:x:64055:108::/var/lib/libvirt:/usr/sbin/nologin",
		"nobody:x:65534:65534::/nonexistent:/usr/sbin/nologin",
	}, "\n")

	users := parsePasswdUsers(strings.NewReader(sample))
	if len(users) != 3 {
		t.Fatalf("expected 3 NAS users, got %d: %+v", len(users), users)
	}
	if users[0].ID != "1000" || users[0].Username != "admin" {
		t.Fatalf("unexpected user 0: %+v", users[0])
	}
	if users[2].ID != "1002" || users[2].Username != "family" {
		t.Fatalf("unexpected user 2: %+v", users[2])
	}
}

func TestScopedWorkspaceAPIAndEnforcement(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)
	rootA := filepath.Join(t.TempDir(), "family-folder-a")

	// Non-admin cannot enumerate users.
	resp := doUserReq(t, http.MethodGet, ts.URL+"/api/users", cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin GET /api/users expected 403, got %d", resp.StatusCode)
	}

	// Admin can list users.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/users", cookie, "1000", "admin", "true", "")
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(bodyBytes), `"users"`) {
		t.Fatalf("admin GET /api/users failed: %d %s", resp.StatusCode, string(bodyBytes))
	}

	// Admin assigns Folder A to user 1002 (family).
	putBody, _ := json.Marshal(map[string]any{
		"user_workspaces": map[string]string{
			"1002": rootA,
		},
	})
	resp = doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", string(putBody))
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("admin PUT /api/settings expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var adminCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&adminCfg)
	_ = resp.Body.Close()
	if adminCfg.UserWorkspaces["1002"] != filepath.Clean(rootA) {
		t.Fatalf("expected saved user workspace, got %+v", adminCfg.UserWorkspaces)
	}

	// Relative user_workspaces path must be rejected.
	resp = doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", `{"user_workspaces":{"1002":"relative/path"}}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for relative user_workspaces path, got %d", resp.StatusCode)
	}

	// Non-admin GET /api/settings hides raw path & other users' map.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/settings", cookie, "1002", "family", "false", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("non-admin GET /api/settings expected 200, got %d", resp.StatusCode)
	}
	var familyCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&familyCfg)
	_ = resp.Body.Close()
	if !familyCfg.WorkspaceScoped || familyCfg.WorkspaceRootName != "family-folder-a" {
		t.Fatalf("expected scoped settings for family, got %+v", familyCfg)
	}
	if familyCfg.DefaultWorkspace != "" || len(familyCfg.UserWorkspaces) != 0 {
		t.Fatalf("expected raw paths hidden from non-admin, got %+v", familyCfg)
	}

	// List folders initially empty.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/workspace/folders", cookie, "1002", "family", "false", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspace/folders expected 200, got %d", resp.StatusCode)
	}
	var foldersResp fsapi.ScopedFoldersResponse
	_ = json.NewDecoder(resp.Body).Decode(&foldersResp)
	_ = resp.Body.Close()
	if !foldersResp.Scoped || foldersResp.RootName != "family-folder-a" || len(foldersResp.Folders) != 0 {
		t.Fatalf("unexpected initial folders: %+v", foldersResp)
	}

	// Create subfolder inside Folder A.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/workspace/folders", cookie, "1002", "family", "false", `{"name":"旅游攻略"}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("POST /api/workspace/folders expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	_ = resp.Body.Close()

	// Duplicate returns 409.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/workspace/folders", cookie, "1002", "family", "false", `{"name":"旅游攻略"}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate folder expected 409, got %d", resp.StatusCode)
	}

	// Traversal returns 400.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/workspace/folders", cookie, "1002", "family", "false", `{"name":"../escape"}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal folder expected 400, got %d", resp.StatusCode)
	}

	// Create session in root ("") and in subfolder ("旅游攻略").
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"根目录会话","workspace_folder":""}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("create root session expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var rootSess session.Session
	_ = json.NewDecoder(resp.Body).Decode(&rootSess)
	_ = resp.Body.Close()
	if rootSess.WorkspaceLabel != "family-folder-a" {
		t.Fatalf("expected root label family-folder-a, got %q", rootSess.WorkspaceLabel)
	}

	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"旅游会话","workspace_folder":"旅游攻略"}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("create sub session expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var subSess session.Session
	_ = json.NewDecoder(resp.Body).Decode(&subSess)
	_ = resp.Body.Close()
	if subSess.WorkspaceLabel != "family-folder-a / 旅游攻略" {
		t.Fatalf("expected sub label, got %q", subSess.WorkspaceLabel)
	}

	// Switch session folder via PATCH.
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+rootSess.ID, cookie, "1002", "family", "false", `{"workspace_folder":"旅游攻略"}`)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("PATCH workspace_folder expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var updated session.Session
	_ = json.NewDecoder(resp.Body).Decode(&updated)
	_ = resp.Body.Close()
	if updated.WorkspaceLabel != "family-folder-a / 旅游攻略" {
		t.Fatalf("expected updated label, got %q", updated.WorkspaceLabel)
	}

	// Non-admin attempting raw workspace outside Folder A gets 403.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"逃逸","workspace":"/etc"}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outside workspace create expected 403, got %d", resp.StatusCode)
	}
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+rootSess.ID, cookie, "1002", "family", "false", `{"workspace":"/etc"}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outside workspace patch expected 403, got %d", resp.StatusCode)
	}
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/fs/browse?path="+url.QueryEscape("/etc"), cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outside browse expected 403, got %d", resp.StatusCode)
	}
}
