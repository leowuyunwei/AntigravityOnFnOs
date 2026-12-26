package wechat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

const maxLogLines = 200

type Manager struct {
	cfgStore  *config.Store
	agyMgr    *agy.Manager
	sessStore *session.Store
	cfgPath   string
	statePath string
	client    *Client
	bridge    *bridge

	ctrlMu          sync.Mutex
	mu              sync.Mutex
	cfg             BotConfig
	state           BotState
	connectionState string
	connected       bool
	lastConnectedAt string
	lastError       string
	logs            []string

	runCancel context.CancelFunc
	runDone   chan struct{}

	qrMu     sync.Mutex
	qrStatus *QRAttemptStatus
	qrCancel context.CancelFunc
}

func NewManager(cfgStore *config.Store, agyMgr *agy.Manager, sessStore *session.Store) (*Manager, error) {
	paths := cfgStore.Paths()
	m := &Manager{
		cfgStore:        cfgStore,
		agyMgr:          agyMgr,
		sessStore:       sessStore,
		cfgPath:         filepath.Join(paths.DataDir, "wechat.json"),
		statePath:       filepath.Join(paths.DataDir, "wechat-state.json"),
		client:          NewClient(),
		connectionState: "idle",
		logs:            []string{},
	}
	m.bridge = newBridge(m)
	m.loadConfig()
	m.loadState()
	return m, nil
}

func (m *Manager) loadConfig() {
	m.cfg = BotConfig{
		BaseURL:         DefaultQRBaseURL,
		RestrictToOwner: true,
		AllowedUsers:    []string{},
	}
	raw, err := os.ReadFile(m.cfgPath)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &m.cfg)
	if strings.TrimSpace(m.cfg.BaseURL) == "" {
		m.cfg.BaseURL = DefaultQRBaseURL
	}
	if m.cfg.AllowedUsers == nil {
		m.cfg.AllowedUsers = []string{}
	}
}

func (m *Manager) saveConfigLocked() error {
	raw, err := json.MarshalIndent(m.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.cfgPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.cfgPath)
}

func (m *Manager) loadState() {
	m.state = BotState{
		Conversations: make(map[string]string),
		ContextTokens: make(map[string]string),
	}
	raw, err := os.ReadFile(m.statePath)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &m.state)
	if m.state.Conversations == nil {
		m.state.Conversations = make(map[string]string)
	}
	if m.state.ContextTokens == nil {
		m.state.ContextTokens = make(map[string]string)
	}
}

func (m *Manager) saveStateLocked() {
	raw, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return
	}
	tmp := m.statePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err == nil {
		_ = os.Rename(tmp, m.statePath)
	}
}

func (m *Manager) appendLog(format string, args ...any) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), fmt.Sprintf(format, args...))
	m.mu.Lock()
	m.logs = append(m.logs, line)
	if len(m.logs) > maxLogLines {
		m.logs = m.logs[len(m.logs)-maxLogLines:]
	}
	m.mu.Unlock()
}

func (m *Manager) getConfigCopy() BotConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := m.cfg
	cp.AllowedUsers = append([]string{}, m.cfg.AllowedUsers...)
	return cp
}

func (m *Manager) getConversationSession(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Conversations[key]
}

func (m *Manager) setConversationSession(key, sessionID string) {
	m.mu.Lock()
	m.state.Conversations[key] = sessionID
	m.saveStateLocked()
	m.mu.Unlock()
}

func (m *Manager) recordUserContext(userID, contextToken string) {
	m.mu.Lock()
	if userID != "" {
		m.state.LastUserID = userID
		if contextToken != "" {
			m.state.ContextTokens[userID] = contextToken
		}
		m.saveStateLocked()
	}
	m.mu.Unlock()
}

func (m *Manager) getUserContextToken(userID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.ContextTokens[userID]
}

