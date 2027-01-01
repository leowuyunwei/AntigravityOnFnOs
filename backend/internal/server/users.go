package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/fsapi"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

// NASUser represents an assignable fnOS NAS user discovered from system/sessions/config.
type NASUser struct {
	ID        string `json:"id"`
	UID       string `json:"uid,omitempty"`
	Username  string `json:"username,omitempty"`
	IsCurrent bool   `json:"is_current,omitempty"`
	Source    string `json:"source,omitempty"` // system | session | config
}

// parsePasswdUsers extracts standard NAS user accounts (UID 1000..59999) from /etc/passwd.
// Note: fnOS NAS accounts commonly use /usr/sbin/nologin, so login shell is intentionally not filtered out.
func parsePasswdUsers(r io.Reader) []NASUser {
	var users []NASUser
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 3 {
			continue
		}
		username := strings.TrimSpace(parts[0])
		uidStr := strings.TrimSpace(parts[2])
		if username == "" || username == "nobody" || username == "nfsnobody" {
			continue
		}
		uid, err := strconv.Atoi(uidStr)
		if err != nil || uid < 1000 || uid >= 60000 {
			continue
		}
		users = append(users, NASUser{
			ID:       uidStr,
			UID:      uidStr,
			Username: username,
			Source:   "system",
		})
	}
	return users
}

func (s *Server) discoverNASUsers(current RequestUser) []NASUser {
	byID := make(map[string]*NASUser)
	byName := make(map[string]string)

	upsert := func(u NASUser) {
		u.ID = strings.TrimSpace(u.ID)
		u.UID = strings.TrimSpace(u.UID)
		u.Username = strings.TrimSpace(u.Username)
		if u.ID == "" {
			return
		}
		if existing, ok := byID[u.ID]; ok {
			if existing.Username == "" && u.Username != "" {
				existing.Username = u.Username
				byName[u.Username] = existing.ID
			}
			if existing.UID == "" && u.UID != "" {
				existing.UID = u.UID
			}
			return
		}
		// Avoid creating a duplicate "name:<user>" entry when the same username is already mapped by UID.
		if strings.HasPrefix(u.ID, "name:") && u.Username != "" {
			if _, exists := byName[u.Username]; exists {
				return
			}
		}
		cp := u
		byID[cp.ID] = &cp
		if cp.Username != "" {
			byName[cp.Username] = cp.ID
		}
	}

	// 1. System /etc/passwd users
	if f, err := os.Open("/etc/passwd"); err == nil {
		for _, u := range parsePasswdUsers(f) {
			upsert(u)
		}
		_ = f.Close()
	}

	// 2. Historical session owners
	for _, sum := range s.sessStore.List() {
		if sum.OwnerID == "" {
			continue
		}
		uid := ""
		if _, err := strconv.Atoi(sum.OwnerID); err == nil {
			uid = sum.OwnerID
		}
		upsert(NASUser{
			ID:       sum.OwnerID,
			UID:      uid,
			Username: sum.OwnerUsername,
			Source:   "session",
		})
	}

	// 3. Existing config overrides (workspaces + user modes)
	cfg := s.cfgStore.Get()
	addConfigKey := func(key string) {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			return
		}
		u := NASUser{ID: trimmed, Source: "config"}
		if strings.HasPrefix(trimmed, "name:") {
			u.Username = strings.TrimPrefix(trimmed, "name:")
		} else if _, err := strconv.Atoi(trimmed); err == nil {
			u.UID = trimmed
		} else {
			u.Username = trimmed
		}
		upsert(u)
	}
	for key := range cfg.UserWorkspaces {
		addConfigKey(key)
	}
	for key := range cfg.UserModes {
		addConfigKey(key)
	}
	for key := range cfg.UserAutoApprove {
		addConfigKey(key)
	}

	// 4. Current gateway user if not already present
	if current.FromGateway && current.ID != "" {
		upsert(NASUser{
			ID:       current.ID,
			UID:      current.UID,
			Username: current.Username,
			Source:   "session",
		})
	}

	users := make([]NASUser, 0, len(byID))
	for _, u := range byID {
		if current.FromGateway && (u.ID == current.ID || (current.UID != "" && u.UID == current.UID)) {
			u.IsCurrent = true
		}
		users = append(users, *u)
	}

	sort.Slice(users, func(i, j int) bool {
		// Show other users before the current admin so family accounts appear first.
		if users[i].IsCurrent != users[j].IsCurrent {
			return !users[i].IsCurrent
		}
		ui, erri := strconv.Atoi(users[i].UID)
		uj, errj := strconv.Atoi(users[j].UID)
		if erri == nil && errj == nil && ui != uj {
			return ui < uj
		}
		if users[i].Username != users[j].Username {
			return strings.ToLower(users[i].Username) < strings.ToLower(users[j].Username)
		}
		return users[i].ID < users[j].ID
	})

	return users
}

