package wechat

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

func (b *bridge) checkAccess(cfg BotConfig, senderID string) (bool, string) {
	if !cfg.RestrictToOwner {
		return true, ""
	}
	if cfg.OwnerUserID != "" && senderID == cfg.OwnerUserID {
		return true, ""
	}
	for _, u := range cfg.AllowedUsers {
		if u == senderID {
			return true, ""
		}
	}
	if cfg.OwnerUserID == "" && len(cfg.AllowedUsers) == 0 {
		return true, ""
	}
	return false, "当前微信机器人仅限已授权用户使用，请在飞牛 NAS 设置中心的「远程通道 → 微信」中添加白名单。"
}

func (b *bridge) sendReply(ctx context.Context, cfg BotConfig, userID, ctxToken, text string) error {
	sendCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := b.mgr.client.SendText(sendCtx, cfg.BaseURL, cfg.BotToken, userID, ctxToken, text); err != nil {
		b.mgr.appendLog("[wechat] 发送回复失败: %v", err)
		return err
	}
	return nil
}

func (b *bridge) handleInbound(ctx context.Context, msg InboundMessage) {
	cfg := b.mgr.getConfigCopy()
	if !cfg.Enabled || strings.TrimSpace(cfg.BotToken) == "" {
		return
	}

	ctxToken := msg.ContextToken
	if allowed, reason := b.checkAccess(cfg, msg.FromUserID); !allowed {
		b.mgr.appendLog("[wechat] 拦截未授权用户: %s", msg.FromUserID)
		if reason != "" {
			b.sendReply(ctx, cfg, msg.FromUserID, ctxToken, reason)
		}
		return
	}

	b.mgr.recordUserContext(msg.FromUserID, msg.ContextToken)
	if ctxToken == "" {
		ctxToken = b.mgr.getUserContextToken(msg.FromUserID)
	}

	text := strings.TrimSpace(msg.Text)
	convKey := "wx:" + msg.FromUserID

	if b.tryHandleApprovalReply(ctx, cfg, convKey, msg.FromUserID, ctxToken, text) {
		return
	}

	if strings.HasPrefix(text, "/") {
		b.handleSlashCommand(ctx, cfg, convKey, msg.FromUserID, ctxToken, text)
		return
	}

	if text == "" && len(msg.Attachments) == 0 {
		return
	}

	b.mu.Lock()
	if _, busy := b.turns[convKey]; busy {
		b.mu.Unlock()
		b.sendReply(ctx, cfg, msg.FromUserID, ctxToken, "当前会话正在执行任务中，请稍候；如需中止请发送 /stop。")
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
		b.mgr.client.SendTyping(tCtx, cfg.BaseURL, cfg.BotToken, msg.FromUserID, ctxToken, 1)
	}()

	sess, err := b.getOrCreateSession(convKey, cfg, text, len(msg.Attachments) > 0)
	if err != nil {
		b.mgr.appendLog("[wechat] 初始化会话失败: %v", err)
		b.sendReply(ctx, cfg, msg.FromUserID, ctxToken, "会话初始化失败："+err.Error())
		return
	}

	b.mu.Lock()
	if t, ok := b.turns[convKey]; ok {
		t.SessionID = sess.ID
	}
	b.mu.Unlock()

	var savedAttachments []session.Attachment
	if len(msg.Attachments) > 0 {
		savedAttachments = b.downloadAttachments(turnCtx, sess.ID, msg.Attachments)
	}

	// Auto-unarchive and auto-title on first message.
	needUnarchive := sess.Archived
	needTitle := len(sess.Messages) == 0 && (sess.Title == "" || sess.Title == "新对话" || sess.Title == "微信附件对话")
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
				cur.Channel = "wechat"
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
				b.handlePermissionPrompt(turnCtx, cfg, convKey, msg.FromUserID, ctxToken, ev.PermissionRequest)
			}
		case "permission_resolved":
			b.mu.Lock()
			delete(b.approvals, convKey)
			b.mu.Unlock()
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
			b.sendReply(context.Background(), cfg, msg.FromUserID, ctxToken, "已停止当前任务。")
			return
		}
		errMsg := runErr.Error()
		if result != nil && result.Message.Error != "" {
			errMsg = result.Message.Error
		}
		b.sendReply(context.Background(), cfg, msg.FromUserID, ctxToken, "执行出错："+errMsg)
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

	b.sendReply(context.Background(), cfg, msg.FromUserID, ctxToken, reply)
}

