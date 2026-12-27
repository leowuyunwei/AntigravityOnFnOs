package telegram

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

const (
	maxAttachmentBytes = 20 << 20
	chatTurnTimeout    = 10 * time.Minute
)

var safeFileSegRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type pendingApproval struct {
	SessionID string
	RequestID string
	ChatID    int64
	MessageID int64
	Title     string
	Options   []agy.PermissionOption
	CreatedAt time.Time
}

type activeTurn struct {
	Cancel    context.CancelFunc
	SessionID string
	StartedAt time.Time
}

type bridge struct {
	mgr       *Manager
	mu        sync.Mutex
	turns     map[string]*activeTurn
	approvals map[string]*pendingApproval
}

func newBridge(mgr *Manager) *bridge {
	return &bridge{
		mgr:       mgr,
		turns:     make(map[string]*activeTurn),
		approvals: make(map[string]*pendingApproval),
	}
}

func (b *bridge) uploadsBaseDir() string {
	return filepath.Join(b.mgr.cfgStore.Paths().DataDir, "uploads")
}

func (b *bridge) checkAccess(cfg BotConfig, msg *Message) (bool, string) {
	var userID int64
	if msg.From != nil {
		userID = msg.From.ID
	}
	return b.checkUserAccess(cfg, msg.Chat.Type, msg.Chat.ID, userID)
}

func (b *bridge) checkUserAccess(cfg BotConfig, chatType string, chatIDNum, userIDNum int64) (bool, string) {
	isPrivate := chatType == "private"
	if isPrivate && !cfg.AllowPrivate {
		return false, "当前已关闭私聊接入。"
	}
	if !isPrivate && !cfg.AllowGroup {
		return false, ""
	}
	if !cfg.RestrictToOwner {
		return true, ""
	}
	senderID := ""
	if userIDNum != 0 {
		senderID = strconv.FormatInt(userIDNum, 10)
	}
	chatID := strconv.FormatInt(chatIDNum, 10)

	if cfg.OwnerUserID != "" && senderID == cfg.OwnerUserID {
		return true, ""
	}
	for _, u := range cfg.AllowedUsers {
		if u == senderID {
			return true, ""
		}
	}
	for _, c := range cfg.AllowedChats {
		if c == chatID {
			return true, ""
		}
	}
	if cfg.OwnerUserID == "" && len(cfg.AllowedUsers) == 0 && len(cfg.AllowedChats) == 0 {
		return true, ""
	}
	if isPrivate {
		return false, fmt.Sprintf("当前 Telegram 机器人仅限授权用户使用（你的 User ID: %s）。", senderID)
	}
	return false, ""
}

func (b *bridge) shouldRespondInGroup(cfg BotConfig, msg *Message, rawText string) (bool, string) {
	if msg.Chat.Type == "private" {
		return true, strings.TrimSpace(rawText)
	}
	text := strings.TrimSpace(rawText)
	botTag := ""
	if cfg.BotUsername != "" {
		botTag = "@" + strings.ToLower(cfg.BotUsername)
	}
	if botTag != "" && strings.Contains(strings.ToLower(text), botTag) {
		re := regexp.MustCompile(`(?i)@` + regexp.QuoteMeta(cfg.BotUsername))
		return true, strings.TrimSpace(re.ReplaceAllString(text, ""))
	}
	if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && cfg.BotID != 0 && msg.ReplyToMessage.From.ID == cfg.BotID {
		return true, text
	}
	if strings.HasPrefix(text, "/") && (botTag == "" || strings.Contains(strings.ToLower(text), botTag)) {
		if botTag != "" {
			re := regexp.MustCompile(`(?i)@` + regexp.QuoteMeta(cfg.BotUsername))
			text = strings.TrimSpace(re.ReplaceAllString(text, ""))
		}
		return true, text
	}
	return false, ""
}

func (b *bridge) sendReply(ctx context.Context, cfg BotConfig, chatID, replyTo int64, text string) {
	sendCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := b.mgr.client.SendMessage(sendCtx, cfg.BotToken, chatID, replyTo, text, nil); err != nil {
		b.mgr.appendLog("[telegram] 发送回复失败: %v", err)
	}
}

