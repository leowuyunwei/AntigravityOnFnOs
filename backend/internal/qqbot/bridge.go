package qqbot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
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
	maxAttachmentBytes = 20 << 20 // 20 MB
	chatTurnTimeout    = 10 * time.Minute
)

var (
	mentionTagRe  = regexp.MustCompile(`<@!?\d+>`)
	safeFileSegRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
)

type pendingApproval struct {
	SessionID       string
	RequestID       string
	Title           string
	PromptMessageID string
	Options         []agy.PermissionOption
	CreatedAt       time.Time
}

type activeTurn struct {
	Cancel    context.CancelFunc
	SessionID string
	StartedAt time.Time
}

type bridge struct {
	mgr        *Manager
	httpClient *http.Client

	mu        sync.Mutex
	turns     map[string]*activeTurn
	approvals map[string]*pendingApproval
}

func newBridge(mgr *Manager) *bridge {
	return &bridge{
		mgr:        mgr,
		httpClient: &http.Client{Timeout: 60 * time.Second},
		turns:      make(map[string]*activeTurn),
		approvals:  make(map[string]*pendingApproval),
	}
}

func (b *bridge) handleInbound(ctx context.Context, client *Client, msg InboundMessage) {
	cfg := b.mgr.getConfigCopy()
	if !cfg.Enabled {
		return
	}

	// Remember latest C2C sender for connection test if allowed.
	if allowed, reason := b.checkAccess(cfg, msg); !allowed {
		b.mgr.appendLog("[bridge] 拦截未授权消息 (%s sender=%s group=%s): %s", msg.Kind, msg.SenderID, msg.GroupOpenID, reason)
		if msg.Kind == "c2c" && reason != "" {
			_ = client.SendText(ctx, "c2c", msg.SenderID, msg.MessageID, reason, 0)
		}
		return
	}

	if msg.Kind == "c2c" && msg.SenderID != "" {
		b.mgr.recordLastC2CUser(msg.SenderID)
	}

	text := cleanInboundContent(msg.Content)
	// Include voice ASR text if QQ delivered audio transcription
	for _, att := range msg.Attachments {
		if strings.TrimSpace(att.ASRReferText) != "" {
			if text != "" {
				text += "\n"
			}
			text += strings.TrimSpace(att.ASRReferText)
		}
	}

	convKey := msg.ConversationKey()

	// 1. If a tool permission approval is pending for this conversation, check if this message answers it.
	if b.tryHandleApprovalReply(ctx, client, convKey, msg, text) {
		return
	}

	// 2. Handle slash commands (including /stop while a turn is running).
	if strings.HasPrefix(text, "/") {
		b.handleSlashCommand(ctx, client, convKey, msg, text)
		return
	}

	if text == "" && len(msg.Attachments) == 0 {
		return
	}

	// 3. Reject overlapping normal turns for the same conversation.
	b.mu.Lock()
	if _, busy := b.turns[convKey]; busy {
		b.mu.Unlock()
		_ = client.SendText(ctx, msg.Kind, msg.TargetID(), msg.MessageID, "当前会话正在执行任务中，请稍候；如需中止请发送 /stop。", 0)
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

	// Send typing indicator for C2C chats (non-fatal).
	if msg.Kind == "c2c" {
		go func() {
			notifyCtx, c := context.WithTimeout(turnCtx, 5*time.Second)
			defer c()
			_ = client.SendInputNotify(notifyCtx, msg.SenderID, msg.MessageID, 60)
		}()
	}

	sess, err := b.getOrCreateSession(convKey, cfg, text, len(msg.Attachments) > 0)
	if err != nil {
		b.mgr.appendLog("[bridge] 创建/读取会话失败: %v", err)
		_ = client.SendText(ctx, msg.Kind, msg.TargetID(), msg.MessageID, "会话初始化失败："+err.Error(), 0)
		return
	}

	b.mu.Lock()
	if t, ok := b.turns[convKey]; ok {
		t.SessionID = sess.ID
	}
	b.mu.Unlock()

	// Download any QQ attachments to local uploads directory so agy can read them.
	var savedAttachments []session.Attachment
	if len(msg.Attachments) > 0 {
		savedAttachments = b.downloadAttachments(turnCtx, sess.ID, msg.Attachments)
	}

	// Auto-unarchive and auto-title on first message.
	needUnarchive := sess.Archived
	needTitle := len(sess.Messages) == 0 && (sess.Title == "" || sess.Title == "新对话" || sess.Title == "[QQ] 新对话")
	titleSrc := ""
	if needTitle {
		titleSrc = text
		if titleSrc == "" && len(savedAttachments) > 0 {
			titleSrc = "附件: " + savedAttachments[0].Name
		}
		if titleSrc == "" {
			needTitle = false
		}
	}
	if needUnarchive || needTitle {
		if updated, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
			if cur.Archived {
				cur.Archived = false
				cur.ArchivedAt = nil
			}
			if needTitle {
				cur.Title = truncateString(titleSrc, 28)
				cur.Channel = "qq"
			}
		}); err == nil {
			sess = updated
		}
	}

	// Persist user message to shared Web Chat session store.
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

		uploadDir := filepath.Join(b.uploadsBaseDir(), sanitizeFilename(sess.ID, 80))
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
				b.presentPermissionPrompt(ctx, client, convKey, msg, ev.PermissionRequest)
			}
		case "permission_resolved":
			b.mu.Lock()
			delete(b.approvals, convKey)
			b.mu.Unlock()
		}
	})

	// Persist assistant message & conversation_id.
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

	replyCtx, replyCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer replyCancel()

	if runErr != nil {
		if turnCtx.Err() == context.Canceled {
			_ = client.SendText(replyCtx, msg.Kind, msg.TargetID(), msg.MessageID, "已停止当前任务。", 0)
			return
		}
		errMsg := runErr.Error()
		if result != nil && result.Message.Error != "" {
			errMsg = result.Message.Error
		}
		b.mgr.appendLog("[bridge] 执行失败 (%s): %s", convKey, errMsg)
		_ = client.SendText(replyCtx, msg.Kind, msg.TargetID(), msg.MessageID, "执行出错："+errMsg, 0)
		return
	}

	replyText := ""
	if result != nil {
		replyText = strings.TrimSpace(result.Message.Content)
		if replyText == "" && result.Message.Error != "" {
			replyText = "执行出错：" + result.Message.Error
		}
	}
	if replyText == "" {
		replyText = "任务已完成（无文本输出）。"
	}

	if err := client.SendMarkdownReply(replyCtx, msg.Kind, msg.TargetID(), msg.MessageID, replyText); err != nil {
		b.mgr.appendLog("[bridge] 发送 QQ 回复失败 (%s): %v", convKey, err)
	}
}

