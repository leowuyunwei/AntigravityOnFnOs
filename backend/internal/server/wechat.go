package server

import (
	"encoding/json"
	"net/http"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/wechat"
)

func (s *Server) registerWeChatRoutes() {
	s.mux.HandleFunc("GET /api/wechat/status", s.requireAdmin(s.handleWeChatStatus))
	s.mux.HandleFunc("PUT /api/wechat/config", s.requireAdmin(s.handleWeChatUpdateConfig))
	s.mux.HandleFunc("POST /api/wechat/unbind", s.requireAdmin(s.handleWeChatUnbind))
	s.mux.HandleFunc("POST /api/wechat/restart", s.requireAdmin(s.handleWeChatRestart))
	s.mux.HandleFunc("POST /api/wechat/test", s.requireAdmin(s.handleWeChatTest))
	s.mux.HandleFunc("POST /api/wechat/qr/start", s.requireAdmin(s.handleWeChatQRStart))
	s.mux.HandleFunc("GET /api/wechat/qr/status", s.requireAdmin(s.handleWeChatQRStatus))
	s.mux.HandleFunc("POST /api/wechat/qr/cancel", s.requireAdmin(s.handleWeChatQRCancel))
}

func (s *Server) requireWeChatMgr(w http.ResponseWriter) bool {
	if s.wechatMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "微信通道模块未初始化")
		return false
	}
	return true
}

func (s *Server) handleWeChatStatus(w http.ResponseWriter, _ *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.wechatMgr.Status())
}

func (s *Server) handleWeChatUpdateConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	var patch wechat.ConfigPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	st, err := s.wechatMgr.UpdateConfig(patch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleWeChatUnbind(w http.ResponseWriter, _ *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	st, err := s.wechatMgr.Unbind()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleWeChatRestart(w http.ResponseWriter, _ *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.wechatMgr.Restart())
}

func (s *Server) handleWeChatTest(w http.ResponseWriter, r *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if err := s.wechatMgr.SendTestMessage(r.Context(), body.Text); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWeChatQRStart(w http.ResponseWriter, _ *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	attempt, err := s.wechatMgr.StartQRProvisioning()
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, attempt)
}

func (s *Server) handleWeChatQRStatus(w http.ResponseWriter, _ *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.wechatMgr.GetQRProvisioning())
}

func (s *Server) handleWeChatQRCancel(w http.ResponseWriter, _ *http.Request) {
	if !s.requireWeChatMgr(w) {
		return
	}
	s.wechatMgr.CancelQRProvisioning()
	writeJSON(w, http.StatusOK, s.wechatMgr.GetQRProvisioning())
}
