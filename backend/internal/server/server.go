package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/auth"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/fsapi"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/qqbot"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/telegram"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/wechat"
)

type Server struct {
	cfgStore      *config.Store
	authMgr       *auth.Manager
	agyMgr        *agy.Manager
	sessStore     *session.Store
	qqMgr         *qqbot.Manager
	wechatMgr     *wechat.Manager
	tgMgr         *telegram.Manager
	gatewayPrefix string
	upgrader      websocket.Upgrader
	mux           *http.ServeMux
	runMgr              *chatRunManager
	chatRunner          chatRunnerFunc
	sseHeartbeat        time.Duration
	trustGatewayHeaders bool
}

func New(
	cfgStore *config.Store,
	authMgr *auth.Manager,
	agyMgr *agy.Manager,
	sessStore *session.Store,
	qqMgr *qqbot.Manager,
	wechatMgr *wechat.Manager,
	tgMgr *telegram.Manager,
	gatewayPrefix string,
) *Server {
	prefix := strings.TrimRight(strings.TrimSpace(gatewayPrefix), "/")
	s := &Server{
		cfgStore:      cfgStore,
		authMgr:       authMgr,
		agyMgr:        agyMgr,
		sessStore:     sessStore,
		qqMgr:         qqMgr,
		wechatMgr:     wechatMgr,
		tgMgr:         tgMgr,
		gatewayPrefix: prefix,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  8192,
			WriteBufferSize: 8192,
			CheckOrigin:     isSameOriginWS,
		},
		mux:          http.NewServeMux(),
		runMgr:       newChatRunManager(),
		chatRunner:   agyMgr.RunChat,
		sseHeartbeat: defaultSSEHeartbeatInterval,
	}
	s.registerRoutes()
	return s
}

func (s *Server) Close() {
	if s.runMgr != nil {
		s.runMgr.Close()
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.gatewayPrefix != "" {
		if r.URL.Path == s.gatewayPrefix {
			target := s.gatewayPrefix + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusTemporaryRedirect)
			return
		}
		if strings.HasPrefix(r.URL.Path, s.gatewayPrefix+"/") {
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, s.gatewayPrefix)
			if r2.URL.RawPath != "" {
				r2.URL.RawPath = strings.TrimPrefix(r2.URL.RawPath, s.gatewayPrefix)
			}
			s.mux.ServeHTTP(w, r2)
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	// Public routes
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	s.mux.HandleFunc("POST /api/auth/skip", s.handleAuthSkip)
	s.mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)

	// Authenticated routes
	s.mux.HandleFunc("POST /api/auth/change-password", s.requireAdmin(s.handleChangePassword))
	s.mux.HandleFunc("POST /api/auth/ws-ticket", s.requireAdmin(s.handleWSTicket))

	s.mux.HandleFunc("GET /api/settings", s.requireAuth(s.handleGetSettings))
	s.mux.HandleFunc("PUT /api/settings", s.requireAdmin(s.handleUpdateSettings))
	s.mux.HandleFunc("POST /api/settings/test-proxy", s.requireAdmin(s.handleTestProxy))
	s.mux.HandleFunc("GET /api/users", s.requireAdmin(s.handleListUsers))
	s.mux.HandleFunc("GET /api/audit/auto-approve", s.requireAdmin(s.handleListAutoApproveAudit))
	s.mux.HandleFunc("DELETE /api/audit/auto-approve", s.requireAdmin(s.handleClearAutoApproveAudit))

	s.mux.HandleFunc("GET /api/agy/status", s.requireAuth(s.handleAgyStatus))
	s.mux.HandleFunc("GET /api/agy/models", s.requireAuth(s.handleAgyModels))
	s.mux.HandleFunc("GET /api/agy/usage", s.requireAuth(s.handleAgyUsage))
	s.mux.HandleFunc("POST /api/agy/install", s.requireAdmin(s.handleAgyInstall))

	s.mux.HandleFunc("GET /api/remote-control/status", s.requireAdmin(s.handleRemoteControlStatus))
	s.mux.HandleFunc("POST /api/remote-control/restart", s.requireAdmin(s.handleRemoteControlRestart))

	s.registerQQBotRoutes()
	s.registerWeChatRoutes()
	s.registerTelegramRoutes()

	s.mux.HandleFunc("GET /api/fs/browse", s.requireAuth(s.handleFSBrowse))
	s.mux.HandleFunc("GET /api/workspace/folders", s.requireAuth(s.handleListWorkspaceFolders))
	s.mux.HandleFunc("POST /api/workspace/folders", s.requireAuth(s.handleCreateWorkspaceFolder))
	s.mux.HandleFunc("POST /api/workspace/course-folder", s.requireAuth(s.handleCreateCourseFolder))

	s.mux.HandleFunc("POST /api/uploads", s.requireAuth(s.handleUploadFile))
	s.mux.HandleFunc("GET /api/uploads/{sessionId}/{filename}", s.requireAuth(s.handleServeUpload))

	s.mux.HandleFunc("GET /api/sessions", s.requireAuth(s.handleListSessions))
	s.mux.HandleFunc("GET /api/sessions/search", s.requireAuth(s.handleSearchSessions))
	s.mux.HandleFunc("POST /api/sessions", s.requireAuth(s.handleCreateSession))
	s.mux.HandleFunc("DELETE /api/sessions", s.requireAuth(s.handleClearArchivedSessions))
	s.mux.HandleFunc("GET /api/sessions/{id}", s.requireAuth(s.handleGetSession))
	s.mux.HandleFunc("PATCH /api/sessions/{id}", s.requireAuth(s.handleUpdateSession))
	s.mux.HandleFunc("DELETE /api/sessions/{id}", s.requireAuth(s.handleDeleteSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/fork", s.requireAuth(s.handleForkSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/clear", s.requireAuth(s.handleClearSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/chat", s.requireAuth(s.handleSessionChat))
	s.mux.HandleFunc("GET /api/sessions/{id}/stream", s.requireAuth(s.handleSessionStream))
	s.mux.HandleFunc("POST /api/sessions/{id}/cancel", s.requireAuth(s.handleSessionCancel))
	s.mux.HandleFunc("POST /api/sessions/{id}/permission", s.requireAuth(s.handleSessionPermission))
	s.mux.HandleFunc("GET /api/sessions/{id}/files", s.requireAuth(s.handleListSessionFiles))
	s.mux.HandleFunc("GET /api/sessions/{id}/files/preview", s.requireAuth(s.handlePreviewSessionFile))
	s.mux.HandleFunc("GET /api/sessions/{id}/files/download", s.requireAuth(s.handleDownloadSessionFile))
	s.mux.HandleFunc("POST /api/sessions/{id}/files/mkdir", s.requireAuth(s.handleMkdirSessionFile))
	s.mux.HandleFunc("POST /api/sessions/{id}/files/upload", s.requireAuth(s.handleUploadSessionFile))

	// WebSocket terminal (validates either single-use ticket or session cookie)
	s.mux.HandleFunc("GET /api/terminal/ws", s.handleTerminalWS)

	// Embedded SPA static files
	s.mux.Handle("/", spaHandler())
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.authMgr.ValidateRequest(r); !ok {
			writeError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		next(w, r)
	}
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		user := s.currentUser(r)
		if user.FromGateway && !user.IsAdmin {
			writeError(w, http.StatusForbidden, "仅飞牛管理员可执行此操作")
			return
		}
		next(w, r)
	})
}

func (s *Server) canAccessConversation(user RequestUser, convID string) bool {
	if !user.FromGateway || convID == "" {
		return true
	}
	for _, sum := range s.sessStore.List() {
		if sum.ConversationID != convID {
			continue
		}
		if sum.OwnerID != "" {
			if sum.OwnerID != user.ID {
				return false
			}
		} else if !user.IsAdmin {
			return false
		}
	}
	return true
}

func isSameOriginWS(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	origHost := strings.ToLower(u.Host)
	candidates := []string{strings.ToLower(strings.TrimSpace(r.Host))}
	for _, h := range []string{"X-Forwarded-Host", "X-Original-Host"} {
		raw := strings.TrimSpace(r.Header.Get(h))
		if raw != "" {
			first := strings.TrimSpace(strings.Split(raw, ",")[0])
			if first != "" {
				candidates = append(candidates, strings.ToLower(first))
			}
		}
	}
	for _, cand := range candidates {
		if cand == "" {
			continue
		}
		if origHost == cand {
			return true
		}
		// Match host without explicit default port (:80 / :443).
		if strings.TrimSuffix(strings.TrimSuffix(origHost, ":80"), ":443") ==
			strings.TrimSuffix(strings.TrimSuffix(cand, ":80"), ":443") {
			return true
		}
	}
	return false
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "app": "antigravity-cli"})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	_, authenticated := s.authMgr.ValidateRequest(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":   s.authMgr.IsInitialized(),
		"authenticated": authenticated,
		"auth_disabled": s.authMgr.IsAuthDisabled(),
		"user":          s.currentUser(r),
	})
}