func (b *bridge) checkAccess(cfg BotConfig, msg InboundMessage) (bool, string) {
	if msg.Kind == "c2c" {
		if !cfg.AllowC2C {
			return false, "管理员已关闭 QQ 私聊访问。"
		}
		if len(cfg.AllowedUsers) > 0 {
			if containsTrimmed(cfg.AllowedUsers, msg.SenderID) {
				return true, ""
			}
			if cfg.OwnerUserOpenID != "" && cfg.OwnerUserOpenID == msg.SenderID {
				return true, ""
			}
			return false, fmt.Sprintf("您不在私聊白名单中。\n您的 OpenID: %s", msg.SenderID)
		}
		if cfg.RestrictToOwner && cfg.OwnerUserOpenID != "" && cfg.OwnerUserOpenID != "*" {
			if msg.SenderID != cfg.OwnerUserOpenID {
				return false, fmt.Sprintf("当前机器人仅限绑定主人私聊使用。\n您的 OpenID: %s", msg.SenderID)
			}
		}
		return true, ""
	}

	if msg.Kind == "group" {
		if !cfg.AllowGroup {
			return false, ""
		}
		if len(cfg.AllowedGroups) > 0 && !containsTrimmed(cfg.AllowedGroups, msg.GroupOpenID) {
			return false, ""
		}
		return true, ""
	}

	return false, ""
}