func (s *Server) userWorkspaceRoot(user RequestUser) string {
	if !user.FromGateway {
		return ""
	}
	return s.cfgStore.Get().WorkspaceRootForUser(user.ID, user.UID, user.Username)
}

func (s *Server) userMode(user RequestUser) string {
	if !user.FromGateway {
		return "expert"
	}
	return s.cfgStore.Get().UserModeForUser(user.ID, user.UID, user.Username)
}

func (s *Server) isNoviceUser(user RequestUser) bool {
	return s.userMode(user) == "novice"
}

func (s *Server) userAutoApprove(user RequestUser) bool {
	if !user.FromGateway {
		return false
	}
	return s.cfgStore.Get().AutoApproveForUser(user.ID, user.UID, user.Username)
}

func (s *Server) effectiveNovicePermissionMode(user RequestUser) string {
	if s.userAutoApprove(user) || s.cfgStore.Get().DefaultPermissionMode == "auto-safe" {
		return "auto-safe"
	}
	return "default"
}

// resolveNoviceChatModel selects Gemini Helium (Medium) — or Hydrogen (Medium) as fallback —
// from cached `agy models` entries so new novice sessions land on Chat by default even before
// the client specifies a model explicitly.
func resolveNoviceChatModel(models []agy.ModelOption) (model, effort string) {
	if len(models) == 0 {
		return "", ""
	}
	for _, famKeyword := range []string{"helium", "hydrogen"} {
		// Prefer native medium variant (e.g. gemini-helium-medium)
		for _, m := range models {
			id := strings.ToLower(strings.TrimSpace(m.ID))
			label := strings.ToLower(strings.TrimSpace(m.Label))
			if id == "" {
				continue
			}
			if (strings.Contains(id, famKeyword) || strings.Contains(label, famKeyword)) &&
				(strings.HasSuffix(id, "-medium") || strings.HasSuffix(id, "_medium") || strings.Contains(label, "(medium)")) {
				return m.ID, ""
			}
		}
		// Fallback to standalone family entry + explicit effort="medium"
		for _, m := range models {
			id := strings.ToLower(strings.TrimSpace(m.ID))
			label := strings.ToLower(strings.TrimSpace(m.Label))
			if id == "" {
				continue
			}
			if (strings.Contains(id, famKeyword) || strings.Contains(label, famKeyword)) &&
				!strings.HasSuffix(id, "-minimal") &&
				!strings.HasSuffix(id, "-low") &&
				!strings.HasSuffix(id, "-high") &&
				!strings.HasSuffix(id, "-xhigh") &&
				!strings.HasSuffix(id, "-max") {
				return m.ID, "medium"
			}
		}
	}
	return "", ""
}

func (s *Server) decorateSessionForUser(user RequestUser, sess *session.Session) *session.Session {
	if sess == nil {
		return nil
	}
	if sess.NoWorkspace {
		cp := *sess
		cp.Workspace = ""
		cp.WorkspaceLabel = ""
		return &cp
	}
	rootA := s.userWorkspaceRoot(user)
	if rootA == "" {
		return sess
	}
	cp := *sess
	cp.WorkspaceLabel = fsapi.FormatWorkspaceLabel(rootA, sess.Workspace)
	return &cp
}