func maskAccountID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) <= 6 {
		return id
	}
	return id[:3] + "****" + id[len(id)-3:]
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	cfg := m.cfg
	configured := strings.TrimSpace(cfg.BotToken) != "" && strings.TrimSpace(cfg.AccountID) != ""
	allowed := append([]string{}, cfg.AllowedUsers...)
	if allowed == nil {
		allowed = []string{}
	}
	logsCopy := append([]string{}, m.logs...)
	canTest := m.connected && (strings.TrimSpace(m.state.LastUserID) != "" || strings.TrimSpace(cfg.OwnerUserID) != "")
	st := Status{
		Config: PublicBotConfig{
			Configured:      configured,
			Enabled:         cfg.Enabled,
			AccountID:       cfg.AccountID,
			AccountIDMasked: maskAccountID(cfg.AccountID),
			BaseURL:         cfg.BaseURL,
			OwnerUserID:     cfg.OwnerUserID,
			Workspace:       cfg.Workspace,
			Model:           cfg.Model,
			Effort:          cfg.Effort,
			PermissionMode:  cfg.PermissionMode,
			RestrictToOwner: cfg.RestrictToOwner,
			AllowedUsers:    allowed,
			CreatedAt:       cfg.CreatedAt,
			ConnectedAt:     cfg.ConnectedAt,
		},
		ConnectionState: m.connectionState,
		Connected:       m.connected,
		LastConnectedAt: m.lastConnectedAt,
		LastError:       m.lastError,
		CanSendTest:     canTest,
		Logs:            logsCopy,
	}
	m.mu.Unlock()

	st.QR = m.GetQRProvisioning()
	return st
}

func (m *Manager) StartBackground() {
	m.mu.Lock()
	shouldRun := m.cfg.Enabled && strings.TrimSpace(m.cfg.BotToken) != "" && strings.TrimSpace(m.cfg.AccountID) != ""
	m.mu.Unlock()
	if shouldRun {
		m.startLoop()
	}
}

func (m *Manager) startLoop() {
	m.ctrlMu.Lock()
	defer m.ctrlMu.Unlock()
	m.startLoopLocked()
}

func (m *Manager) startLoopLocked() {
	m.stopLoopLocked()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.mu.Lock()
	m.runCancel = cancel
	m.runDone = done
	m.connectionState = "connecting"
	m.lastError = ""
	m.mu.Unlock()

	go func() {
		defer close(done)
		m.runLoop(ctx)
	}()
}

func (m *Manager) stopLoop() {
	m.ctrlMu.Lock()
	defer m.ctrlMu.Unlock()
	m.stopLoopLocked()
}

func (m *Manager) stopLoopLocked() {
	m.mu.Lock()
	cancel := m.runCancel
	done := m.runDone
	m.runCancel = nil
	m.runDone = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}

	m.mu.Lock()
	m.connected = false
	if m.connectionState != "error" {
		m.connectionState = "idle"
	}
	m.mu.Unlock()
}

func (m *Manager) runLoop(ctx context.Context) {
	m.appendLog("[wechat] 启动微信长轮询服务...")
	backoff := 2 * time.Second
	seen := make(map[string]time.Time)

	for {
		if ctx.Err() != nil {
			return
		}
		cfg := m.getConfigCopy()
		if !cfg.Enabled || strings.TrimSpace(cfg.BotToken) == "" {
			return
		}

		m.mu.Lock()
		buf := m.state.GetUpdatesBuf
		m.mu.Unlock()

		pollCtx, cancel := context.WithTimeout(ctx, defaultLongPollTime)
		res, err := m.client.GetUpdates(pollCtx, cfg.BaseURL, cfg.BotToken, buf)
		cancel()

		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.mu.Lock()
			m.connected = false
			m.connectionState = "reconnecting"
			m.lastError = err.Error()
			m.mu.Unlock()
			m.appendLog("[wechat] 长轮询异常，%s 后重试: %v", backoff, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}

		backoff = 2 * time.Second
		m.mu.Lock()
		wasConnected := m.connected
		m.connected = true
		m.connectionState = "connected"
		m.lastError = ""
		if !wasConnected {
			m.lastConnectedAt = time.Now().Format(time.RFC3339)
		}
		if res.NextBuf != "" && res.NextBuf != m.state.GetUpdatesBuf {
			m.state.GetUpdatesBuf = res.NextBuf
			m.saveStateLocked()
		}
		m.mu.Unlock()

		if !wasConnected {
			m.appendLog("[wechat] 微信 iLink 长轮询已就绪 (account=%s)", maskAccountID(cfg.AccountID))
		}

		now := time.Now()
		for k, ts := range seen {
			if now.Sub(ts) > 10*time.Minute {
				delete(seen, k)
			}
		}

		for _, msg := range res.Messages {
			if msg.MessageID != "" {
				if _, dup := seen[msg.MessageID]; dup {
					continue
				}
				seen[msg.MessageID] = now
			}
			go m.bridge.handleInbound(ctx, msg)
		}
	}
}