func (b *bridge) presentPermissionPrompt(ctx context.Context, client *Client, convKey string, msg InboundMessage, pr *agy.PermissionRequest) {
	b.mu.Lock()
	b.approvals[convKey] = &pendingApproval{
		SessionID: pr.SessionID,
		RequestID: pr.RequestID,
		Title:     pr.Title,
		Options:   append([]agy.PermissionOption(nil), pr.Options...),
		CreatedAt: time.Now(),
	}
	b.mu.Unlock()

	plainText := buildApprovalText(pr, false)
	sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cancelApproval := func() {
		b.mu.Lock()
		if cur, ok := b.approvals[convKey]; ok && cur != nil && cur.RequestID == pr.RequestID {
			delete(b.approvals, convKey)
		}
		b.mu.Unlock()
		if b.mgr != nil && b.mgr.agyMgr != nil {
			_ = b.mgr.agyMgr.ResolvePermission(pr.SessionID, pr.RequestID, agy.PermissionDecision{Cancelled: true})
		}
	}

	// Use action.type=2 (enter: true) because QQ Open Platform requires a public HTTPS Webhook URL
	// for action.type=1 callbacks on WebSocket-only bots (otherwise QQ shows "第三方请求失败").
	keyboard := buildApprovalKeyboard(pr, false)
	mdText := escapeQQMarkdown(buildApprovalText(pr, true))
	sentID, err := client.SendMarkdownWithKeyboard(sendCtx, msg.Kind, msg.TargetID(), msg.MessageID, mdText, keyboard, 0)
	if err != nil {
		if !isClientRejection(err) {
			b.mgr.appendLog("[bridge] 发送权限审批按钮消息失败: %v", err)
			cancelApproval()
			return
		}
		b.mgr.appendLog("[bridge] 平台不支持按钮/Markdown 审批消息，自动降级为纯文本回复: %v", err)
		if fallbackErr := client.SendText(sendCtx, msg.Kind, msg.TargetID(), msg.MessageID, plainText, 0); fallbackErr != nil {
			b.mgr.appendLog("[bridge] 发送纯文本权限审批提示失败: %v", fallbackErr)
			cancelApproval()
		}
		return
	}
	if sentID != "" {
		b.mu.Lock()
		if cur, ok := b.approvals[convKey]; ok && cur != nil && cur.RequestID == pr.RequestID {
			cur.PromptMessageID = sentID
		}
		b.mu.Unlock()
	}
}

func buildApprovalText(pr *agy.PermissionRequest, withButtons bool) string {
	var sb strings.Builder
	sb.WriteString("【需要权限审批】\n")
	if pr.Title != "" {
		sb.WriteString("操作：")
		sb.WriteString(pr.Title)
		sb.WriteByte('\n')
	}
	if pr.Reason != "" {
		sb.WriteString("拦截原因：")
		sb.WriteString(pr.Reason)
		sb.WriteByte('\n')
	}
	if pr.Input != "" {
		sb.WriteString("参数：")
		sb.WriteString(truncateString(strings.TrimSpace(pr.Input), 300))
		sb.WriteByte('\n')
	}
	if withButtons {
		sb.WriteString("\n请点击下方按钮确认，或直接回复序号：\n")
	} else {
		sb.WriteString("\n请直接回复序号确认：\n")
	}
	for i, opt := range pr.Options {
		label := opt.Name
		if label == "" {
			label = opt.Kind
		}
		sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, label))
	}
	sb.WriteString("0. 取消 / 拒绝")
	return sb.String()
}