func (b *bridge) handlePermissionPrompt(
	ctx context.Context,
	cfg BotConfig,
	convKey, userID, ctxToken string,
	req *agy.PermissionRequest,
) {
	b.mu.Lock()
	b.approvals[convKey] = &pendingApproval{
		SessionID: req.SessionID,
		RequestID: req.RequestID,
		Title:     req.Title,
		Options:   req.Options,
		CreatedAt: time.Now(),
	}
	b.mu.Unlock()

	var sb strings.Builder
	sb.WriteString("🔐 请求操作权限确认\n")
	if req.Title != "" {
		sb.WriteString("操作：")
		sb.WriteString(req.Title)
		sb.WriteString("\n")
	}
	if req.Reason != "" {
		sb.WriteString("拦截原因：")
		sb.WriteString(req.Reason)
		sb.WriteString("\n")
	}
	if len(req.Options) > 0 {
		sb.WriteString("\n请回复编号进行确认：\n")
		for i, opt := range req.Options {
			name := opt.Name
			if name == "" {
				name = opt.OptionID
			}
			sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, name))
		}
		sb.WriteString("或回复「拒绝」取消该操作。")
	} else {
		sb.WriteString("\n请回复「拒绝」取消。")
	}
	if err := b.sendReply(ctx, cfg, userID, ctxToken, sb.String()); err != nil {
		b.mu.Lock()
		if cur := b.approvals[convKey]; cur != nil && cur.RequestID == req.RequestID {
			delete(b.approvals, convKey)
		}
		b.mu.Unlock()
		_ = b.mgr.agyMgr.ResolvePermission(req.SessionID, req.RequestID, agy.PermissionDecision{Cancelled: true})
	}
}

func (b *bridge) tryHandleApprovalReply(
	ctx context.Context,
	cfg BotConfig,
	convKey, userID, ctxToken, text string,
) bool {
	b.mu.Lock()
	ap := b.approvals[convKey]
	b.mu.Unlock()
	if ap == nil {
		return false
	}

	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "拒绝" || lower == "取消" || lower == "no" || lower == "n" || lower == "deny" || lower == "reject" {
		_ = b.mgr.agyMgr.ResolvePermission(ap.SessionID, ap.RequestID, agy.PermissionDecision{Cancelled: true})
		b.mu.Lock()
		delete(b.approvals, convKey)
		b.mu.Unlock()
		b.sendReply(ctx, cfg, userID, ctxToken, "已拒绝该操作请求。")
		return true
	}

	if idx, err := strconv.Atoi(lower); err == nil && idx >= 1 && idx <= len(ap.Options) {
		chosen := ap.Options[idx-1]
		_ = b.mgr.agyMgr.ResolvePermission(ap.SessionID, ap.RequestID, agy.PermissionDecision{OptionID: chosen.OptionID})
		b.mu.Lock()
		delete(b.approvals, convKey)
		b.mu.Unlock()
		b.sendReply(ctx, cfg, userID, ctxToken, "已确认："+chosen.Name)
		return true
	}

	if lower == "同意" || lower == "允许" || lower == "yes" || lower == "y" || lower == "ok" {
		var chosen *agy.PermissionOption
		for i := range ap.Options {
			if strings.ToLower(ap.Options[i].Kind) == "allow_once" {
				chosen = &ap.Options[i]
				break
			}
		}
		if chosen == nil {
			for i := range ap.Options {
				if strings.ToLower(ap.Options[i].Kind) == "allow_always" {
					chosen = &ap.Options[i]
					break
				}
			}
		}
		if chosen == nil {
			for i := range ap.Options {
				if !strings.HasPrefix(strings.ToLower(ap.Options[i].Kind), "reject") {
					chosen = &ap.Options[i]
					break
				}
			}
		}
		if chosen != nil {
			_ = b.mgr.agyMgr.ResolvePermission(ap.SessionID, ap.RequestID, agy.PermissionDecision{OptionID: chosen.OptionID})
			b.mu.Lock()
			delete(b.approvals, convKey)
			b.mu.Unlock()
			b.sendReply(ctx, cfg, userID, ctxToken, "已确认："+chosen.Name)
			return true
		}
	}
	return false
}