func (m *Manager) UpdateConfig(patch ConfigPatch) (Status, error) {
	m.mu.Lock()
	prevEnabled := m.cfg.Enabled
	if patch.Enabled != nil {
		m.cfg.Enabled = *patch.Enabled
	}
	if patch.OwnerUserID != nil {
		m.cfg.OwnerUserID = strings.TrimSpace(*patch.OwnerUserID)
	}
	if patch.Workspace != nil {
		m.cfg.Workspace = strings.TrimSpace(*patch.Workspace)
	}
	if patch.Model != nil {
		m.cfg.Model = strings.TrimSpace(*patch.Model)
	}
	if patch.Effort != nil {
		m.cfg.Effort = strings.TrimSpace(*patch.Effort)
	}
	if patch.PermissionMode != nil {
		m.cfg.PermissionMode = strings.TrimSpace(*patch.PermissionMode)
	}
	if patch.RestrictToOwner != nil {
		m.cfg.RestrictToOwner = *patch.RestrictToOwner
	}
	if patch.AllowedUsers != nil {
		cleaned := make([]string, 0, len(*patch.AllowedUsers))
		for _, u := range *patch.AllowedUsers {
			if u = strings.TrimSpace(u); u != "" {
				cleaned = append(cleaned, u)
			}
		}
		m.cfg.AllowedUsers = cleaned
	}
	err := m.saveConfigLocked()
	configured := strings.TrimSpace(m.cfg.BotToken) != "" && strings.TrimSpace(m.cfg.AccountID) != ""
	nowEnabled := m.cfg.Enabled
	m.mu.Unlock()
	if err != nil {
		return m.Status(), err
	}

	if configured && nowEnabled && !prevEnabled {
		m.startLoop()
	} else if !nowEnabled && prevEnabled {
		m.stopLoop()
	}
	return m.Status(), nil
}

func (m *Manager) Unbind() (Status, error) {
	m.CancelQRProvisioning()
	m.stopLoop()

	m.mu.Lock()
	m.cfg.Enabled = false
	m.cfg.BotToken = ""
	m.cfg.AccountID = ""
	m.cfg.BaseURL = DefaultQRBaseURL
	m.cfg.OwnerUserID = ""
	m.cfg.RestrictToOwner = true
	m.cfg.AllowedUsers = []string{}
	m.cfg.ConnectedAt = ""
	m.state.Conversations = make(map[string]string)
	m.state.GetUpdatesBuf = ""
	m.state.LastUserID = ""
	m.state.ContextTokens = make(map[string]string)
	m.connected = false
	m.connectionState = "idle"
	m.lastError = ""
	err := m.saveConfigLocked()
	m.saveStateLocked()
	m.mu.Unlock()

	m.appendLog("[wechat] 已解除微信机器人绑定")
	return m.Status(), err
}

func (m *Manager) Restart() Status {
	m.mu.Lock()
	canRun := m.cfg.Enabled && strings.TrimSpace(m.cfg.BotToken) != "" && strings.TrimSpace(m.cfg.AccountID) != ""
	m.mu.Unlock()
	if canRun {
		m.appendLog("[wechat] 手动重启微信长轮询服务")
		m.startLoop()
	} else {
		m.stopLoop()
	}
	return m.Status()
}

func (m *Manager) SendTestMessage(ctx context.Context, text string) error {
	cfg := m.getConfigCopy()
	if strings.TrimSpace(cfg.BotToken) == "" {
		return errors.New("尚未绑定微信机器人")
	}
	m.mu.Lock()
	target := strings.TrimSpace(m.state.LastUserID)
	if target == "" {
		target = strings.TrimSpace(cfg.OwnerUserID)
	}
	ctxTok := m.state.ContextTokens[target]
	m.mu.Unlock()
	if target == "" {
		return errors.New("暂无可发送的目标微信用户，请先在微信中向机器人发送任意一条消息")
	}
	if strings.TrimSpace(text) == "" {
		text = "Antigravity for fnOS 微信通道连接测试成功。"
	}
	return m.client.SendText(ctx, cfg.BaseURL, cfg.BotToken, target, ctxTok, text)
}

func (m *Manager) StartQRProvisioning() (*QRAttemptStatus, error) {
	m.CancelQRProvisioning()

	startCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	qrResp, err := m.client.BeginLogin(startCtx)
	if err != nil {
		m.appendLog("[qr] 申请微信二维码失败: %v", err)
		return nil, err
	}

	attemptID := randomHex(8)
	status := &QRAttemptStatus{
		AttemptID:       attemptID,
		Status:          "pending",
		VerificationURL: strings.TrimSpace(qrResp.QRCodeImgContent),
		PollIntervalMs:  2000,
	}

	pollCtx, pollCancel := context.WithCancel(context.Background())
	m.qrMu.Lock()
	m.qrStatus = status
	m.qrCancel = pollCancel
	m.qrMu.Unlock()

	m.appendLog("[qr] 已生成微信扫码登录二维码，等待手机微信扫描...")

	go m.pollQRFlow(pollCtx, attemptID, qrResp.QRCode)
	return m.GetQRProvisioning(), nil
}