func (b *bridge) handleCallbackQuery(ctx context.Context, cq *CallbackQuery) {
	cfg := b.mgr.getConfigCopy()
	if !cfg.Enabled || strings.TrimSpace(cfg.BotToken) == "" {
		return
	}
	if cq.Message == nil {
		return
	}

	if allowed, _ := b.checkUserAccess(cfg, cq.Message.Chat.Type, cq.Message.Chat.ID, cq.From.ID); !allowed {
		b.mgr.appendLog("[telegram] 拦截未授权审批回调 (chat=%d user=%d)", cq.Message.Chat.ID, cq.From.ID)
		_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "您无权操作该审批")
		return
	}

	convKey := fmt.Sprintf("tg:%d", cq.Message.Chat.ID)
	b.mu.Lock()
	ap := b.approvals[convKey]
	b.mu.Unlock()

	if ap == nil || (ap.MessageID > 0 && cq.Message.MessageID != ap.MessageID) {
		_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "该审批请求已过期或已处理")
		return
	}

	data := strings.TrimSpace(cq.Data)
	reqID, action, optIdx, ok := parseApprovalCallback(data)
	if !ok {
		_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "无效的审批选项")
		return
	}
	if reqID != "" && reqID != ap.RequestID {
		_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "该审批请求已过期或已处理")
		return
	}

	if action == "reject" {
		b.mu.Lock()
		cur := b.approvals[convKey]
		if cur == nil || cur.RequestID != ap.RequestID {
			b.mu.Unlock()
			_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "该审批请求已过期或已处理")
			return
		}
		delete(b.approvals, convKey)
		b.mu.Unlock()
		if err := b.mgr.agyMgr.ResolvePermission(ap.SessionID, ap.RequestID, agy.PermissionDecision{Cancelled: true}); err != nil {
			_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "审批已过期或已在其他端处理")
			return
		}
		_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "已拒绝")
		_ = b.mgr.client.EditMessageReplyMarkup(ctx, cfg.BotToken, ap.ChatID, ap.MessageID, nil)
		b.sendReply(ctx, cfg, ap.ChatID, ap.MessageID, "已拒绝该操作请求。")
		return
	}

	if action == "opt" && optIdx >= 0 && optIdx < len(ap.Options) {
		chosen := ap.Options[optIdx]
		b.mu.Lock()
		cur := b.approvals[convKey]
		if cur == nil || cur.RequestID != ap.RequestID {
			b.mu.Unlock()
			_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "该审批请求已过期或已处理")
			return
		}
		delete(b.approvals, convKey)
		b.mu.Unlock()
		if err := b.mgr.agyMgr.ResolvePermission(ap.SessionID, ap.RequestID, agy.PermissionDecision{OptionID: chosen.OptionID}); err != nil {
			_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "审批已过期或已在其他端处理")
			return
		}
		_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "已确认："+chosen.Name)
		_ = b.mgr.client.EditMessageReplyMarkup(ctx, cfg.BotToken, ap.ChatID, ap.MessageID, nil)
		return
	}
	_ = b.mgr.client.AnswerCallbackQuery(ctx, cfg.BotToken, cq.ID, "无效的审批选项")
}

func parseApprovalCallback(data string) (reqID, action string, optIdx int, ok bool) {
	if data == "perm:reject" {
		return "", "reject", -1, true
	}
	if strings.HasPrefix(data, "perm:opt:") {
		idx, err := strconv.Atoi(strings.TrimPrefix(data, "perm:opt:"))
		if err != nil {
			return "", "", -1, false
		}
		return "", "opt", idx, true
	}
	if !strings.HasPrefix(data, "perm:") {
		return "", "", -1, false
	}
	rest := strings.TrimPrefix(data, "perm:")
	if strings.HasSuffix(rest, ":reject") {
		return strings.TrimSuffix(rest, ":reject"), "reject", -1, true
	}
	parts := strings.SplitN(rest, ":opt:", 2)
	if len(parts) == 2 && parts[0] != "" {
		idx, err := strconv.Atoi(parts[1])
		if err != nil {
			return "", "", -1, false
		}
		return parts[0], "opt", idx, true
	}
	return "", "", -1, false
}

