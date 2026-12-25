package server

import (
	"encoding/json"
	"net/http"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/telegram"
)

func (s *Server) registerTelegramRoutes() {
	s.mux.HandleFunc("GET /api/telegram/status", s.requireAdmin(s.handleTelegramStatus))
	s.mux.HandleFunc("PUT /api/telegram/config", s.requireAdmin(s.handleTelegramUpdateConfig))
	s.mux.HandleFunc("POST /api/telegram/bind", s.requireAdmin(s.handleTelegramBind))
	s.mux.HandleFunc("POST /api/telegram/unbind", s.requireAdmin(s.handleTelegramUnbind))
	s.mux.HandleFunc("POST /api/telegram/restart", s.requireAdmin(s.handleTelegramRestart))
	s.mux.HandleFunc("POST /api/telegram/test", s.requireAdmin(s.handleTelegramTest))
}

func (s *Server) requireTelegramMgr(w http.ResponseWriter) bool {
	if s.tgMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "Telegram 通道模块未初始化")
		return false
	}
	return true
}

func (s *Server) handleTelegramStatus(w http.ResponseWriter, _ *http.Request) {
	if !s.requireTelegramMgr(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.tgMgr.Status())
}

func (s *Server) handleTelegramUpdateConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireTelegramMgr(w) {
		return
	}
	var patch telegram.ConfigPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	st, err := s.tgMgr.UpdateConfig(patch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTelegramBind(w http.ResponseWriter, r *http.Request) {
	if !s.requireTelegramMgr(w) {
		return
	}
	var body struct {
		BotToken    string `json:"bot_token"`
		OwnerUserID string `json:"owner_user_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	st, err := s.tgMgr.BindToken(r.Context(), body.BotToken, body.OwnerUserID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTelegramUnbind(w http.ResponseWriter, _ *http.Request) {
	if !s.requireTelegramMgr(w) {
		return
	}
	st, err := s.tgMgr.Unbind()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTelegramRestart(w http.ResponseWriter, _ *http.Request) {
	if !s.requireTelegramMgr(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.tgMgr.Restart())
}

func (s *Server) handleTelegramTest(w http.ResponseWriter, r *http.Request) {
	if !s.requireTelegramMgr(w) {
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if err := s.tgMgr.SendTestMessage(r.Context(), body.Text); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