func buildApprovalKeyboard(pr *agy.PermissionRequest, useCallback bool) map[string]any {
	allowData := "1"
	for i, opt := range pr.Options {
		if opt.Kind == "allow_once" {
			allowData = strconv.Itoa(i + 1)
			break
		}
	}

	makeAction := func(choice string, tips string) map[string]any {
		if useCallback {
			return map[string]any{
				"type":           1,
				"permission":     map[string]any{"type": 2},
				"data":           "perm:" + pr.RequestID + ":" + choice,
				"unsupport_tips": tips,
			}
		}
		return map[string]any{
			"type":           2,
			"permission":     map[string]any{"type": 2},
			"data":           choice,
			"enter":          true,
			"unsupport_tips": tips,
		}
	}

	return map[string]any{
		"content": map[string]any{
			"rows": []map[string]any{
				{
					"buttons": []map[string]any{
						{
							"id": pr.RequestID + "_allow",
							"render_data": map[string]any{
								"label":         "允许",
								"visited_label": "已通过",
								"style":         1,
							},
							"action": makeAction(allowData, "当前客户端不支持按钮，请直接回复 "+allowData+" 允许，或 0 拒绝。"),
						},
						{
							"id": pr.RequestID + "_reject",
							"render_data": map[string]any{
								"label":         "拒绝",
								"visited_label": "已拒绝",
								"style":         0,
							},
							"action": makeAction("0", "当前客户端不支持按钮，请直接回复 0 拒绝，或 "+allowData+" 允许。"),
						},
					},
				},
			},
		},
	}
}

// handleInteraction handles QQ INTERACTION_CREATE button callback events for permission approvals.
func (b *bridge) handleInteraction(ctx context.Context, client *Client, ev InboundInteraction) {
	cfg := b.mgr.getConfigCopy()
	if !cfg.Enabled {
		_ = client.AcknowledgeInteraction(ctx, ev.ID, 1)
		return
	}

	if allowed, _ := b.checkAccess(cfg, InboundMessage{
		Kind:        ev.Kind,
		SenderID:    ev.SenderID,
		GroupOpenID: ev.GroupOpenID,
	}); !allowed {
		_ = client.AcknowledgeInteraction(ctx, ev.ID, 4)
		return
	}

	reqID, choice, ok := parseApprovalCallbackData(ev.ButtonData, ev.ButtonID)
	if !ok {
		_ = client.AcknowledgeInteraction(ctx, ev.ID, 1)
		return
	}

	convKey := ev.ConversationKey()
	b.mu.Lock()
	pending, exists := b.approvals[convKey]
	if !exists || pending == nil || (reqID != "" && pending.RequestID != reqID) {
		b.mu.Unlock()
		_ = client.AcknowledgeInteraction(ctx, ev.ID, 3)
		return
	}
	decision, approved, _, matched := matchApprovalChoice(pending, choice)
	if !matched {
		b.mu.Unlock()
		_ = client.AcknowledgeInteraction(ctx, ev.ID, 1)
		return
	}
	delete(b.approvals, convKey)
	b.mu.Unlock()

	if err := b.mgr.agyMgr.ResolvePermission(pending.SessionID, pending.RequestID, decision); err != nil {
		b.mgr.appendLog("[bridge] 回调按钮审批失败: %v", err)
		_ = client.AcknowledgeInteraction(ctx, ev.ID, 1)
		return
	}

	// ACK with code=0 so QQ switches the clicked button label to visited_label ("已通过" / "已拒绝").
	ackCtx, ackCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := client.AcknowledgeInteraction(ackCtx, ev.ID, 0); err != nil {
		b.mgr.appendLog("[bridge] 回执 INTERACTION_CREATE 失败: %v", err)
	}
	ackCancel()

	// Also post a clear approval outcome line in chat.
	notice := formatApprovalOutcome(pending.Title, approved)
	sendCtx, sendCancel := context.WithTimeout(ctx, 10*time.Second)
	defer sendCancel()
	_ = client.SendText(sendCtx, ev.Kind, ev.TargetID(), ev.MessageID, notice, 0)
}

func parseApprovalCallbackData(buttonData, buttonID string) (reqID string, choice string, ok bool) {
	data := strings.TrimSpace(buttonData)
	if strings.HasPrefix(data, "perm:") {
		parts := strings.SplitN(strings.TrimPrefix(data, "perm:"), ":", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), true
		}
	}
	id := strings.TrimSpace(buttonID)
	if strings.HasSuffix(id, "_allow") {
		return strings.TrimSuffix(id, "_allow"), "allow", true
	}
	if strings.HasSuffix(id, "_reject") {
		return strings.TrimSuffix(id, "_reject"), "0", true
	}
	return "", "", false
}