func (b *bridge) handleMessage(ctx context.Context, msg *Message) {
	cfg := b.mgr.getConfigCopy()
	if !cfg.Enabled || strings.TrimSpace(cfg.BotToken) == "" {
		return
	}
	if msg.From != nil && msg.From.IsBot {
		return
	}

	rawText := msg.Text
	if rawText == "" {
		rawText = msg.Caption
	}

	shouldReply, text := b.shouldRespondInGroup(cfg, msg, rawText)
	if !shouldReply {
		return
	}

	if allowed, reason := b.checkAccess(cfg, msg); !allowed {
		b.mgr.appendLog("[telegram] 拦截未授权消息 (chat=%d): %s", msg.Chat.ID, reason)
		if reason != "" {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, reason)
		}
		return
	}

	b.mgr.recordLastChat(msg.Chat.ID)
	convKey := fmt.Sprintf("tg:%d", msg.Chat.ID)

	if strings.HasPrefix(text, "/") {
		b.handleSlashCommand(ctx, cfg, convKey, msg, text)
		return
	}

	hasMedia := len(msg.Photo) > 0 || msg.Document != nil
	if text == "" && !hasMedia {
		return
	}

	b.mu.Lock()
	if _, busy := b.turns[convKey]; busy {
		b.mu.Unlock()
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "当前会话正在执行任务中，请稍候；如需中止请发送 /stop。")
		return
	}
	turnCtx, cancel := context.WithTimeout(ctx, chatTurnTimeout)
	b.turns[convKey] = &activeTurn{
		Cancel:    cancel,
		StartedAt: time.Now(),
	}
	b.mu.Unlock()

	defer func() {
		cancel()
		b.mu.Lock()
		delete(b.turns, convKey)
		delete(b.approvals, convKey)
		b.mu.Unlock()
	}()

	go func() {
		tCtx, c := context.WithTimeout(turnCtx, 6*time.Second)
		defer c()
		b.mgr.client.SendChatAction(tCtx, cfg.BotToken, msg.Chat.ID, "typing")
	}()

	sess, err := b.getOrCreateSession(convKey, cfg, text, hasMedia)
	if err != nil {
		b.mgr.appendLog("[telegram] 初始化会话失败: %v", err)
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "会话初始化失败："+err.Error())
		return
	}

	b.mu.Lock()
	if t, ok := b.turns[convKey]; ok {
		t.SessionID = sess.ID
	}
	b.mu.Unlock()

	var savedAttachments []session.Attachment
	if hasMedia {
		savedAttachments = b.downloadAttachments(turnCtx, cfg.BotToken, sess.ID, msg)
	}

	// Auto-unarchive and auto-title on first message.
	needUnarchive := sess.Archived
	needTitle := len(sess.Messages) == 0 && (sess.Title == "" || sess.Title == "新对话" || sess.Title == "Telegram 附件对话")
	titleSrc := ""
	if needTitle {
		titleSrc = strings.TrimSpace(text)
		if titleSrc == "" && len(savedAttachments) > 0 {
			titleSrc = "附件: " + savedAttachments[0].Name
		}
		if titleSrc == "" {
			needTitle = false
		} else {
			titleSrc = strings.ReplaceAll(titleSrc, "\n", " ")
			runes := []rune(titleSrc)
			if len(runes) > 28 {
				titleSrc = string(runes[:28]) + "…"
			}
		}
	}
	if needUnarchive || needTitle {
		if updated, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
			if cur.Archived {
				cur.Archived = false
				cur.ArchivedAt = nil
			}
			if needTitle {
				cur.Title = titleSrc
				cur.Channel = "telegram"
			}
		}); err == nil {
			sess = updated
		}
	}

	_, _ = b.mgr.sessStore.AppendMessage(sess.ID, session.Message{
		Role:        "user",
		Content:     text,
		Attachments: savedAttachments,
	})

	effectivePrompt := text
	effectiveExtraDirs := append([]string(nil), sess.ExtraDirs...)
	if len(savedAttachments) > 0 {
		var sb strings.Builder
		if effectivePrompt != "" {
			sb.WriteString(effectivePrompt)
			sb.WriteString("\n\n")
		} else {
			sb.WriteString("请查看并分析以下附件：\n\n")
		}
		sb.WriteString("附带文件（位于本地磁盘，请直接读取）：\n")
		for _, att := range savedAttachments {
			kind := "文件"
			if att.IsImage {
				kind = "图片"
			}
			sb.WriteString(fmt.Sprintf("- [%s] %s (%s)\n", kind, att.Name, att.Path))
		}
		effectivePrompt = sb.String()

		uploadDir := filepath.Join(b.uploadsBaseDir(), sess.ID)
		hasDir := false
		for _, d := range effectiveExtraDirs {
			if d == uploadDir {
				hasDir = true
				break
			}
		}
		if !hasDir {
			effectiveExtraDirs = append(effectiveExtraDirs, uploadDir)
		}
	}

	result, runErr := b.mgr.agyMgr.RunChat(turnCtx, agy.ChatRequest{
		SessionID:      sess.ID,
		Prompt:         effectivePrompt,
		ConversationID: sess.ConversationID,
		Workspace:      sess.Workspace,
		ExtraDirs:      effectiveExtraDirs,
		Model:          sess.Model,
		Effort:         sess.Effort,
		PermissionMode: sess.PermissionMode,
	}, func(ev agy.ChatEvent) {
		switch ev.Type {
		case "permission_request":
			if ev.PermissionRequest != nil {
				b.handlePermissionPrompt(turnCtx, cfg, convKey, msg.Chat.ID, msg.MessageID, ev.PermissionRequest)
			}
		case "permission_resolved":
			b.mu.Lock()
			ap := b.approvals[convKey]
			delete(b.approvals, convKey)
			b.mu.Unlock()
			if ap != nil && ap.MessageID > 0 {
				go func() {
					c, cancelEdit := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancelEdit()
					_ = b.mgr.client.EditMessageReplyMarkup(c, cfg.BotToken, ap.ChatID, ap.MessageID, nil)
				}()
			}
		}
	})

	if result != nil {
		if result.ConversationID != "" && result.ConversationID != sess.ConversationID {
			_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
				cur.ConversationID = result.ConversationID
			})
		}
		if result.Message.Content != "" || result.Message.Thinking != "" || len(result.Message.ToolCalls) > 0 || result.Message.Error != "" {
			_, _ = b.mgr.sessStore.AppendMessage(sess.ID, result.Message)
		}
	}

	if runErr != nil {
		if turnCtx.Err() == context.Canceled {
			b.sendReply(context.Background(), cfg, msg.Chat.ID, msg.MessageID, "已停止当前任务。")
			return
		}
		errMsg := runErr.Error()
		if result != nil && result.Message.Error != "" {
			errMsg = result.Message.Error
		}
		b.sendReply(context.Background(), cfg, msg.Chat.ID, msg.MessageID, "执行出错："+errMsg)
		return
	}

	reply := ""
	if result != nil {
		reply = strings.TrimSpace(result.Message.Content)
		if reply == "" && result.Message.Error != "" {
			reply = "执行出错：" + result.Message.Error
		}
	}
	if reply == "" {
		reply = "任务已完成（无文本输出）。"
	}

	b.sendReply(context.Background(), cfg, msg.Chat.ID, msg.MessageID, reply)
}