func (s *Server) handleAuthSkip(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user.FromGateway && !user.IsAdmin {
		writeError(w, http.StatusForbidden, "仅飞牛管理员可执行此操作")
		return
	}
	if err := s.authMgr.SkipInitialSetup(); err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, auth.ErrAlreadyInitialized) {
			code = http.StatusConflict
		}
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "auth_disabled": true})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user.FromGateway && !user.IsAdmin {
		writeError(w, http.StatusForbidden, "仅飞牛管理员可执行此操作")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	token, err := s.authMgr.SetupPassword(body.Password)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, auth.ErrAlreadyInitialized) {
			code = http.StatusConflict
		}
		writeError(w, code, err.Error())
		return
	}
	s.authMgr.SetSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "token": token})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	token, err := s.authMgr.Login(auth.ClientIPTrusted(r, s.trustGatewayHeaders), body.Password)
	if err != nil {
		code := http.StatusUnauthorized
		if errors.Is(err, auth.ErrRateLimited) {
			code = http.StatusTooManyRequests
		}
		writeError(w, code, err.Error())
		return
	}
	s.authMgr.SetSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "token": token})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	token := auth.ExtractToken(r)
	s.authMgr.Logout(token)
	s.authMgr.ClearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.authMgr.ChangePassword(body.CurrentPassword, body.NewPassword); err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, auth.ErrInvalidPassword) {
			code = http.StatusUnauthorized
		}
		writeError(w, code, err.Error())
		return
	}
	// All previous sessions are invalidated on password change; issue a fresh cookie so the caller stays signed in.
	if token, err := s.authMgr.IssueSession(); err == nil {
		s.authMgr.SetSessionCookie(w, r, token)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWSTicket(w http.ResponseWriter, _ *http.Request) {
	ticket, err := s.authMgr.CreateWSTicket()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ticket": ticket})
}

func (s *Server) publicSettingsForRequest(r *http.Request) config.PublicConfig {
	pub := s.cfgStore.Public()
	user := s.currentUser(r)
	rootA := s.userWorkspaceRoot(user)
	pub.UserMode = s.userMode(user)
	pub.AutoApprove = s.userAutoApprove(user) || (s.isNoviceUser(user) && pub.DefaultPermissionMode == "auto-safe")
	if rootA != "" {
		pub.WorkspaceScoped = true
		pub.WorkspaceRootName = filepath.Base(rootA)
	}
	if user.FromGateway && !user.IsAdmin {
		pub.UserWorkspaces = nil
		pub.UserModes = nil
		pub.UserAutoApprove = nil
		pub.AutoApproveExtraBlocked = nil
		if rootA != "" {
			pub.DefaultWorkspace = ""
		}
	}
	return pub
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.publicSettingsForRequest(r))
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		HTTPProxy             *string            `json:"http_proxy"`
		HTTPSProxy            *string            `json:"https_proxy"`
		NoProxy               *string            `json:"no_proxy"`
		DefaultModel          *string            `json:"default_model"`
		DefaultEffort         *string            `json:"default_effort"`
		DefaultPermissionMode *string            `json:"default_permission_mode"`
		AllowDangerousSkip    *bool              `json:"allow_dangerous_skip"`
		DefaultWorkspace      *string            `json:"default_workspace"`
		AgyBinaryPath         *string            `json:"agy_binary_path"`
		PersistentIdleMinutes *int               `json:"persistent_idle_minutes"`
		AuthDisabled          *bool              `json:"auth_disabled"`
		RemoteControlEnabled  *bool              `json:"remote_control_enabled"`
		UserWorkspaces        *map[string]string `json:"user_workspaces"`
		UserModes               *map[string]string `json:"user_modes"`
		UserAutoApprove         *map[string]bool   `json:"user_auto_approve"`
		AutoApproveExtraBlocked *[]string          `json:"auto_approve_extra_blocked"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	var cleanedUserWS map[string]string
	if body.UserWorkspaces != nil {
		cleaned := make(map[string]string, len(*body.UserWorkspaces))
		for k, v := range *body.UserWorkspaces {
			key := strings.TrimSpace(k)
			val := strings.TrimSpace(v)
			if key == "" || val == "" {
				continue
			}
			if !filepath.IsAbs(val) || strings.ContainsRune(val, 0) {
				writeError(w, http.StatusBadRequest, "用户工作区目录必须为绝对路径")
				return
			}
			cleaned[key] = filepath.Clean(val)
		}
		if len(cleaned) > 0 {
			cleanedUserWS = cleaned
		}
	}

	var cleanedUserModes map[string]string
	if body.UserModes != nil {
		cleaned := make(map[string]string, len(*body.UserModes))
		for k, v := range *body.UserModes {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			mode := strings.ToLower(strings.TrimSpace(v))
			switch mode {
			case "", "expert":
				// Default mode; omit from config.json to keep it tidy.
			case "novice":
				cleaned[key] = "novice"
			default:
				writeError(w, http.StatusBadRequest, "用户模式仅支持 expert 或 novice")
				return
			}
		}
		if len(cleaned) > 0 {
			cleanedUserModes = cleaned
		}
	}

	var cleanedUserAutoApprove map[string]bool
	if body.UserAutoApprove != nil {
		cleaned := make(map[string]bool, len(*body.UserAutoApprove))
		for k, enabled := range *body.UserAutoApprove {
			key := strings.TrimSpace(k)
			if key == "" || !enabled {
				continue
			}
			cleaned[key] = true
		}
		if len(cleaned) > 0 {
			cleanedUserAutoApprove = cleaned
		}
	}

	var cleanedExtraBlocked []string
	if body.AutoApproveExtraBlocked != nil {
		seen := make(map[string]bool, len(*body.AutoApproveExtraBlocked))
		for _, raw := range *body.AutoApproveExtraBlocked {
			item := strings.ToLower(strings.TrimSpace(filepath.Base(strings.TrimSpace(raw))))
			if item == "" || item == "." || item == "/" || seen[item] {
				continue
			}
			seen[item] = true
			cleanedExtraBlocked = append(cleanedExtraBlocked, item)
			if len(cleanedExtraBlocked) >= 100 {
				break
			}
		}
	}

	if body.AuthDisabled != nil && !*body.AuthDisabled && !s.authMgr.IsInitialized() {
		writeError(w, http.StatusBadRequest, "请先设置启动密码后再开启密码保护")
		return
	}
	wasDisabled := s.authMgr.IsAuthDisabled()
	prevCfg := s.cfgStore.Get()

	err := s.cfgStore.Update(func(c *config.Config) {
		if body.HTTPProxy != nil {
			c.HTTPProxy = strings.TrimSpace(*body.HTTPProxy)
		}
		if body.HTTPSProxy != nil {
			c.HTTPSProxy = strings.TrimSpace(*body.HTTPSProxy)
		}
		if body.NoProxy != nil {
			c.NoProxy = strings.TrimSpace(*body.NoProxy)
		}
		if body.DefaultModel != nil {
			c.DefaultModel = strings.TrimSpace(*body.DefaultModel)
		}
		if body.DefaultEffort != nil {
			c.DefaultEffort = strings.TrimSpace(*body.DefaultEffort)
		}
		if body.AllowDangerousSkip != nil {
			c.AllowDangerousSkip = *body.AllowDangerousSkip
		}
		if body.DefaultPermissionMode != nil {
			mode := strings.TrimSpace(*body.DefaultPermissionMode)
			switch mode {
			case "default", "accept-edits", "auto-safe", "plan", "bypass":
				c.DefaultPermissionMode = mode
			}
		}
		if !c.AllowDangerousSkip && c.DefaultPermissionMode == "bypass" {
			c.DefaultPermissionMode = "default"
		}
		if body.DefaultWorkspace != nil {
			c.DefaultWorkspace = strings.TrimSpace(*body.DefaultWorkspace)
		}
		if body.AgyBinaryPath != nil {
			c.AgyBinaryPath = strings.TrimSpace(*body.AgyBinaryPath)
		}
		if body.PersistentIdleMinutes != nil {
			mins := *body.PersistentIdleMinutes
			if mins < 0 {
				mins = 0
			}
			if mins > 120 {
				mins = 120
			}
			c.PersistentIdleMinutes = mins
		}
		if body.AuthDisabled != nil {
			c.AuthDisabled = *body.AuthDisabled
		}
		if body.RemoteControlEnabled != nil {
			c.RemoteControlEnabled = *body.RemoteControlEnabled
		}
		if body.UserWorkspaces != nil {
			c.UserWorkspaces = cleanedUserWS
		}
		if body.UserModes != nil {
			c.UserModes = cleanedUserModes
		}
		if body.UserAutoApprove != nil {
			c.UserAutoApprove = cleanedUserAutoApprove
		}
		if body.AutoApproveExtraBlocked != nil {
			c.AutoApproveExtraBlocked = cleanedExtraBlocked
		}
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if body.PersistentIdleMinutes != nil && *body.PersistentIdleMinutes == 0 {
		s.agyMgr.CloseChatPool()
	}

	nextCfg := s.cfgStore.Get()
	if nextCfg.HTTPProxy != prevCfg.HTTPProxy ||
		nextCfg.HTTPSProxy != prevCfg.HTTPSProxy ||
		nextCfg.NoProxy != prevCfg.NoProxy ||
		nextCfg.AgyBinaryPath != prevCfg.AgyBinaryPath {
		s.agyMgr.InvalidateAuthCache()
	}
	if body.RemoteControlEnabled != nil && nextCfg.RemoteControlEnabled != prevCfg.RemoteControlEnabled {
		s.agyMgr.SyncRemoteControl()
	} else if nextCfg.RemoteControlEnabled &&
		(nextCfg.HTTPProxy != prevCfg.HTTPProxy ||
			nextCfg.HTTPSProxy != prevCfg.HTTPSProxy ||
			nextCfg.NoProxy != prevCfg.NoProxy ||
			nextCfg.AgyBinaryPath != prevCfg.AgyBinaryPath ||
			nextCfg.DefaultWorkspace != prevCfg.DefaultWorkspace) {
		s.agyMgr.RestartRemoteControl()
	}

	// If re-enabling password protection from passwordless mode, issue a fresh session cookie
	// so the current browser remains authenticated.
	if wasDisabled && body.AuthDisabled != nil && !*body.AuthDisabled {
		if token, err := s.authMgr.IssueSession(); err == nil {
			s.authMgr.SetSessionCookie(w, r, token)
		}
	}
	writeJSON(w, http.StatusOK, s.publicSettingsForRequest(r))
}

func (s *Server) handleRemoteControlStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.agyMgr.RemoteControlStatus())
}

func (s *Server) handleListAutoApproveAudit(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	entries := s.agyMgr.ListAutoApproveAudit(limit)
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) handleClearAutoApproveAudit(w http.ResponseWriter, _ *http.Request) {
	if err := s.agyMgr.ClearAutoApproveAudit(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRemoteControlRestart(w http.ResponseWriter, _ *http.Request) {
	if !s.cfgStore.Get().RemoteControlEnabled {
		writeError(w, http.StatusBadRequest, "远程控制未开启")
		return
	}
	if !s.agyMgr.RestartRemoteControl() {
		s.agyMgr.SyncRemoteControl()
	}
	writeJSON(w, http.StatusOK, s.agyMgr.RemoteControlStatus())
}

func (s *Server) handleTestProxy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		HTTPProxy  string `json:"http_proxy"`
		HTTPSProxy string `json:"https_proxy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	result := s.agyMgr.TestProxy(r.Context(), body.HTTPProxy, body.HTTPSProxy)
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAgyStatus(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("refresh")))
	force := q == "1" || q == "true"
	st := s.agyMgr.GetStatusWithRefresh(r.Context(), force)
	user := s.currentUser(r)
	if user.FromGateway && len(st.WarmSessions) > 0 {
		filtered := make([]string, 0, len(st.WarmSessions))
		for _, sid := range st.WarmSessions {
			if sess, err := s.sessStore.Get(sid); err == nil && canAccessSession(user, sess) {
				filtered = append(filtered, sid)
			}
		}
		st.WarmSessions = filtered
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleAgyModels(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("refresh")))
	force := q == "1" || q == "true"
	models, err := s.agyMgr.ListModelsWithRefresh(r.Context(), force)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": []agy.ModelOption{}, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (s *Server) handleAgyUsage(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("refresh")))
	force := q == "1" || q == "true"
	rep := s.agyMgr.GetUsage(r.Context(), force)
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleAgyInstall(w http.ResponseWriter, r *http.Request) {
	sw, ok := newSSEWriter(w, r.Context(), s.sseHeartbeat)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	defer sw.Close()

	err := s.agyMgr.InstallOrUpgrade(r.Context(), func(line string) {
		_ = sw.Send("log", map[string]string{"line": line})
	})

	status := s.agyMgr.GetStatus(r.Context())
	if err != nil {
		_ = sw.Send("done", map[string]any{
			"ok":     false,
			"error":  err.Error(),
			"status": status,
		})
		return
	}
	_ = sw.Send("done", map[string]any{
		"ok":     true,
		"status": status,
	})
}