func matchApprovalChoice(pending *pendingApproval, raw string) (decision agy.PermissionDecision, approved bool, choiceLabel string, matched bool) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" {
		return agy.PermissionDecision{}, false, "", false
	}
	switch norm {
	case "0", "n", "no", "取消", "拒绝", "reject", "cancel":
		return agy.PermissionDecision{Cancelled: true}, false, "已拒绝", true
	case "y", "yes", "同意", "允许", "allow":
		if len(pending.Options) > 0 {
			opt := pending.Options[0]
			for _, candidate := range pending.Options {
				if candidate.Kind == "allow_once" {
					opt = candidate
					break
				}
			}
			label := opt.Name
			if label == "" {
				label = "已通过"
			}
			return agy.PermissionDecision{OptionID: opt.OptionID}, true, label, true
		}
		return agy.PermissionDecision{}, false, "", false
	default:
		if idx, err := strconv.Atoi(norm); err == nil && idx >= 1 && idx <= len(pending.Options) {
			opt := pending.Options[idx-1]
			label := opt.Name
			if label == "" {
				label = opt.Kind
			}
			isApproved := !strings.HasPrefix(opt.Kind, "reject")
			return agy.PermissionDecision{OptionID: opt.OptionID}, isApproved, label, true
		}
		return agy.PermissionDecision{}, false, "", false
	}
}

func formatApprovalOutcome(title string, approved bool) string {
	status := "❌ 已拒绝审批"
	if approved {
		status = "✅ 已通过审批"
	}
	if strings.TrimSpace(title) != "" {
		return status + "：" + title
	}
	return status
}

var qqMarkdownEscaper = strings.NewReplacer(
	`\`, `\\`,
	"`", "\\`",
	`*`, `\*`,
	`_`, `\_`,
	`{`, `\{`,
	`}`, `\}`,
	`[`, `\[`,
	`]`, `\]`,
	`(`, `\(`,
	`)`, `\)`,
	`<`, `\<`,
	`>`, `\>`,
	`#`, `\#`,
	`|`, `\|`,
	`!`, `\!`,
)

func escapeQQMarkdown(s string) string {
	return qqMarkdownEscaper.Replace(s)
}

func (b *bridge) tryHandleApprovalReply(ctx context.Context, client *Client, convKey string, msg InboundMessage, text string) bool {
	b.mu.Lock()
	pending, ok := b.approvals[convKey]
	b.mu.Unlock()
	if !ok || pending == nil {
		return false
	}

	decision, approved, _, matched := matchApprovalChoice(pending, text)
	if !matched {
		return false
	}

	b.mu.Lock()
	delete(b.approvals, convKey)
	b.mu.Unlock()

	if err := b.mgr.agyMgr.ResolvePermission(pending.SessionID, pending.RequestID, decision); err != nil {
		_ = client.SendText(ctx, msg.Kind, msg.TargetID(), msg.MessageID, "审批处理失败（可能已超时或已在 Web 端处理）："+err.Error(), 0)
		return true
	}

	if pending.PromptMessageID != "" {
		recallCtx, recallCancel := context.WithTimeout(ctx, 8*time.Second)
		if err := client.RecallMessage(recallCtx, msg.Kind, msg.TargetID(), pending.PromptMessageID); err != nil {
			b.mgr.appendLog("[bridge] 撤回旧审批消息失败（忽略）: %v", err)
		}
		recallCancel()
	}

	_ = client.SendText(ctx, msg.Kind, msg.TargetID(), msg.MessageID, formatApprovalOutcome(pending.Title, approved), 0)
	return true
}

