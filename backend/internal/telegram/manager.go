package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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
}

func NewManager(cfgStore *config.Store, agyMgr *agy.Manager, sessStore *session.Store) (*Manager, error) {
	paths := cfgStore.Paths()
	m := &Manager{
		cfgStore:        cfgStore,
		agyMgr:          agyMgr,
		sessStore:       sessStore,
		cfgPath:         filepath.Join(paths.DataDir, "telegram.json"),
		statePath:       filepath.Join(paths.DataDir, "telegram-state.json"),
		client:          NewClient(cfgStore),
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
		AllowPrivate:    true,
		AllowGroup:      true,
		RestrictToOwner: false,
		AllowedUsers:    []string{},
		AllowedChats:    []string{},
	}
	raw, err := os.ReadFile(m.cfgPath)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &m.cfg)
	if m.cfg.AllowedUsers == nil {
		m.cfg.AllowedUsers = []string{}
	}
	if m.cfg.AllowedChats == nil {
		m.cfg.AllowedChats = []string{}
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
	}
	raw, err := os.ReadFile(m.statePath)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, &m.state)
	if m.state.Conversations == nil {
		m.state.Conversations = make(map[string]string)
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
	cp.AllowedChats = append([]string{}, m.cfg.AllowedChats...)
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

func (m *Manager) recordLastChat(chatID int64) {
	if chatID == 0 {
		return
	}
	m.mu.Lock()
	if m.state.LastChatID != chatID {
		m.state.LastChatID = chatID
		m.saveStateLocked()
	}
	m.mu.Unlock()
}

func maskToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if len(tok) <= 10 {
		if tok == "" {
			return ""
		}
		return "****"
	}
	return tok[:6] + "****" + tok[len(tok)-4:]
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg
	configured := strings.TrimSpace(cfg.BotToken) != ""
	allowedUsers := append([]string{}, cfg.AllowedUsers...)
	if allowedUsers == nil {
		allowedUsers = []string{}
	}
	allowedChats := append([]string{}, cfg.AllowedChats...)
	if allowedChats == nil {
		allowedChats = []string{}
	}
	logsCopy := append([]string{}, m.logs...)
	canTest := m.connected && (m.state.LastChatID != 0 || strings.TrimSpace(cfg.OwnerUserID) != "")

	return Status{
		Config: PublicBotConfig{
			Configured:      configured,
			Enabled:         cfg.Enabled,
			BotID:           cfg.BotID,
			BotUsername:     cfg.BotUsername,
			TokenMasked:     maskToken(cfg.BotToken),
			OwnerUserID:     cfg.OwnerUserID,
			Workspace:       cfg.Workspace,
			Model:           cfg.Model,
			Effort:          cfg.Effort,
			PermissionMode:  cfg.PermissionMode,
			AllowPrivate:    cfg.AllowPrivate,
			AllowGroup:      cfg.AllowGroup,
			RestrictToOwner: cfg.RestrictToOwner,
			AllowedUsers:    allowedUsers,
			AllowedChats:    allowedChats,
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
}

func (m *Manager) StartBackground() {
	m.mu.Lock()
	shouldRun := m.cfg.Enabled && strings.TrimSpace(m.cfg.BotToken) != ""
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
	m.appendLog("[telegram] 启动 Telegram 长轮询服务...")
	backoff := 2 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		cfg := m.getConfigCopy()
		if !cfg.Enabled || strings.TrimSpace(cfg.BotToken) == "" {
			return
		}

		m.mu.Lock()
		offset := m.state.LastUpdateID
		if offset > 0 {
			offset++
		}
		m.mu.Unlock()

		updates, err := m.client.GetUpdates(ctx, cfg.BotToken, offset)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.mu.Lock()
			m.connected = false
			m.connectionState = "reconnecting"
			m.lastError = err.Error()
			m.mu.Unlock()
			m.appendLog("[telegram] 长轮询异常，%s 后重试: %v", backoff, err)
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
		m.mu.Unlock()

		if !wasConnected {
			m.appendLog("[telegram] Telegram Bot @%s 已上线", cfg.BotUsername)
		}

		for _, upd := range updates {
			if upd.UpdateID > 0 {
				m.mu.Lock()
				if upd.UpdateID > m.state.LastUpdateID {
					m.state.LastUpdateID = upd.UpdateID
					m.saveStateLocked()
				}
				m.mu.Unlock()
			}
			if upd.CallbackQuery != nil {
				go m.bridge.handleCallbackQuery(ctx, upd.CallbackQuery)
			} else if upd.Message != nil {
				go m.bridge.handleMessage(ctx, upd.Message)
			}
		}
	}
}

func (m *Manager) BindToken(ctx context.Context, botToken, ownerUserID string) (Status, error) {
	botToken = strings.TrimSpace(botToken)
	if botToken == "" {
		return m.Status(), errors.New("请填写从 @BotFather 获取的 Bot Token")
	}

	verifyCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	me, err := m.client.GetMe(verifyCtx, botToken)
	if err != nil {
		return m.Status(), fmt.Errorf("校验 Telegram Bot Token 失败（请检查 Token 或网络代理设置）: %w", err)
	}

	nowStr := time.Now().Format(time.RFC3339)
	m.mu.Lock()
	if m.cfg.BotID != 0 && m.cfg.BotID != me.ID {
		m.state.LastUpdateID = 0
		m.state.LastChatID = 0
		m.state.Conversations = make(map[string]string)
		m.saveStateLocked()
	}
	m.cfg.Enabled = true
	m.cfg.BotToken = botToken
	m.cfg.BotID = me.ID
	m.cfg.BotUsername = me.Username
	if strings.TrimSpace(ownerUserID) != "" {
		m.cfg.OwnerUserID = strings.TrimSpace(ownerUserID)
		m.cfg.RestrictToOwner = true
	}
	if m.cfg.CreatedAt == "" {
		m.cfg.CreatedAt = nowStr
	}
	m.cfg.ConnectedAt = nowStr
	err = m.saveConfigLocked()
	m.mu.Unlock()
	if err != nil {
		return m.Status(), err
	}

	m.appendLog("[telegram] 已绑定 Telegram 机器人 @%s (ID=%d)", me.Username, me.ID)
	m.startLoop()
	return m.Status(), nil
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
	if patch.AllowPrivate != nil {
		m.cfg.AllowPrivate = *patch.AllowPrivate
	}
	if patch.AllowGroup != nil {
		m.cfg.AllowGroup = *patch.AllowGroup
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
	if patch.AllowedChats != nil {
		cleaned := make([]string, 0, len(*patch.AllowedChats))
		for _, c := range *patch.AllowedChats {
			if c = strings.TrimSpace(c); c != "" {
				cleaned = append(cleaned, c)
			}
		}
		m.cfg.AllowedChats = cleaned
	}
	err := m.saveConfigLocked()
	configured := strings.TrimSpace(m.cfg.BotToken) != ""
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
	m.stopLoop()

	m.mu.Lock()
	m.cfg.Enabled = false
	m.cfg.BotToken = ""
	m.cfg.BotID = 0
	m.cfg.BotUsername = ""
	m.cfg.OwnerUserID = ""
	m.cfg.RestrictToOwner = false
	m.cfg.AllowedUsers = []string{}
	m.cfg.AllowedChats = []string{}
	m.cfg.ConnectedAt = ""
	m.state.Conversations = make(map[string]string)
	m.state.LastUpdateID = 0
	m.state.LastChatID = 0
	m.connected = false
	m.connectionState = "idle"
	m.lastError = ""
	err := m.saveConfigLocked()
	m.saveStateLocked()
	m.mu.Unlock()

	m.appendLog("[telegram] 已解除 Telegram 机器人绑定")
	return m.Status(), err
}

func (m *Manager) Restart() Status {
	m.mu.Lock()
	canRun := m.cfg.Enabled && strings.TrimSpace(m.cfg.BotToken) != ""
	m.mu.Unlock()
	if canRun {
		m.appendLog("[telegram] 手动重启 Telegram 长轮询服务")
		m.startLoop()
	} else {
		m.stopLoop()
	}
	return m.Status()
}

func (m *Manager) SendTestMessage(ctx context.Context, text string) error {
	cfg := m.getConfigCopy()
	if strings.TrimSpace(cfg.BotToken) == "" {
		return errors.New("尚未绑定 Telegram 机器人")
	}
	m.mu.Lock()
	chatID := m.state.LastChatID
	m.mu.Unlock()
	if chatID == 0 && strings.TrimSpace(cfg.OwnerUserID) != "" {
		if parsed, err := strconv.ParseInt(strings.TrimSpace(cfg.OwnerUserID), 10, 64); err == nil {
			chatID = parsed
		}
	}
	if chatID == 0 {
		return errors.New("暂无可发送的目标会话，请先在 Telegram 中向机器人发送任意一条消息")
	}
	if strings.TrimSpace(text) == "" {
		text = "Antigravity for fnOS Telegram 通道连接测试成功。"
	}
	_, err := m.client.SendMessage(ctx, cfg.BotToken, chatID, 0, text, nil)
	return err
}

func (m *Manager) Close() {
	m.stopLoop()
}