func (s *Server) decorateSummariesForUser(user RequestUser, list []session.Summary) []session.Summary {
	rootA := s.userWorkspaceRoot(user)
	if len(list) == 0 {
		return list
	}
	hasNoWS := false
	if rootA == "" {
		for _, item := range list {
			if item.NoWorkspace {
				hasNoWS = true
				break
			}
		}
		if !hasNoWS {
			return list
		}
	}
	out := make([]session.Summary, len(list))
	copy(out, list)
	for i := range out {
		if out[i].NoWorkspace {
			out[i].Workspace = ""
			out[i].WorkspaceLabel = ""
			continue
		}
		if rootA != "" {
			out[i].WorkspaceLabel = fsapi.FormatWorkspaceLabel(rootA, out[i].Workspace)
		}
	}
	return out
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users := s.discoverNASUsers(s.currentUser(r))
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleListWorkspaceFolders(w http.ResponseWriter, r *http.Request) {
	rootA := s.userWorkspaceRoot(s.currentUser(r))
	if rootA == "" {
		writeJSON(w, http.StatusOK, fsapi.ScopedFoldersResponse{
			Scoped:  false,
			Folders: []fsapi.ScopedFolder{},
		})
		return
	}
	resp, err := fsapi.ListScopedFolders(rootA)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateWorkspaceFolder(w http.ResponseWriter, r *http.Request) {
	rootA := s.userWorkspaceRoot(s.currentUser(r))
	if rootA == "" {
		writeError(w, http.StatusBadRequest, "当前账号未启用专属工作区")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	folder, targetPath, err := fsapi.CreateScopedFolder(rootA, body.Name)
	if err != nil {
		if errors.Is(err, fsapi.ErrFolderExists) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"folder":    folder,
		"root_name": filepath.Base(rootA),
		"label":     fsapi.FormatWorkspaceLabel(rootA, targetPath),
	})
}

func (s *Server) handleCreateCourseFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CourseName      string `json:"course_name"`
		ParentWorkspace string `json:"parent_workspace"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	courseName, err := fsapi.ValidateFolderName(body.CourseName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	user := s.currentUser(r)
	rootA := s.userWorkspaceRoot(user)
	strictScoped := user.FromGateway && !user.IsAdmin && rootA != ""

	var baseRoot string
	if rootA != "" {
		baseRoot = rootA
	} else if pw := strings.TrimSpace(body.ParentWorkspace); pw != "" {
		baseRoot = pw
	} else if def := strings.TrimSpace(s.cfgStore.Get().DefaultWorkspace); def != "" {
		baseRoot = def
	} else {
		baseRoot = s.cfgStore.Paths().HomeDir
	}

	cleanBase, err := fsapi.EnsureScopedRoot(baseRoot)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target := filepath.Join(cleanBase, courseName)
	if !fsapi.IsWithinRoot(cleanBase, target) {
		writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
		return
	}

	created := false
	if _, err := os.Lstat(target); err == nil {
		st, statErr := os.Stat(target)
		if statErr != nil || !st.IsDir() || !fsapi.IsWithinRoot(cleanBase, target) {
			writeError(w, http.StatusBadRequest, "同名路径已存在但不是有效的文件夹")
			return
		}
	} else if os.IsNotExist(err) {
		if mkErr := os.Mkdir(target, 0o755); mkErr != nil {
			if os.IsExist(mkErr) {
				st, statErr := os.Stat(target)
				if statErr != nil || !st.IsDir() || !fsapi.IsWithinRoot(cleanBase, target) {
					writeError(w, http.StatusBadRequest, "同名路径已存在但不是有效的文件夹")
					return
				}
			} else {
				writeError(w, http.StatusInternalServerError, "创建课程文件夹失败，请检查目录权限")
				return
			}
		} else {
			created = true
		}
	} else {
		writeError(w, http.StatusInternalServerError, "检查课程文件夹时发生错误")
		return
	}

	wsOut := target
	if strictScoped {
		wsOut = ""
	}
	label := courseName
	if rootA != "" {
		label = fsapi.FormatWorkspaceLabel(cleanBase, target)
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"course_name":      courseName,
		"workspace":        wsOut,
		"workspace_folder": courseName,
		"workspace_label":  label,
		"created":          created,
	})
}