func (b *bridge) handlePermissionPrompt(
	ctx context.Context,
	cfg BotConfig,
	convKey string,
	chatID, replyTo int64,
	req *agy.PermissionRequest,
) {
	var rows [][]InlineKeyboardButton
	for i, opt := range req.Options {
		label := opt.Name
		if label == "" {
			label = opt.OptionID
		}
		rows = append(rows, []InlineKeyboardButton{
			{Text: label, CallbackData: fmt.Sprintf("perm:%s:opt:%d", req.RequestID, i)},
		})
	}
	rows = append(rows, []InlineKeyboardButton{
		{Text: "拒绝 / 取消", CallbackData: fmt.Sprintf("perm:%s:reject", req.RequestID)},
	})

	var sb strings.Builder
	sb.WriteString("🔐 请求操作权限确认\n")
	if req.Title != "" {
		sb.WriteString("操作：")
		sb.WriteString(req.Title)
	}
	if req.Reason != "" {
		sb.WriteString("\n拦截原因：")
		sb.WriteString(req.Reason)
	}
	if req.Input != "" {
		inputPreview := req.Input
		if len([]rune(inputPreview)) > 300 {
			inputPreview = string([]rune(inputPreview)[:300]) + "…"
		}
		sb.WriteString("\n\n参数：\n")
		sb.WriteString(inputPreview)
	}

	// Pre-register before sending to avoid racing with fast button clicks.
	b.mu.Lock()
	b.approvals[convKey] = &pendingApproval{
		SessionID: req.SessionID,
		RequestID: req.RequestID,
		ChatID:    chatID,
		Title:     req.Title,
		Options:   append([]agy.PermissionOption(nil), req.Options...),
		CreatedAt: time.Now(),
	}
	b.mu.Unlock()

	sent, err := b.mgr.client.SendMessage(ctx, cfg.BotToken, chatID, replyTo, sb.String(), &InlineKeyboardMarkup{
		InlineKeyboard: rows,
	})
	if err != nil {
		b.mgr.appendLog("[telegram] 发送权限审批卡片失败: %v", err)
		b.mu.Lock()
		if cur, ok := b.approvals[convKey]; ok && cur != nil && cur.RequestID == req.RequestID {
			delete(b.approvals, convKey)
		}
		b.mu.Unlock()
		_ = b.mgr.agyMgr.ResolvePermission(req.SessionID, req.RequestID, agy.PermissionDecision{Cancelled: true})
		return
	}
	if sent != nil {
		b.mu.Lock()
		if cur, ok := b.approvals[convKey]; ok && cur != nil && cur.RequestID == req.RequestID {
			cur.MessageID = sent.MessageID
		}
		b.mu.Unlock()
	}
}