func (b *bridge) handleSlashCommand(ctx context.Context, cfg BotConfig, convKey, userID, ctxToken, text string) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return
	}
	cmd := strings.ToLower(fields[0])
	arg := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))

	switch cmd {
	case "/help":
		b.sendReply(ctx, cfg, userID, ctxToken, strings.Join([]string{
			"可用命令：",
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
		b.sendReply(ctx, cfg, userID, ctxToken, agy.FormatUsageText(rep))
	case "/stop":
		b.mu.Lock()
		t := b.turns[convKey]
		b.mu.Unlock()
		if t != nil {
			t.Cancel()
			b.sendReply(ctx, cfg, userID, ctxToken, "正在中止当前任务...")
		} else {
			b.sendReply(ctx, cfg, userID, ctxToken, "当前没有运行中的任务。")
		}
	case "/new":
		b.mu.Lock()
		_, busy := b.turns[convKey]
		b.mu.Unlock()
		if busy {
			b.sendReply(ctx, cfg, userID, ctxToken, "当前会话正在执行任务，请先发送 /stop 停止后再开启新会话。")
			return
		}
		if oldSid := b.mgr.getConversationSession(convKey); oldSid != "" {
			b.mgr.agyMgr.CloseSession(oldSid)
		}
		b.mgr.setConversationSession(convKey, "")
		b.sendReply(ctx, cfg, userID, ctxToken, "已重置会话，下一条消息将开启新对话。")
	case "/status":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, userID, ctxToken, "读取状态失败："+err.Error())
			return
		}
		b.sendReply(ctx, cfg, userID, ctxToken, fmt.Sprintf(
			"当前微信会话状态：\n工作区：%s\n模型：%s\n思考强度：%s\n权限模式：%s",
			sess.Workspace,
			nonEmpty(sess.Model, "默认"),
			nonEmpty(sess.Effort, "默认"),
			nonEmpty(sess.PermissionMode, "default"),
		))
	case "/model", "/models":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, userID, ctxToken, "更新失败："+err.Error())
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
			b.sendReply(ctx, cfg, userID, ctxToken, strings.Join(lines, "\n"))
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
		b.sendReply(ctx, cfg, userID, ctxToken, "模型已切换为："+nonEmpty(newModel, "默认"))
	case "/effort":
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, userID, ctxToken, "更新失败："+err.Error())
			return
		}
		if arg == "" {
			b.sendReply(ctx, cfg, userID, ctxToken, "当前思考强度："+nonEmpty(sess.Effort, "默认")+"\n可选值：default | low | medium | high | xhigh | max")
			return
		}
		effort, ok := agy.NormalizeEffort(arg)
		if !ok {
			b.sendReply(ctx, cfg, userID, ctxToken, "无效的思考强度，可选：default | low | medium | high | xhigh | max")
			return
		}
		_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) { cur.Effort = effort })
		b.sendReply(ctx, cfg, userID, ctxToken, "思考强度已切换为："+nonEmpty(effort, "默认"))
	case "/mode":
		if arg == "" {
			b.sendReply(ctx, cfg, userID, ctxToken, "用法：/mode default | accept-edits | auto-safe | plan | bypass")
			return
		}
		mode := strings.ToLower(strings.TrimSpace(arg))
		switch mode {
		case "default", "accept-edits", "auto-safe", "plan":
		case "bypass":
			if !b.mgr.cfgStore.Get().AllowDangerousSkip {
				b.sendReply(ctx, cfg, userID, ctxToken, "当前未开启「允许跳过权限确认」，请在飞牛 NAS 设置中心开启。")
				return
			}
		default:
			b.sendReply(ctx, cfg, userID, ctxToken, "无效的权限模式，可选：default | accept-edits | auto-safe | plan | bypass")
			return
		}
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, userID, ctxToken, "更新失败："+err.Error())
			return
		}
		_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) { cur.PermissionMode = mode })
		b.sendReply(ctx, cfg, userID, ctxToken, "权限模式已切换为："+mode)
	case "/workspace":
		if arg == "" {
			b.sendReply(ctx, cfg, userID, ctxToken, "用法：/workspace /vol1/your-dir")
			return
		}
		target := filepath.Clean(arg)
		st, statErr := os.Stat(target)
		if statErr != nil || !st.IsDir() {
			b.sendReply(ctx, cfg, userID, ctxToken, "目录不存在或无权限访问："+target)
			return
		}
		sess, err := b.getOrCreateSession(convKey, cfg, "", false)
		if err != nil {
			b.sendReply(ctx, cfg, userID, ctxToken, "更新失败："+err.Error())
			return
		}
		_, _ = b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) { cur.Workspace = target })
		b.mgr.agyMgr.CloseSession(sess.ID)
		b.sendReply(ctx, cfg, userID, ctxToken, "工作区已切换为："+target)
	default:
		b.sendReply(ctx, cfg, userID, ctxToken, "未知命令："+cmd+"，发送 /help 查看可用命令。")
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
		title = "微信附件对话"
	}

	sess, err := b.mgr.sessStore.Create(title, ws, nil, model, effort, perm)
	if err != nil {
		return nil, err
	}
	if updated, uErr := b.mgr.sessStore.Update(sess.ID, func(cur *session.Session) {
		cur.Channel = "wechat"
	}); uErr == nil {
		sess = updated
	}
	b.mgr.setConversationSession(convKey, sess.ID)
	return sess, nil
}

func (b *bridge) downloadAttachments(ctx context.Context, sessionID string, items []InboundMedia) []session.Attachment {
	dir := filepath.Join(b.uploadsBaseDir(), sessionID)
	_ = os.MkdirAll(dir, 0o750)
	var out []session.Attachment
	for _, item := range items {
		data, err := b.mgr.client.DownloadMedia(ctx, item, maxAttachmentBytes)
		if err != nil {
			b.mgr.appendLog("[wechat] 下载附件失败 (%s): %v", item.Filename, err)
			continue
		}
		id := "wxatt-" + randomHex(6)
		safeName := sanitizeAttachmentName(item.Filename, 58)
		fullPath := filepath.Join(dir, id+"_"+safeName)
		if err := os.WriteFile(fullPath, data, 0o640); err != nil {
			continue
		}
		mimeType := "application/octet-stream"
		if item.Kind == "image" {
			mimeType = "image/jpeg"
		}
		out = append(out, session.Attachment{
			ID:       id,
			Name:     item.Filename,
			Path:     fullPath,
			URL:      fmt.Sprintf("/api/uploads/%s/%s", sessionID, filepath.Base(fullPath)),
			MimeType: mimeType,
			Size:     int64(len(data)),
			IsImage:  item.Kind == "image",
		})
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