func (s *Server) handleFSBrowse(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("path")
	showHidden := r.URL.Query().Get("hidden") == "true"
	user := s.currentUser(r)
	rootA := s.userWorkspaceRoot(user)
	if user.FromGateway && !user.IsAdmin && rootA != "" {
		resp, err := fsapi.BrowseScoped(rootA, target, showHidden)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, fsapi.ErrOutsideRoot) {
				code = http.StatusForbidden
			}
			writeError(w, code, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp, err := fsapi.Browse(s.cfgStore.Paths(), target, showHidden)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

type sessionDetailResponse struct {
	*session.Session
	ActiveRun *ChatRunSnapshot `json:"active_run,omitempty"`
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	archivedParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("archived")))
	archivedCount := 0
	list := s.sessStore.ListFiltered(func(sess *session.Session) bool {
		if !canAccessSession(user, sess) {
			return false
		}
		if sess.Archived {
			archivedCount++
		}
		switch archivedParam {
		case "all":
			return true
		case "true", "1":
			return sess.Archived
		default:
			return !sess.Archived
		}
	})
	for i := range list {
		list[i].Running = s.runMgr.IsRunning(list[i].ID)
	}
	list = s.decorateSummariesForUser(user, list)
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions":       list,
		"archived_count": archivedCount,
	})
}