func (b *bridge) handleSlashCommand(ctx context.Context, client *Client, convKey string, msg InboundMessage, raw string) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return
	}
	cmd := strings.ToLower(fields[0])
	arg := strings.TrimSpace(strings.TrimPrefix(raw, fields[0]))

	reply := func(text string) {
		sendCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		_ = client.SendText(sendCtx, msg.Kind, msg.TargetID(), msg.MessageID, text, 0)
	}

	cfg := b.mgr.getConfigCopy()
	globalCfg := b.mgr.cfgStore.Get()

	switch cmd {
	case "/help", "/h":
		reply(strings.Join([]string{
			"Antigravity for fnOS - QQ 机器人命令：",
			"",
			"直接发送文字、图片或文件即可对话（与 Web Chat 共享会话）。",
			"/new [标题]  开启全新会话",
			"/status  查看连接状态与当前会话信息",
			"/usage  查看模型配额剩余情况",
			"/workspace [路径]  查看或切换当前会话工作区",
			"/model [模型ID]  列出可用模型或切换当前会话模型",
			"/effort [default|low|medium|high|xhigh|max]  查看或切换思考强度",
			"/permission [default|accept-edits|auto-safe|plan|bypass]  查看或切换权限模式",
			"/stop  中止当前正在执行的任务",
			"/help  显示本帮助",
		}, "\n"))

	case "/usage":
		rep := b.mgr.agyMgr.GetUsage(ctx, false)
		reply(agy.FormatUsageText(rep))

	case "/stop", "/cancel":
		b.mu.Lock()
		turn, busy := b.turns[convKey]
		b.mu.Unlock()
		if !busy {
			reply("当前没有正在执行的任务。")
			return
		}
		turn.Cancel()
		reply("正在停止当前任务...")

	case "/new":
		b.mu.Lock()
		_, busy := b.turns[convKey]
		b.mu.Unlock()
		if busy {
			reply("当前会话正在执行任务，请先发送 /stop 停止后再开启新会话。")
			return
		}
		title := "新对话"
		if arg != "" {
			title = truncateString(arg, 28)
		}
		ws := firstNonEmpty(cfg.Workspace, globalCfg.DefaultWorkspace)
		model := firstNonEmpty(cfg.Model, globalCfg.DefaultModel)
		effort := firstNonEmpty(cfg.Effort, globalCfg.DefaultEffort)
		perm := firstNonEmpty(cfg.PermissionMode, globalCfg.DefaultPermissionMode, "default")

		sess, err := b.mgr.sessStore.Create(title, ws, nil, model, effort, perm)
		if err != nil {
			reply("创建新会话失败：" + err.Error())
			return
		}
		if updated, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
			cur.Channel = "qq"
		}); err == nil {
			sess = updated
		}
		b.mgr.setConversationSession(convKey, sess.ID)
		reply(fmt.Sprintf("已开启新会话：%s\n工作区：%s\n权限模式：%s", sess.Title, sess.Workspace, sess.PermissionMode))

	case "/status":
		sessID := b.mgr.getConversationSession(convKey)
		var lines []string
		lines = append(lines, "QQ 机器人运行正常。")
		if msg.Kind == "c2c" {
			lines = append(lines, "您的 OpenID："+msg.SenderID)
		} else {
			lines = append(lines, "群 OpenID："+msg.GroupOpenID)
		}
		if sessID != "" {
			if sess, err := b.mgr.sessStore.Get(sessID); err == nil {
				lines = append(lines,
					"当前会话："+sess.Title+" ("+sess.ID+")",
					"工作区："+sess.Workspace,
					"模型："+firstNonEmpty(sess.Model, "默认"),
					"思考强度："+firstNonEmpty(sess.Effort, "默认"),
					"权限模式："+firstNonEmpty(sess.PermissionMode, "default"),
					fmt.Sprintf("消息数：%d", len(sess.Messages)),
				)
			} else {
				lines = append(lines, "当前尚未绑定会话，直接发消息即可自动创建。")
			}
		} else {
			lines = append(lines, "当前尚未绑定会话，直接发消息即可自动创建。")
		}
		agyStatus := b.mgr.agyMgr.GetStatus(ctx)
		if agyStatus.Installed {
			lines = append(lines, "agy CLI：已安装 "+agyStatus.Version)
		} else {
			lines = append(lines, "agy CLI：未安装（请先在 Web 设置中心安装）")
		}
		reply(strings.Join(lines, "\n"))

	case "/workspace", "/ws":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			reply("获取会话失败：" + err.Error())
			return
		}
		if arg == "" {
			reply(fmt.Sprintf("当前工作区：%s\n用法：/workspace /vol1/your-dir", sess.Workspace))
			return
		}
		target := filepath.Clean(arg)
		st, statErr := os.Stat(target)
		if statErr != nil || !st.IsDir() {
			reply("目录不存在或无权限访问：" + target)
			return
		}
		if _, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
			cur.Workspace = target
		}); err != nil {
			reply("更新工作区失败：" + err.Error())
			return
		}
		b.mgr.agyMgr.CloseSession(sess.ID)
		reply("已切换当前会话工作区为：" + target)

	case "/model", "/models":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			reply("获取会话失败：" + err.Error())
			return
		}
		if arg == "" || cmd == "/models" {
			models, listErr := b.mgr.agyMgr.ListModels(ctx)
			var lines []string
			lines = append(lines, "当前模型："+firstNonEmpty(sess.Model, "默认"))
			if listErr == nil && len(models) > 0 {
				lines = append(lines, "", "可用模型：")
				for i, m := range models {
					lines = append(lines, fmt.Sprintf("%d. %s", i+1, m.ID))
				}
				lines = append(lines, "", "切换用法：/model <序号或模型ID> 或 /model default")
			} else {
				lines = append(lines, "切换用法：/model <模型ID> 或 /model default")
			}
			reply(strings.Join(lines, "\n"))
			return
		}

		newModel := arg
		if strings.EqualFold(newModel, "default") || newModel == "--default" {
			newModel = ""
		} else if idx, err := strconv.Atoi(newModel); err == nil && idx >= 1 {
			if models, err := b.mgr.agyMgr.ListModels(ctx); err == nil && idx <= len(models) {
				newModel = models[idx-1].ID
			}
		}
		if _, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
			cur.Model = newModel
		}); err != nil {
			reply("切换模型失败：" + err.Error())
			return
		}
		reply("已切换当前会话模型为：" + firstNonEmpty(newModel, "默认"))

	case "/effort":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			reply("获取会话失败：" + err.Error())
			return
		}
		if arg == "" {
			reply("当前思考强度：" + firstNonEmpty(sess.Effort, "默认") + "\n可选值：default | low | medium | high | xhigh | max")
			return
		}
		effort, ok := agy.NormalizeEffort(arg)
		if !ok {
			reply("无效的思考强度，可选：default | low | medium | high | xhigh | max")
			return
		}
		if _, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
			cur.Effort = effort
		}); err != nil {
			reply("切换思考强度失败：" + err.Error())
			return
		}
		reply("已切换当前会话思考强度为：" + firstNonEmpty(effort, "默认"))

	case "/permission", "/perm", "/mode":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			reply("获取会话失败：" + err.Error())
			return
		}
		if arg == "" {
			reply(fmt.Sprintf("当前权限模式：%s\n可选值：default | accept-edits | auto-safe | plan | bypass\n用法：/permission auto-safe", firstNonEmpty(sess.PermissionMode, "default")))
			return
		}
		mode := strings.ToLower(strings.TrimSpace(arg))
		switch mode {
		case "default", "accept-edits", "auto-safe", "plan", "bypass":
			if mode == "bypass" && !globalCfg.AllowDangerousSkip {
				reply("全局设置中未开启「允许跳过权限确认 (AllowDangerousSkip)」，无法切换到 bypass 模式。")
				return
			}
		default:
			reply("无效的权限模式，可选：default | accept-edits | auto-safe | plan | bypass")
			return
		}
		if _, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
			cur.PermissionMode = mode
		}); err != nil {
			reply("切换权限模式失败：" + err.Error())
			return
		}
		reply("已切换当前会话权限模式为：" + mode)

	default:
		reply("未知命令：" + cmd + "\n发送 /help 查看可用命令。")
	}
}