func (b *bridge) handleSlashCommand(ctx context.Context, cfg BotConfig, convKey string, msg *Message, text string) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return
	}
	cmd := strings.ToLower(fields[0])
	if idx := strings.IndexByte(cmd, '@'); idx > 0 {
		cmd = cmd[:idx]
	}
	arg := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))

	switch cmd {
	case "/start", "/help":
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, strings.Join([]string{
			"Antigravity for fnOS Telegram 通道可用命令：",
			"/new - 开启新对话",
			"/status - 查看当前会话配置",
			"/usage - 查看模型配额剩余情况",
			"/model [序号|模型名|default] - 查看或切换模型",
			"/effort <default|low|medium|high|xhigh|max> - 调整思考强度",
			"/mode <default|accept-edits|auto-safe|plan|bypass> - 切换权限模式",
			"/workspace <路径> - 切换工作区目录",
			"/stop - 中止当前执行中的任务",
		}, "\n"))
	case "/usage":
		rep := b.mgr.agyMgr.GetUsage(ctx, false)
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, agy.FormatUsageText(rep))
	case "/stop":
		b.mu.Lock()
		t := b.turns[convKey]
		b.mu.Unlock()
		if t != nil {
			t.Cancel()
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "正在中止当前任务...")
		} else {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "当前没有运行中的任务。")
		}
	case "/new":
		b.mu.Lock()
		_, busy := b.turns[convKey]
		b.mu.Unlock()
		if busy {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "当前会话正在执行任务，请先发送 /stop 停止后再开启新会话。")
			return
		}
		if oldSid := b.mgr.getConversationSession(convKey); oldSid != "" {
			b.mgr.agyMgr.CloseSession(oldSid)
		}
		b.mgr.setConversationSession(convKey, "")
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "已重置会话，下一条消息将开启新对话。")
	case "/status":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "读取状态失败："+err.Error())
			return
		}
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, fmt.Sprintf(
			"当前 Telegram 会话状态：\n工作区：%s\n模型：%s\n思考强度：%s\n权限模式：%s",
			sess.Workspace,
			nonEmpty(sess.Model, "默认"),
			nonEmpty(sess.Effort, "默认"),
			nonEmpty(sess.PermissionMode, "default"),
		))
	case "/model", "/models":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "更新失败："+err.Error())
			return
		}
		if arg == "" || cmd == "/models" {
			models, listErr := b.mgr.agyMgr.ListModels(ctx)
			var lines []string
			lines = append(lines, "当前模型："+nonEmpty(sess.Model, "默认"))
			if listErr == nil && len(models) > 0 {
				lines = append(lines, "", "可用模型：")
				for i, m := range models {
					lines = append(lines, fmt.Sprintf("%d. %s", i+1, m.ID))
				}
				lines = append(lines, "", "切换用法：/model <序号或模型ID> 或 /model default")
			} else {
				lines = append(lines, "切换用法：/model <模型ID> 或 /model default")
			}
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, strings.Join(lines, "\n"))
			return
		}
		newModel := arg
		if strings.EqualFold(newModel, "default") || newModel == "--default" {
			newModel = ""
		} else if idx, convErr := strconv.Atoi(newModel); convErr == nil && idx >= 1 {
			if models, listErr := b.mgr.agyMgr.ListModels(ctx); listErr == nil && idx <= len(models) {
				newModel = models[idx-1].ID
			}
		}
		_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) { cur.Model = newModel })
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "模型已切换为："+nonEmpty(newModel, "默认"))
	case "/effort":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "更新失败："+err.Error())
			return
		}
		if arg == "" {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "当前思考强度："+nonEmpty(sess.Effort, "默认")+"\n可选值：default | low | medium | high | xhigh | max")
			return
		}
		effort, ok := agy.NormalizeEffort(arg)
		if !ok {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "无效的思考强度，可选：default | low | medium | high | xhigh | max")
			return
		}
		_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) { cur.Effort = effort })
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "思考强度已切换为："+nonEmpty(effort, "默认"))
	case "/mode":
		if arg == "" {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "用法：/mode default | accept-edits | auto-safe | plan | bypass")
			return
		}
		mode := strings.ToLower(strings.TrimSpace(arg))
		switch mode {
		case "default", "accept-edits", "auto-safe", "plan":
		case "bypass":
			if !b.mgr.cfgStore.Get().AllowDangerousSkip {
				b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "当前未开启「允许跳过权限确认」，请在飞牛 NAS 设置中心开启。")
				return
			}
		default:
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "无效的权限模式，可选：default | accept-edits | auto-safe | plan | bypass")
			return
		}
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "更新失败："+err.Error())
			return
		}
		_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) { cur.PermissionMode = mode })
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "权限模式已切换为："+mode)
	case "/workspace":
		if arg == "" {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "用法：/workspace /vol1/your-dir")
			return
		}
		target := filepath.Clean(arg)
		st, statErr := os.Stat(target)
		if statErr != nil || !st.IsDir() {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "目录不存在或无权限访问："+target)
			return
		}
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "更新失败："+err.Error())
			return
		}
		_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) { cur.Workspace = target })
		b.mgr.agyMgr.CloseSession(sess.ID)
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "工作区已切换为："+target)
	default:
		b.sendReply(ctx, cfg, msg.Chat.ID, msg.MessageID, "未知命令："+cmd+"，发送 /help 查看可用命令。")
	}
}