func normalizePermissionMode(raw string, allowBypass bool) (string, bool) {
	mode := strings.TrimSpace(raw)
	switch mode {
	case "default", "accept-edits", "auto-safe", "plan":
		return mode, true
	case "bypass":
		if allowBypass {
			return "bypass", true
		}
		return "default", true
	default:
		return "", false
	}
}

const noWorkspaceContextPrefix = "<chat_mode_context>\n当前会话处于「无工作区纯对话模式」，未关联任何本地或 NAS 文件夹。请直接以自然对话方式回答问题，不要扫描、列出、读取或修改本地磁盘或 NAS 文件（用户本条消息明确附带的上传附件除外）。如果用户希望查看、整理或修改 NAS 中的文件，请友好提示他们切换到「Work 工作」模式或点击「关联文件夹」。\n</chat_mode_context>\n\n"

func normalizeStudyMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", true
	case "explore":
		return "explore", true
	case "review":
		return "review", true
	default:
		return "", false
	}
}

func listStudyMaterialNames(workspace string, maxItems int) []string {
	ws := strings.TrimSpace(workspace)
	if ws == "" {
		return nil
	}
	if maxItems <= 0 {
		maxItems = 30
	}
	entries, err := os.ReadDir(ws)
	if err != nil {
		return nil
	}
	var names []string
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if de.IsDir() {
			names = append(names, name+"/")
		} else {
			names = append(names, name)
		}
		if len(names) >= maxItems {
			break
		}
	}
	return names
}

