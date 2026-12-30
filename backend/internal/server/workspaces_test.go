package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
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

func TestUserModesAndNoviceEnforcement(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)

	// Invalid user mode must return 400.
	resp := doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", `{"user_modes":{"1002":"super"}}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid user_modes expected 400, got %d", resp.StatusCode)
	}

	// Admin sets default_model and assigns 1002 + 1099 to novice, 1003 to expert (omitted from saved map).
	putBody, _ := json.Marshal(map[string]any{
		"default_model":           "claude-opus-5-5",
		"default_permission_mode": "accept-edits",
		"user_modes": map[string]string{
			"1002": "novice",
			"1003": "expert",
			"1099": "novice",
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
	if adminCfg.UserModes["1002"] != "novice" || adminCfg.UserModes["1099"] != "novice" {
		t.Fatalf("expected novice modes saved, got %+v", adminCfg.UserModes)
	}
	if _, exists := adminCfg.UserModes["1003"]; exists {
		t.Fatalf("expected expert mode omitted from saved map, got %+v", adminCfg.UserModes)
	}

	// Config-only user 1099 from user_modes appears in admin /api/users.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/users", cookie, "1000", "admin", "true", "")
	usersBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(usersBytes), `"1099"`) {
		t.Fatalf("expected config-only user 1099 in /api/users, got %d %s", resp.StatusCode, string(usersBytes))
	}

	// Non-admin novice gets user_mode="novice" and user_modes map hidden.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/settings", cookie, "1002", "family", "false", "")
	var noviceCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&noviceCfg)
	_ = resp.Body.Close()
	if noviceCfg.UserMode != "novice" || len(noviceCfg.UserModes) != 0 {
		t.Fatalf("expected novice settings with hidden map, got %+v", noviceCfg)
	}

	// Non-admin expert gets user_mode="expert".
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/settings", cookie, "1003", "poweruser", "false", "")
	var expertCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&expertCfg)
	_ = resp.Body.Close()
	if expertCfg.UserMode != "expert" || len(expertCfg.UserModes) != 0 {
		t.Fatalf("expected expert settings with hidden map, got %+v", expertCfg)
	}

	// Novice session creation clamps permission_mode to default and does not inherit admin default_model.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"新手会话","permission_mode":"accept-edits"}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("novice POST /api/sessions expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var noviceSess session.Session
	_ = json.NewDecoder(resp.Body).Decode(&noviceSess)
	_ = resp.Body.Close()
	if noviceSess.PermissionMode != "default" {
		t.Fatalf("expected novice permission_mode clamped to default, got %q", noviceSess.PermissionMode)
	}
	if noviceSess.Model == "claude-opus-5-5" {
		t.Fatalf("expected novice session not to inherit admin default_model, got %q", noviceSess.Model)
	}

	// Novice session PATCH cannot elevate permission_mode away from default.
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+noviceSess.ID, cookie, "1002", "family", "false", `{"permission_mode":"accept-edits"}`)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("novice PATCH /api/sessions expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var patched session.Session
	_ = json.NewDecoder(resp.Body).Decode(&patched)
	_ = resp.Body.Close()
	if patched.PermissionMode != "default" {
		t.Fatalf("expected novice PATCH permission_mode kept at default, got %q", patched.PermissionMode)
	}
}

func TestResolveNoviceChatModel(t *testing.T) {
	// Native helium-medium preferred.
	m, e := resolveNoviceChatModel([]agy.ModelOption{
		{ID: "gemini-4-neon-high", Label: "Gemini Neon (High)"},
		{ID: "gemini-helium-low", Label: "Gemini Helium (Low)"},
		{ID: "gemini-helium-medium", Label: "Gemini Helium (Medium)"},
	})
	if m != "gemini-helium-medium" || e != "" {
		t.Fatalf("expected gemini-helium-medium with empty effort, got %q / %q", m, e)
	}

	// Standalone helium gets explicit medium effort.
	m, e = resolveNoviceChatModel([]agy.ModelOption{
		{ID: "gemini-helium", Label: "Gemini Helium"},
	})
	if m != "gemini-helium" || e != "medium" {
		t.Fatalf("expected gemini-helium / medium, got %q / %q", m, e)
	}

	// Falls back to hydrogen-medium when helium absent.
	m, e = resolveNoviceChatModel([]agy.ModelOption{
		{ID: "gemini-4-hydrogen-medium", Label: "Gemini Hydrogen (Medium)"},
	})
	if m != "gemini-4-hydrogen-medium" || e != "" {
		t.Fatalf("expected gemini-4-hydrogen-medium with empty effort, got %q / %q", m, e)
	}
}