func (b *bridge) getOrCreateSession(convKey string, cfg BotConfig, firstText string, hasAtt bool) (*session.Session, error) {
	if existingID := b.mgr.getConversationSession(convKey); existingID != "" {
		if sess, err := b.mgr.sessStore.Get(existingID); err == nil {
			return sess, nil
		}
	}

	globalCfg := b.mgr.cfgStore.Get()
	ws := firstNonEmpty(cfg.Workspace, globalCfg.DefaultWorkspace)
	model := firstNonEmpty(cfg.Model, globalCfg.DefaultModel)
	effort := firstNonEmpty(cfg.Effort, globalCfg.DefaultEffort)
	perm := firstNonEmpty(cfg.PermissionMode, globalCfg.DefaultPermissionMode, "default")

	title := "新对话"
	if firstText != "" {
		title = truncateString(firstText, 28)
	} else if hasAtt {
		title = "附件对话"
	}

	sess, err := b.mgr.sessStore.Create(title, ws, nil, model, effort, perm)
	if err != nil {
		return nil, err
	}
	if updated, err := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
		cur.Channel = "qq"
	}); err == nil {
		sess = updated
	}
	b.mgr.setConversationSession(convKey, sess.ID)
	return sess, nil
}

func (b *bridge) uploadsBaseDir() string {
	return filepath.Join(b.mgr.cfgStore.Paths().DataDir, "uploads")
}