func (b *bridge) getOrCreateSession(convKey string, cfg BotConfig, firstPrompt string, hasAtt bool) (*session.Session, error) {
	if sid := b.mgr.getConversationSession(convKey); sid != "" {
		if existing, err := b.mgr.sessStore.Get(sid); err == nil && existing != nil {
			return existing, nil
		}
	}
	appCfg := b.mgr.cfgStore.Get()
	ws := nonEmpty(cfg.Workspace, appCfg.DefaultWorkspace)
	if ws == "" {
		ws = "/vol1"
	}
	model := nonEmpty(cfg.Model, appCfg.DefaultModel)
	effort := nonEmpty(cfg.Effort, appCfg.DefaultEffort)
	perm := nonEmpty(cfg.PermissionMode, appCfg.DefaultPermissionMode)
	if perm == "" {
		perm = "default"
	}

	title := "新对话"
	if p := strings.TrimSpace(firstPrompt); p != "" {
		runes := []rune(p)
		if len(runes) > 24 {
			runes = append(runes[:24], '…')
		}
		title = string(runes)
	} else if hasAtt {
		title = "Telegram 附件对话"
	}

	sess, err := b.mgr.sessStore.Create(title, ws, nil, model, effort, perm)
	if err != nil {
		return nil, err
	}
	if updated, uErr := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
		cur.Channel = "telegram"
	}); uErr == nil {
		sess = updated
	}
	b.mgr.setConversationSession(convKey, sess.ID)
	return sess, nil
}