func TestUserAutoApproveAndNoviceAutoSafeMode(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)

	// Admin assigns novice + user_auto_approve to 1002.
	putBody, _ := json.Marshal(map[string]any{
		"user_modes": map[string]string{
			"1002": "novice",
		},
		"user_auto_approve": map[string]bool{
			"1002": true,
			"1003": false,
		},
	})
	resp := doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", string(putBody))
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("admin PUT /api/settings expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var adminCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&adminCfg)
	_ = resp.Body.Close()
	if !adminCfg.UserAutoApprove["1002"] {
		t.Fatalf("expected 1002 in user_auto_approve, got %+v", adminCfg.UserAutoApprove)
	}
	if _, exists := adminCfg.UserAutoApprove["1003"]; exists {
		t.Fatalf("expected false entry omitted from user_auto_approve, got %+v", adminCfg.UserAutoApprove)
	}

	// Non-admin 1002 receives auto_approve=true and user_auto_approve hidden.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/settings", cookie, "1002", "family", "false", "")
	var famCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&famCfg)
	_ = resp.Body.Close()
	if !famCfg.AutoApprove || len(famCfg.UserAutoApprove) != 0 {
		t.Fatalf("expected auto_approve=true with hidden map for 1002, got %+v", famCfg)
	}

	// Novice user 1002 creates session -> gets auto-safe, cannot escalate to bypass via PATCH.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"自动批准会话"}`)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("novice create expected 201, got %d: %s", resp.StatusCode, string(b))
	}
	var sess session.Session
	_ = json.NewDecoder(resp.Body).Decode(&sess)
	_ = resp.Body.Close()
	if sess.PermissionMode != "auto-safe" {
		t.Fatalf("expected auto-safe permission_mode, got %q", sess.PermissionMode)
	}

	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+sess.ID, cookie, "1002", "family", "false", `{"permission_mode":"bypass"}`)
	var patched session.Session
	_ = json.NewDecoder(resp.Body).Decode(&patched)
	_ = resp.Body.Close()
	if patched.PermissionMode != "auto-safe" {
		t.Fatalf("expected PATCH to preserve auto-safe for novice user, got %q", patched.PermissionMode)
	}

	// Clearing user_auto_approve and setting global default_permission_mode=auto-safe still enables auto-safe for novice.
	putBody2, _ := json.Marshal(map[string]any{
		"user_auto_approve":       map[string]bool{},
		"default_permission_mode": "auto-safe",
	})
	resp = doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", string(putBody2))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin global auto-safe PUT expected 200, got %d", resp.StatusCode)
	}

	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/settings", cookie, "1002", "family", "false", "")
	famCfg = config.PublicConfig{}
	_ = json.NewDecoder(resp.Body).Decode(&famCfg)
	_ = resp.Body.Close()
	if !famCfg.AutoApprove {
		t.Fatalf("expected auto_approve=true via global default auto-safe for novice user, got %+v", famCfg)
	}

	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions", cookie, "1002", "family", "false", `{"title":"全局自动批准"}`)
	var sess2 session.Session
	_ = json.NewDecoder(resp.Body).Decode(&sess2)
	_ = resp.Body.Close()
	if sess2.PermissionMode != "auto-safe" {
		t.Fatalf("expected auto-safe via global default, got %q", sess2.PermissionMode)
	}
}

func TestAutoApproveAuditAndExtraBlockedPermissions(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)

	// Non-admin cannot read or clear auto-approve audit log.
	resp := doUserReq(t, http.MethodGet, ts.URL+"/api/audit/auto-approve", cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin GET audit expected 403, got %d", resp.StatusCode)
	}
	resp = doUserReq(t, http.MethodDelete, ts.URL+"/api/audit/auto-approve", cookie, "1002", "family", "false", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin DELETE audit expected 403, got %d", resp.StatusCode)
	}

	// Admin saves auto_approve_extra_blocked (normalized & deduplicated).
	resp = doUserReq(t, http.MethodPut, ts.URL+"/api/settings", cookie, "1000", "admin", "true", `{"auto_approve_extra_blocked":["FFmpeg","/usr/bin/rsync","ffmpeg"]}`)
	var adminCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&adminCfg)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin PUT extra blocked expected 200, got %d", resp.StatusCode)
	}
	if len(adminCfg.AutoApproveExtraBlocked) != 2 || adminCfg.AutoApproveExtraBlocked[0] != "ffmpeg" || adminCfg.AutoApproveExtraBlocked[1] != "rsync" {
		t.Fatalf("unexpected normalized extra blocked: %+v", adminCfg.AutoApproveExtraBlocked)
	}

	// Non-admin GET /api/settings hides auto_approve_extra_blocked.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/settings", cookie, "1002", "family", "false", "")
	var famCfg config.PublicConfig
	_ = json.NewDecoder(resp.Body).Decode(&famCfg)
	_ = resp.Body.Close()
	if len(famCfg.AutoApproveExtraBlocked) != 0 {
		t.Fatalf("expected extra blocked hidden from non-admin, got %+v", famCfg.AutoApproveExtraBlocked)
	}

	// Admin can read and clear audit log.
	resp = doUserReq(t, http.MethodGet, ts.URL+"/api/audit/auto-approve", cookie, "1000", "admin", "true", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin GET audit expected 200, got %d", resp.StatusCode)
	}
	resp = doUserReq(t, http.MethodDelete, ts.URL+"/api/audit/auto-approve", cookie, "1000", "admin", "true", "")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin DELETE audit expected 200, got %d", resp.StatusCode)
	}
}