func (b *bridge) downloadAttachments(ctx context.Context, sessionID string, inbound []InboundAttachment) []session.Attachment {
	safeSessID := sanitizeFilename(sessionID, 80)
	dir := filepath.Join(b.uploadsBaseDir(), safeSessID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		b.mgr.appendLog("[bridge] 创建附件目录失败: %v", err)
		return nil
	}

	var out []session.Attachment
	for _, att := range inbound {
		rawURL := strings.TrimSpace(att.URL)
		if rawURL == "" {
			continue
		}
		if strings.HasPrefix(rawURL, "//") {
			rawURL = "https:" + rawURL
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			continue
		}
		resp, err := b.httpClient.Do(req)
		if err != nil {
			b.mgr.appendLog("[bridge] 下载 QQ 附件失败: %v", err)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			b.mgr.appendLog("[bridge] 下载 QQ 附件返回 HTTP %d", resp.StatusCode)
			continue
		}

		head := make([]byte, 512)
		n, _ := io.ReadFull(resp.Body, head)
		head = head[:n]

		mimeType := strings.TrimSpace(strings.Split(att.ContentType, ";")[0])
		if mimeType == "" || mimeType == "application/octet-stream" {
			mimeType = http.DetectContentType(head)
		}

		origName := strings.TrimSpace(att.Filename)
		if origName == "" {
			ext := ".bin"
			if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
				ext = exts[0]
			}
			origName = "qq_attachment" + ext
		}

		lowerMime := strings.ToLower(mimeType)
		isImage := strings.HasPrefix(lowerMime, "image/") && !strings.Contains(lowerMime, "svg")
		switch strings.ToLower(filepath.Ext(origName)) {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
			isImage = true
		case ".svg":
			isImage = false
		}

		randBuf := make([]byte, 6)
		_, _ = rand.Read(randBuf)
		id := hex.EncodeToString(randBuf)
		storedName := id + "_" + sanitizeFilename(origName, 64)
		destPath := filepath.Join(dir, storedName)

		f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
		if err != nil {
			resp.Body.Close()
			continue
		}
		w1, err1 := f.Write(head)
		w2, err2 := io.Copy(f, io.LimitReader(resp.Body, maxAttachmentBytes))
		_ = f.Close()
		resp.Body.Close()
		if err1 != nil || err2 != nil {
			_ = os.Remove(destPath)
			continue
		}

		out = append(out, session.Attachment{
			ID:       id,
			Name:     origName,
			Path:     destPath,
			URL:      "/api/uploads/" + safeSessID + "/" + storedName,
			MimeType: mimeType,
			Size:     int64(w1) + w2,
			IsImage:  isImage,
		})
	}
	return out
}

func cleanInboundContent(raw string) string {
	cleaned := mentionTagRe.ReplaceAllString(raw, " ")
	return strings.TrimSpace(cleaned)
}

func sanitizeFilename(s string, maxLen int) string {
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

func containsTrimmed(list []string, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	for _, item := range list {
		if strings.TrimSpace(item) == target {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