func buildStudyModeContextPrefix(sess *session.Session, materials []string) string {
	if sess == nil || sess.StudyMode == "" {
		return ""
	}
	course := strings.TrimSpace(sess.StudyCourse)
	if course == "" {
		if sess.Workspace != "" {
			course = filepath.Base(filepath.Clean(sess.Workspace))
		} else {
			course = "当前课程"
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("<study_mode_context mode=\"%s\">\n", sess.StudyMode))
	sb.WriteString(fmt.Sprintf("当前会话处于「学习模式」，课程：《%s》。\n", course))
	if len(materials) > 0 {
		sb.WriteString("课程文件夹内当前可见的电子教材/资料：\n")
		for _, m := range materials {
			sb.WriteString("- " + m + "\n")
		}
	} else {
		sb.WriteString("课程文件夹内暂时还没有检测到电子教材文件。如需结合教材解答或出题，请先提示用户把电子教材放入该课程文件夹或直接上传。\n")
	}

	if sess.StudyMode == "explore" {
		sb.WriteString("\n当前子模式：自由探索模式\n")
		sb.WriteString("要求：\n")
		sb.WriteString("1. 结合课程文件夹中的电子教材内容解答用户的各种问题，尽可能指出对应的文件名、章节或页码/小节位置。\n")
		sb.WriteString("2. 如果某内容在当前教材里没有覆盖，请明确说明“当前教材中未提及”，再基于通用知识补充。\n")
		sb.WriteString("3. 解释清晰有条理，鼓励追问，语气平和、踏实。\n")
	} else if sess.StudyMode == "review" {
		sb.WriteString("\n当前子模式：考试复习模式\n")
		if d := strings.TrimSpace(sess.StudyExamDate); d != "" {
			sb.WriteString(fmt.Sprintf("考试时间：%s\n", d))
		} else {
			sb.WriteString("考试时间：尚未提供\n")
		}
		if sc := strings.TrimSpace(sess.StudyExamScope); sc != "" {
			sb.WriteString(fmt.Sprintf("考试范围：%s\n", sc))
		} else {
			sb.WriteString("考试范围：尚未提供\n")
		}
		sb.WriteString("\n工作流程：\n")
		sb.WriteString("1. 信息收集：如果考试时间或考试范围尚未提供，先简要引导用户补充，不要直接开考。\n")
		sb.WriteString("2. 复习规划：结合当前时间、考试时间、考试范围以及课程文件夹中的教材内容，给出清晰可执行的分阶段/分天复习计划，并说明优先重点。\n")
		sb.WriteString("3. 问答复习：按规划依次用问答方式带领用户复习，每次只提 1 个针对性问题并标注当前进度（如「第 1 阶段 · 第 2 题」），等待用户作答后再继续。\n")
		sb.WriteString("4. 反馈规则（必须严格遵守）：\n")
		sb.WriteString("   - 直接、客观、实事求是：答对了就明确说“对了”并简述关键点；答错了或漏了关键条件就明确说“不对，这里……”并指出具体错在哪里及教材依据/正确解法。\n")
		sb.WriteString("   - 禁止硬夸、捧杀或敷衍鼓励（例如不要说“你太棒了！”“已经很厉害了！”“没关系你已经很努力了！”）。\n")
		sb.WriteString("   - 语气平和克制、就事论事，不要指责、讽刺或使用过强的情绪词。\n")
		sb.WriteString("   - 每完成一个小阶段，简短小结已掌握点和薄弱点，必要时回炉巩固。\n")
	}
	sb.WriteString("</study_mode_context>\n\n")
	return sb.String()
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title           string   `json:"title"`
		Workspace       string   `json:"workspace"`
		WorkspaceFolder *string  `json:"workspace_folder"`
		NoWorkspace     *bool    `json:"no_workspace"`
		ExtraDirs       []string `json:"extra_dirs"`
		Model           string   `json:"model"`
		Effort          string   `json:"effort"`
		PermissionMode  string   `json:"permission_mode"`
		StudyMode       string   `json:"study_mode"`
		StudyCourse     string   `json:"study_course"`
		StudyExamDate   string   `json:"study_exam_date"`
		StudyExamScope  string   `json:"study_exam_scope"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	studyMode, ok := normalizeStudyMode(body.StudyMode)
	if !ok {
		writeError(w, http.StatusBadRequest, "学习模式仅支持 explore 或 review")
		return
	}

	cfg := s.cfgStore.Get()
	user := s.currentUser(r)
	rootA := s.userWorkspaceRoot(user)
	strictScoped := user.FromGateway && !user.IsAdmin && rootA != ""
	noWorkspace := body.NoWorkspace != nil && *body.NoWorkspace
	if studyMode != "" {
		noWorkspace = false
	}

	if noWorkspace {
		body.Workspace = ""
		body.ExtraDirs = nil
	} else if rootA != "" {
		if body.WorkspaceFolder != nil {
			resolved, err := fsapi.ResolveScopedWorkspace(rootA, *body.WorkspaceFolder)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			body.Workspace = resolved
		} else if strings.TrimSpace(body.Workspace) != "" {
			if strictScoped && !fsapi.IsWithinRoot(rootA, body.Workspace) {
				writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
				return
			}
			body.Workspace = filepath.Clean(strings.TrimSpace(body.Workspace))
		} else {
			body.Workspace = rootA
		}
		if strictScoped {
			for _, d := range body.ExtraDirs {
				trimmed := strings.TrimSpace(d)
				if trimmed != "" && !fsapi.IsWithinRoot(rootA, trimmed) {
					writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
					return
				}
			}
		}
	} else if body.Workspace == "" {
		body.Workspace = cfg.DefaultWorkspace
	}
	isNovice := s.isNoviceUser(user)
	if isNovice {
		if body.Model == "" {
			body.Model, body.Effort = resolveNoviceChatModel(s.agyMgr.CachedModels())
		}
		body.PermissionMode = s.effectiveNovicePermissionMode(user)
	} else {
		if body.Model == "" {
			body.Model = cfg.DefaultModel
		}
		if body.Effort == "" {
			body.Effort = cfg.DefaultEffort
		}
		if body.PermissionMode == "" {
			if s.userAutoApprove(user) {
				body.PermissionMode = "auto-safe"
			} else {
				body.PermissionMode = cfg.DefaultPermissionMode
			}
		}
		if mode, ok := normalizePermissionMode(body.PermissionMode, cfg.AllowDangerousSkip); ok {
			body.PermissionMode = mode
		} else {
			body.PermissionMode = "default"
		}
	}

	sess, err := s.sessStore.CreateWithOwnerAndMode(user.ID, user.Username, body.Title, body.Workspace, noWorkspace, body.ExtraDirs, body.Model, body.Effort, body.PermissionMode)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if studyMode != "" || strings.TrimSpace(body.StudyCourse) != "" || strings.TrimSpace(body.StudyExamDate) != "" || strings.TrimSpace(body.StudyExamScope) != "" {
		if updated, uErr := s.sessStore.Update(sess.ID, func(cur *session.Session) {
			cur.StudyMode = studyMode
			cur.StudyCourse = strings.TrimSpace(body.StudyCourse)
			cur.StudyExamDate = strings.TrimSpace(body.StudyExamDate)
			cur.StudyExamScope = strings.TrimSpace(body.StudyExamScope)
		}); uErr == nil {
			sess = updated
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.decorateSessionForUser(user, sess))
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, user, err := s.getAccessibleSession(r, id)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sessionDetailResponse{
		Session:   s.decorateSessionForUser(user, sess),
		ActiveRun: s.runMgr.Snapshot(id),
	})
}

func (s *Server) handleUpdateSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existingSess, user, err := s.getAccessibleSession(r, id)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var body struct {
		Title           *string   `json:"title"`
		Workspace       *string   `json:"workspace"`
		WorkspaceFolder *string   `json:"workspace_folder"`
		NoWorkspace     *bool     `json:"no_workspace"`
		ExtraDirs       *[]string `json:"extra_dirs"`
		Model           *string   `json:"model"`
		Effort          *string   `json:"effort"`
		PermissionMode  *string   `json:"permission_mode"`
		StudyMode       *string   `json:"study_mode"`
		StudyCourse     *string   `json:"study_course"`
		StudyExamDate   *string   `json:"study_exam_date"`
		StudyExamScope  *string   `json:"study_exam_scope"`
		Pinned          *bool     `json:"pinned"`
		Archived        *bool     `json:"archived"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	var normalizedStudyMode *string
	if body.StudyMode != nil {
		m, ok := normalizeStudyMode(*body.StudyMode)
		if !ok {
			writeError(w, http.StatusBadRequest, "学习模式仅支持 explore 或 review")
			return
		}
		normalizedStudyMode = &m
	}

	rootA := s.userWorkspaceRoot(user)
	strictScoped := user.FromGateway && !user.IsAdmin && rootA != ""
	targetNoWorkspace := existingSess.NoWorkspace
	var resolvedWS *string

	if normalizedStudyMode != nil && *normalizedStudyMode != "" {
		targetNoWorkspace = false
	}

	if body.NoWorkspace != nil && *body.NoWorkspace && (normalizedStudyMode == nil || *normalizedStudyMode == "") {
		targetNoWorkspace = true
		empty := ""
		resolvedWS = &empty
	} else {
		if rootA != "" && body.WorkspaceFolder != nil {
			resolved, resErr := fsapi.ResolveScopedWorkspace(rootA, *body.WorkspaceFolder)
			if resErr != nil {
				writeError(w, http.StatusBadRequest, resErr.Error())
				return
			}
			resolvedWS = &resolved
			targetNoWorkspace = false
		} else if body.Workspace != nil {
			ws := strings.TrimSpace(*body.Workspace)
			if strictScoped {
				if ws == "" {
					ws = rootA
				} else if !fsapi.IsWithinRoot(rootA, ws) {
					writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
					return
				}
			}
			resolvedWS = &ws
			if ws != "" {
				targetNoWorkspace = false
			}
		}
		if (body.NoWorkspace != nil && !*body.NoWorkspace) || (normalizedStudyMode != nil && *normalizedStudyMode != "" && existingSess.NoWorkspace) {
			targetNoWorkspace = false
			if resolvedWS == nil && existingSess.Workspace == "" {
				defWS := s.cfgStore.Get().DefaultWorkspace
				if rootA != "" {
					defWS = rootA
				}
				resolvedWS = &defWS
			}
		}
		if strictScoped && body.ExtraDirs != nil {
			for _, d := range *body.ExtraDirs {
				trimmed := strings.TrimSpace(d)
				if trimmed != "" && !fsapi.IsWithinRoot(rootA, trimmed) {
					writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
					return
				}
			}
		}
	}

	noWorkspaceChanged := targetNoWorkspace != existingSess.NoWorkspace
	workspaceChanged := !targetNoWorkspace && resolvedWS != nil && *resolvedWS != existingSess.Workspace
	studyChanged := (normalizedStudyMode != nil && *normalizedStudyMode != existingSess.StudyMode) ||
		(body.StudyCourse != nil && strings.TrimSpace(*body.StudyCourse) != existingSess.StudyCourse) ||
		(body.StudyExamDate != nil && strings.TrimSpace(*body.StudyExamDate) != existingSess.StudyExamDate) ||
		(body.StudyExamScope != nil && strings.TrimSpace(*body.StudyExamScope) != existingSess.StudyExamScope)

	onlyArchiveMeta := (body.Archived != nil || body.Pinned != nil) &&
		body.Title == nil &&
		resolvedWS == nil &&
		body.NoWorkspace == nil &&
		body.ExtraDirs == nil &&
		body.Model == nil &&
		body.Effort == nil &&
		body.PermissionMode == nil &&
		body.StudyMode == nil &&
		body.StudyCourse == nil &&
		body.StudyExamDate == nil &&
		body.StudyExamScope == nil

	updateFn := func(sess *session.Session) {
		if body.Title != nil && strings.TrimSpace(*body.Title) != "" {
			sess.Title = strings.TrimSpace(*body.Title)
		}
		sess.NoWorkspace = targetNoWorkspace
		if targetNoWorkspace {
			sess.Workspace = ""
			sess.ExtraDirs = nil
		} else {
			if resolvedWS != nil {
				sess.Workspace = *resolvedWS
			}
			if body.ExtraDirs != nil {
				sess.ExtraDirs = append([]string(nil), (*body.ExtraDirs)...)
			}
		}
		if normalizedStudyMode != nil {
			sess.StudyMode = *normalizedStudyMode
		}
		if body.StudyCourse != nil {
			sess.StudyCourse = strings.TrimSpace(*body.StudyCourse)
		}
		if body.StudyExamDate != nil {
			sess.StudyExamDate = strings.TrimSpace(*body.StudyExamDate)
		}
		if body.StudyExamScope != nil {
			sess.StudyExamScope = strings.TrimSpace(*body.StudyExamScope)
		}
		if noWorkspaceChanged || studyChanged {
			sess.ConversationID = ""
		}
		if body.Model != nil {
			sess.Model = strings.TrimSpace(*body.Model)
		}
		if body.Effort != nil {
			sess.Effort = strings.TrimSpace(*body.Effort)
		}
		if s.isNoviceUser(user) {
			sess.PermissionMode = s.effectiveNovicePermissionMode(user)
		} else if body.PermissionMode != nil {
			if mode, ok := normalizePermissionMode(*body.PermissionMode, s.cfgStore.Get().AllowDangerousSkip); ok {
				sess.PermissionMode = mode
			}
		}
		if body.Pinned != nil {
			sess.Pinned = *body.Pinned
		}
		if body.Archived != nil {
			if *body.Archived {
				if !sess.Archived || sess.ArchivedAt == nil {
					now := time.Now()
					sess.ArchivedAt = &now
				}
				sess.Archived = true
				sess.Pinned = false
			} else {
				sess.Archived = false
				sess.ArchivedAt = nil
			}
		}
	}

	var sess *session.Session
	if onlyArchiveMeta {
		sess, err = s.sessStore.UpdatePreserveTimestamp(id, updateFn)
	} else {
		sess, err = s.sessStore.Update(id, updateFn)
	}
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if (body.Archived != nil && *body.Archived) || noWorkspaceChanged || workspaceChanged || studyChanged {
		if body.Archived != nil && *body.Archived {
			s.runMgr.Cancel(id)
		}
		s.agyMgr.CloseSession(id)
	}
	writeJSON(w, http.StatusOK, sessionDetailResponse{
		Session:   s.decorateSessionForUser(user, sess),
		ActiveRun: s.runMgr.Snapshot(id),
	})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.getAccessibleSession(r, id); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.runMgr.Cancel(id)
	s.agyMgr.CloseSession(id)
	if err := s.sessStore.Delete(id); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cleanupSessionUploads(id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSearchSessions(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"hits": []session.SearchHit{}})
		return
	}
	user := s.currentUser(r)
	isNovice := s.isNoviceUser(user)
	rootA := s.userWorkspaceRoot(user)
	strictScoped := user.FromGateway && !user.IsAdmin && rootA != ""

	rawHits := s.sessStore.Search(q, func(sess *session.Session) bool {
		return canAccessSession(user, sess)
	}, !isNovice, 30)

	hits := make([]session.SearchHit, 0, len(rawHits))
	lq := strings.ToLower(q)
	for _, h := range rawHits {
		if h.NoWorkspace {
			h.Workspace = ""
			h.WorkspaceLabel = ""
			hits = append(hits, h)
			continue
		}
		if rootA != "" {
			h.WorkspaceLabel = fsapi.FormatWorkspaceLabel(rootA, h.Workspace)
		}
		if strictScoped {
			if h.MatchRole == "workspace" && !strings.Contains(strings.ToLower(h.WorkspaceLabel), lq) {
				continue
			}
			if h.MatchRole == "workspace" {
				h.Snippet = h.WorkspaceLabel
			}
			h.Workspace = ""
		}
		hits = append(hits, h)
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

func (s *Server) handleForkSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, user, err := s.getAccessibleSession(r, id)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var body struct {
		Title         string `json:"title"`
		UpToMessageID string `json:"up_to_message_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	forked, err := s.sessStore.Fork(sess.ID, strings.TrimSpace(body.Title), strings.TrimSpace(body.UpToMessageID))
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	attachmentsChanged := s.cloneSessionUploadsForFork(sess.ID, forked.ID, forked.Messages)
	needUpdate := attachmentsChanged

	if s.isNoviceUser(user) {
		targetPerm := s.effectiveNovicePermissionMode(user)
		if forked.PermissionMode != targetPerm {
			forked.PermissionMode = targetPerm
			needUpdate = true
		}
	}

	rootA := s.userWorkspaceRoot(user)
	strictScoped := user.FromGateway && !user.IsAdmin && rootA != ""
	if forked.NoWorkspace {
		if forked.Workspace != "" || len(forked.ExtraDirs) > 0 {
			forked.Workspace = ""
			forked.ExtraDirs = nil
			needUpdate = true
		}
	} else if strictScoped {
		if strings.TrimSpace(forked.Workspace) == "" || !fsapi.IsWithinRoot(rootA, forked.Workspace) {
			forked.Workspace = rootA
			needUpdate = true
		}
		if len(forked.ExtraDirs) > 0 {
			filtered := make([]string, 0, len(forked.ExtraDirs))
			for _, d := range forked.ExtraDirs {
				trimmed := strings.TrimSpace(d)
				if trimmed != "" && fsapi.IsWithinRoot(rootA, trimmed) {
					filtered = append(filtered, d)
				}
			}
			if len(filtered) != len(forked.ExtraDirs) {
				forked.ExtraDirs = filtered
				needUpdate = true
			}
		}
	}

	if needUpdate {
		msgsCopy := forked.Messages
		permCopy := forked.PermissionMode
		wsCopy := forked.Workspace
		extraCopy := forked.ExtraDirs
		if updated, uErr := s.sessStore.Update(forked.ID, func(cur *session.Session) {
			cur.Messages = msgsCopy
			cur.PermissionMode = permCopy
			cur.Workspace = wsCopy
			cur.ExtraDirs = extraCopy
		}); uErr == nil {
			forked = updated
		}
	}

	writeJSON(w, http.StatusCreated, s.decorateSessionForUser(user, forked))
}

func (s *Server) handleClearSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	_, user, err := s.getAccessibleSession(r, id)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.runMgr.IsRunning(id) {
		writeError(w, http.StatusConflict, "当前会话正在执行任务中，请先停止生成再清空记录")
		return
	}
	s.agyMgr.CloseSession(id)
	cleared, err := s.sessStore.ClearMessages(id)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.cleanupSessionUploads(id)
	writeJSON(w, http.StatusOK, s.decorateSessionForUser(user, cleared))
}

func buildForkContextPrefix(msgs []session.Message) string {
	const (
		maxMessages   = 12
		maxPerMsgRune = 600
		maxTotalRune  = 5000
	)
	var lines []string
	for i := len(msgs) - 1; i >= 0 && len(lines) < maxMessages; i-- {
		m := msgs[i]
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		rs := []rune(content)
		if len(rs) > maxPerMsgRune {
			content = string(rs[:maxPerMsgRune]) + "…"
		}
		roleLabel := "助手"
		if m.Role == "user" {
			roleLabel = "用户"
		}
		lines = append(lines, roleLabel+": "+content)
	}
	if len(lines) == 0 {
		return ""
	}
	// Reverse back to chronological order.
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	body := strings.Join(lines, "\n\n")
	if utf8.RuneCountInString(body) > maxTotalRune {
		rs := []rune(body)
		body = "…" + string(rs[len(rs)-maxTotalRune:])
	}
	return "<prior_conversation_context>\n" + body + "\n</prior_conversation_context>\n\n当前用户新消息：\n"
}

func (s *Server) handleClearArchivedSessions(w http.ResponseWriter, r *http.Request) {
	archivedParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("archived")))
	if archivedParam != "true" && archivedParam != "1" {
		writeError(w, http.StatusBadRequest, "必须指定 archived=true 才能批量清空归档会话")
		return
	}
	user := s.currentUser(r)
	targets := s.sessStore.ListFiltered(func(sess *session.Session) bool {
		return canAccessSession(user, sess) && sess.Archived
	})
	deleted := 0
	for _, sum := range targets {
		s.runMgr.Cancel(sum.ID)
		s.agyMgr.CloseSession(sum.ID)
		if err := s.sessStore.Delete(sum.ID); err == nil {
			s.cleanupSessionUploads(sum.ID)
			deleted++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted})
}

func (s *Server) handleSessionChat(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, user, err := s.getAccessibleSession(r, id)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var body struct {
		Prompt         string               `json:"prompt"`
		Attachments    []session.Attachment `json:"attachments,omitempty"`
		Workspace      string               `json:"workspace,omitempty"`
		ExtraDirs      []string             `json:"extra_dirs,omitempty"`
		Model          *string              `json:"model,omitempty"`
		Effort         *string              `json:"effort,omitempty"`
		PermissionMode string               `json:"permission_mode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	prompt := strings.TrimSpace(body.Prompt)
	if prompt == "" && len(body.Attachments) == 0 {
		writeError(w, http.StatusBadRequest, "消息内容和附件不能同时为空")
		return
	}

	rootA := s.userWorkspaceRoot(user)
	strictScoped := user.FromGateway && !user.IsAdmin && rootA != ""
	if strictScoped && !sess.NoWorkspace {
		if body.Workspace != "" && !fsapi.IsWithinRoot(rootA, body.Workspace) {
			writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
			return
		}
		if body.ExtraDirs != nil {
			for _, d := range body.ExtraDirs {
				trimmed := strings.TrimSpace(d)
				if trimmed != "" && !fsapi.IsWithinRoot(rootA, trimmed) {
					writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
					return
				}
			}
		}
	}

	cleanAttachments, uploadDirs, err := s.sanitizeChatAttachments(sess.ID, user, body.Attachments)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Reserve an active run before mutating the session so concurrent requests
	// fail fast with 409 without appending duplicate user messages.
	run, err := s.runMgr.Reserve(id, sess.ConversationID)
	if err != nil {
		if errors.Is(err, ErrRunAlreadyActive) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	abortUnstartedRun := func(status, errMsg string) {
		run.Cancel()
		run.finish(status, "", nil, errMsg)
		s.runMgr.Release(id, run)
	}

	isNovice := s.isNoviceUser(user)
	// Update session settings if overridden on this turn, auto-unarchive, and auto-title on first message
	sess, err = s.sessStore.Update(id, func(cur *session.Session) {
		if cur.Archived {
			cur.Archived = false
			cur.ArchivedAt = nil
		}
		if !cur.NoWorkspace {
			if body.Workspace != "" {
				cur.Workspace = body.Workspace
			}
			if strictScoped && (cur.Workspace == "" || !fsapi.IsWithinRoot(rootA, cur.Workspace)) {
				cur.Workspace = rootA
			}
			if body.ExtraDirs != nil {
				cur.ExtraDirs = append([]string(nil), body.ExtraDirs...)
			}
		}
		if body.Model != nil && strings.TrimSpace(*body.Model) != "" {
			cur.Model = strings.TrimSpace(*body.Model)
			if body.Effort != nil {
				cur.Effort = strings.TrimSpace(*body.Effort)
			}
		} else if body.Effort != nil && strings.TrimSpace(*body.Effort) != "" {
			cur.Effort = strings.TrimSpace(*body.Effort)
		}
		if isNovice {
			cur.PermissionMode = s.effectiveNovicePermissionMode(user)
			if cur.Model == "" {
				cur.Model, cur.Effort = resolveNoviceChatModel(s.agyMgr.CachedModels())
			}
		} else if body.PermissionMode != "" {
			if mode, ok := normalizePermissionMode(body.PermissionMode, s.cfgStore.Get().AllowDangerousSkip); ok {
				cur.PermissionMode = mode
			}
		}
		if len(cur.Messages) == 0 && (cur.Title == "" || cur.Title == "新对话") {
			titleSrc := prompt
			if titleSrc == "" && len(cleanAttachments) > 0 {
				titleSrc = "附件: " + cleanAttachments[0].Name
			}
			cur.Title = truncateTitle(titleSrc, 28)
		}
	})
	if err != nil {
		abortUnstartedRun("error", err.Error())
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Capture prior messages on a forked session so the new ACP conversation inherits context.
	priorContextPrefix := ""
	if sess.ConversationID == "" && len(sess.Messages) > 0 {
		priorContextPrefix = buildForkContextPrefix(sess.Messages)
	}

	// Persist user message immediately
	if _, err := s.sessStore.AppendMessage(id, session.Message{
		Role:        "user",
		Content:     prompt,
		Attachments: cleanAttachments,
	}); err != nil {
		abortUnstartedRun("error", err.Error())
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Build effective prompt + extraDirs when attachments are included
	effectivePrompt := prompt
	if priorContextPrefix != "" {
		effectivePrompt = priorContextPrefix + effectivePrompt
	}
	if sess.NoWorkspace && sess.ConversationID == "" {
		effectivePrompt = noWorkspaceContextPrefix + effectivePrompt
	} else if sess.StudyMode != "" && !sess.NoWorkspace && sess.ConversationID == "" {
		materials := listStudyMaterialNames(sess.Workspace, 30)
		effectivePrompt = buildStudyModeContextPrefix(sess, materials) + effectivePrompt
	}
	var effectiveExtraDirs []string
	if !sess.NoWorkspace {
		effectiveExtraDirs = append([]string(nil), sess.ExtraDirs...)
	}
	if len(cleanAttachments) > 0 {
		var sb strings.Builder
		if effectivePrompt != "" {
			sb.WriteString(effectivePrompt)
			sb.WriteString("\n\n")
		} else {
			sb.WriteString("请查看并分析以下附件：\n\n")
		}
		sb.WriteString("附带文件（位于本地磁盘，请直接读取）：\n")
		for _, att := range cleanAttachments {
			kind := "文件"
			if att.IsImage {
				kind = "图片"
			}
			sb.WriteString(fmt.Sprintf("- [%s] %s (%s)\n", kind, att.Name, att.Path))
		}
		effectivePrompt = sb.String()

		for _, uploadDir := range uploadDirs {
			hasUploadDir := false
			for _, d := range effectiveExtraDirs {
				if d == uploadDir {
					hasUploadDir = true
					break
				}
			}
			if !hasUploadDir {
				effectiveExtraDirs = append(effectiveExtraDirs, uploadDir)
			}
		}
	}

	sw, ok := newSSEWriter(w, r.Context(), s.sseHeartbeat)
	if !ok {
		abortUnstartedRun("error", "streaming unsupported")
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	defer sw.Close()

	scopedRoot := ""
	if strictScoped && !sess.NoWorkspace {
		scopedRoot = rootA
	}
	reqWorkspace := sess.Workspace
	if sess.NoWorkspace {
		reqWorkspace = ""
	}
	// Subscribe before starting the background goroutine so no initial events are missed.
	snap, sub := run.subscribe()
	go s.executeChatRun(run, agy.ChatRequest{
		SessionID:      sess.ID,
		Prompt:         effectivePrompt,
		ConversationID: sess.ConversationID,
		Workspace:      reqWorkspace,
		NoWorkspace:    sess.NoWorkspace,
		ScopedRoot:     scopedRoot,
		ExtraDirs:      effectiveExtraDirs,
		Model:          sess.Model,
		Effort:         sess.Effort,
		PermissionMode: sess.PermissionMode,
	})

	s.streamRunToSSE(sw, r.Context(), run, snap, sub)
}

func (s *Server) executeChatRun(run *chatRun, req agy.ChatRequest) {
	defer run.Cancel()
	defer s.runMgr.Release(run.sessionID, run)

	result, runErr := s.chatRunner(run.ctx, req, run.onEvent)
	if runErr != nil && result == nil {
		errMsg := runErr.Error()
		status := "error"
		if errors.Is(runErr, context.Canceled) {
			status = "cancelled"
			errMsg = "已停止生成"
		}
		_, _ = s.sessStore.AppendMessage(run.sessionID, session.Message{
			Role:  "assistant",
			Error: errMsg,
		})
		run.finish(status, "", nil, errMsg)
		return
	}

	if result != nil {
		if errors.Is(runErr, context.Canceled) && result.Message.Error == "" {
			result.Message.Error = "已停止生成"
		}
		if result.ConversationID != "" {
			_, _ = s.sessStore.Update(run.sessionID, func(cur *session.Session) {
				cur.ConversationID = result.ConversationID
			})
		}
		_, _ = s.sessStore.AppendMessage(run.sessionID, result.Message)

		status := "done"
		if errors.Is(runErr, context.Canceled) {
			status = "cancelled"
		} else if result.Message.Error != "" {
			status = "error"
		}
		run.finish(status, result.ConversationID, result.Message.Usage, result.Message.Error)
		return
	}

	run.finish("done", "", nil, "")
}

func (s *Server) handleSessionStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.getAccessibleSession(r, id); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	sw, ok := newSSEWriter(w, r.Context(), s.sseHeartbeat)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	defer sw.Close()

	run := s.runMgr.Get(id)
	if run == nil {
		_ = sw.Send("done", runStreamEvent{Type: "done"})
		return
	}

	snap, sub := run.subscribe()
	s.streamRunToSSE(sw, r.Context(), run, snap, sub)
}

func (s *Server) streamRunToSSE(
	sw *sseWriter,
	reqCtx context.Context,
	run *chatRun,
	snap ChatRunSnapshot,
	sub *runSubscriber,
) {
	if sub != nil {
		defer run.unsubscribe(sub)
	}

	if err := sw.Send("snapshot", runStreamEvent{
		Type:     "snapshot",
		RunID:    snap.RunID,
		Seq:      snap.Seq,
		Snapshot: &snap,
	}); err != nil {
		return
	}

	if sub == nil {
		_ = sw.Send("done", runStreamEvent{
			Type:           "done",
			RunID:          snap.RunID,
			Seq:            snap.Seq,
			ConversationID: snap.ConversationID,
			Usage:          snap.Usage,
			Error:          snap.Error,
		})
		return
	}

	for {
		select {
		case <-reqCtx.Done():
			// Detach listener only; keep the background chat run alive.
			return
		case ev, ok := <-sub.ch:
			if !ok {
				return
			}
			if err := sw.Send(ev.Type, ev); err != nil {
				return
			}
			if ev.Type == "done" {
				return
			}
		}
	}
}

func (s *Server) handleSessionCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.getAccessibleSession(r, id); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cancelled := s.runMgr.Cancel(id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": cancelled})
}

func (s *Server) handleSessionPermission(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, _, err := s.getAccessibleSession(r, id); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			writeError(w, http.StatusNotFound, "会话不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var body struct {
		RequestID string `json:"request_id"`
		OptionID  string `json:"option_id"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if strings.TrimSpace(body.RequestID) == "" {
		writeError(w, http.StatusBadRequest, "缺少 request_id")
		return
	}
	if err := s.agyMgr.ResolvePermission(id, body.RequestID, agy.PermissionDecision{
		OptionID:  body.OptionID,
		Cancelled: body.Cancelled,
	}); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user.FromGateway && !user.IsAdmin {
		writeError(w, http.StatusForbidden, "仅飞牛管理员可使用内置终端")
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if ticket == "" || !s.authMgr.ConsumeWSTicket(ticket) {
		writeError(w, http.StatusUnauthorized, "WebSocket 鉴权失败")
		return
	}
	convID := strings.TrimSpace(r.URL.Query().Get("conversation"))
	if convID != "" && !s.canAccessConversation(user, convID) {
		writeError(w, http.StatusForbidden, "无权访问该会话")
		return
	}

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols < 0 {
		cols = 0
	} else if cols > 1000 {
		cols = 1000
	}
	if rows < 0 {
		rows = 0
	} else if rows > 500 {
		rows = 500
	}

	opts := agy.PTYOptions{
		Mode:           r.URL.Query().Get("mode"),
		Workspace:      r.URL.Query().Get("workspace"),
		ConversationID: convID,
		Cols:           uint16(cols),
		Rows:           uint16(rows),
	}

	if err := s.agyMgr.ServePTY(conn, opts); err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("\r\n\x1b[31m"+err.Error()+"\x1b[0m\r\n"))
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func truncateTitle(s string, maxRunes int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes]) + "…"
}