func (m *Manager) pollQRFlow(ctx context.Context, attemptID, qrcode string) {
	currentBase := DefaultQRBaseURL
	deadline := time.Now().Add(5 * time.Minute)

	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		reqCtx, cancel := context.WithTimeout(ctx, defaultLongPollTime)
		resp, err := m.client.PollLogin(reqCtx, currentBase, qrcode)
		cancel()

		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				continue
			}
			m.setQRState(attemptID, "failed", err.Error())
			m.appendLog("[qr] 轮询微信扫码状态失败: %v", err)
			return
		}

		switch resp.Status {
		case "wait":
			// keep waiting
		case "scaned":
			m.setQRState(attemptID, "scanned", "")
			m.appendLog("[qr] 已扫码，请在手机微信上点击确认授权...")
		case "scaned_but_redirect":
			if next := strings.TrimSpace(resp.RedirectBaseURL); next != "" {
				currentBase = next
			} else if next := strings.TrimSpace(resp.BaseURL); next != "" {
				currentBase = next
			}
			m.setQRState(attemptID, "scanned", "")
		case "expired":
			m.setQRState(attemptID, "expired", "二维码已过期，请重新点击扫码接入")
			m.appendLog("[qr] 微信登录二维码已过期")
			return
		case "confirmed":
			token := strings.TrimSpace(resp.BotToken)
			accountID := strings.TrimSpace(resp.ILinkBotID)
			ownerID := strings.TrimSpace(resp.ILinkUserID)
			if token == "" || accountID == "" {
				m.setQRState(attemptID, "failed", "微信授权成功但返回凭据不完整")
				return
			}
			apiBase := strings.TrimSpace(resp.BaseURL)
			if apiBase == "" {
				apiBase = currentBase
			}
			if norm, err := normalizeBaseURL(apiBase); err == nil {
				apiBase = norm
			} else {
				apiBase = DefaultQRBaseURL
			}

			m.setQRState(attemptID, "connecting", "")
			nowStr := time.Now().Format(time.RFC3339)

			m.mu.Lock()
			m.cfg.Enabled = true
			m.cfg.BotToken = token
			m.cfg.AccountID = accountID
			m.cfg.BaseURL = apiBase
			if ownerID != "" {
				m.cfg.OwnerUserID = ownerID
			}
			if m.cfg.CreatedAt == "" {
				m.cfg.CreatedAt = nowStr
			}
			m.cfg.ConnectedAt = nowStr
			m.state.GetUpdatesBuf = ""
			_ = m.saveConfigLocked()
			m.saveStateLocked()
			m.mu.Unlock()

			m.appendLog("[qr] 微信扫码授权成功 (account=%s)，正在启动长轮询...", maskAccountID(accountID))
			m.startLoop()
			m.setQRState(attemptID, "connected", "")
			return
		default:
			if resp.Status != "" {
				m.appendLog("[qr] 收到未知扫码状态: %s", resp.Status)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}

	m.setQRState(attemptID, "expired", "扫码超时，请重试")
}

func (m *Manager) setQRState(attemptID, status, errMsg string) {
	m.qrMu.Lock()
	defer m.qrMu.Unlock()
	if m.qrStatus == nil || m.qrStatus.AttemptID != attemptID {
		return
	}
	m.qrStatus.Status = status
	m.qrStatus.Error = errMsg
}

func (m *Manager) GetQRProvisioning() *QRAttemptStatus {
	m.qrMu.Lock()
	defer m.qrMu.Unlock()
	if m.qrStatus == nil {
		return nil
	}
	cp := *m.qrStatus
	return &cp
}

func (m *Manager) CancelQRProvisioning() {
	m.qrMu.Lock()
	cancel := m.qrCancel
	m.qrCancel = nil
	if m.qrStatus != nil && (m.qrStatus.Status == "pending" || m.qrStatus.Status == "scanned" || m.qrStatus.Status == "starting") {
		m.qrStatus.Status = "cancelled"
	}
	m.qrMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Manager) Close() {
	m.CancelQRProvisioning()
	m.stopLoop()
}