func (b *bridge) downloadAttachments(ctx context.Context, token, sessionID string, msg *Message) []session.Attachment {
	dir := filepath.Join(b.uploadsBaseDir(), sessionID)
	_ = os.MkdirAll(dir, 0o750)
	var out []session.Attachment

	if len(msg.Photo) > 0 {
		best := msg.Photo[len(msg.Photo)-1]
		data, remotePath, err := b.mgr.client.DownloadFile(ctx, token, best.FileID, maxAttachmentBytes)
		if err != nil {
			b.mgr.appendLog("[telegram] 下载图片失败: %v", err)
		} else {
			ext := filepath.Ext(remotePath)
			if ext == "" {
				ext = ".jpg"
			}
			id := "tgatt-" + randomHex(6)
			name := "telegram-photo" + ext
			fullPath := filepath.Join(dir, id+"_"+name)
			if err := os.WriteFile(fullPath, data, 0o640); err == nil {
				out = append(out, session.Attachment{
					ID:       id,
					Name:     name,
					Path:     fullPath,
					URL:      fmt.Sprintf("/api/uploads/%s/%s", sessionID, filepath.Base(fullPath)),
					MimeType: "image/jpeg",
					Size:     int64(len(data)),
					IsImage:  true,
				})
			}
		}
	}

	if msg.Document != nil {
		data, remotePath, err := b.mgr.client.DownloadFile(ctx, token, msg.Document.FileID, maxAttachmentBytes)
		if err != nil {
			b.mgr.appendLog("[telegram] 下载文件失败: %v", err)
		} else {
			name := strings.TrimSpace(msg.Document.FileName)
			if name == "" {
				name = filepath.Base(remotePath)
			}
			if name == "" || name == "." {
				name = "telegram-file"
			}
			id := "tgatt-" + randomHex(6)
			safeName := sanitizeAttachmentName(name, 58)
			fullPath := filepath.Join(dir, id+"_"+safeName)
			if err := os.WriteFile(fullPath, data, 0o640); err == nil {
				mimeType := msg.Document.MimeType
				if mimeType == "" {
					mimeType = "application/octet-stream"
				}
				lowerMime := strings.ToLower(mimeType)
				ext := strings.ToLower(filepath.Ext(name))
				isImage := strings.HasPrefix(lowerMime, "image/") && !strings.Contains(lowerMime, "svg") && ext != ".svg"
				out = append(out, session.Attachment{
					ID:       id,
					Name:     name,
					Path:     fullPath,
					URL:      fmt.Sprintf("/api/uploads/%s/%s", sessionID, filepath.Base(fullPath)),
					MimeType: mimeType,
					Size:     int64(len(data)),
					IsImage:  isImage,
				})
			}
		}
	}

	return out
}

func sanitizeAttachmentName(s string, maxLen int) string {
	s = strings.TrimSpace(filepath.Base(s))
	s = safeFileSegRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "._")
	if s == "" {
		return "file"
	}
	if maxLen > 0 && len(s) > maxLen {
		ext := filepath.Ext(s)
		if len(ext) > 0 && len(ext) <= 16 && len(ext) < maxLen {
			s = s[:maxLen-len(ext)] + ext
		} else {
			s = s[:maxLen]
		}
		s = strings.Trim(s, "._")
		if s == "" {
			return "file"
		}
	}
	return s
}

func nonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return strings.TrimSpace(b)
}
