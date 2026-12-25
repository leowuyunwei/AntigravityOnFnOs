package telegram

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
)

const (
	apiBaseURL      = "https://api.telegram.org"
	MaxMessageChars = 4000
	pollTimeoutSec  = 25
)

type Client struct {
	cfgStore *config.Store

	trMu       sync.Mutex
	proxyKey   string
	transport  *http.Transport
}

func NewClient(cfgStore *config.Store) *Client {
	return &Client{cfgStore: cfgStore}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) httpClient(timeout time.Duration) *http.Client {
	cfg := c.cfgStore.Get()
	proxyStr := strings.TrimSpace(cfg.HTTPSProxy)
	if proxyStr == "" {
		proxyStr = strings.TrimSpace(cfg.HTTPProxy)
	}

	c.trMu.Lock()
	if c.transport == nil || c.proxyKey != proxyStr {
		old := c.transport
		tr := &http.Transport{
			MaxIdleConns:    10,
			IdleConnTimeout: 60 * time.Second,
		}
		if proxyStr != "" {
			if parsed, err := url.Parse(proxyStr); err == nil {
				tr.Proxy = http.ProxyURL(parsed)
			}
		}
		c.proxyKey = proxyStr
		c.transport = tr
		if old != nil {
			go old.CloseIdleConnections()
		}
	}
	tr := c.transport
	c.trMu.Unlock()

	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

type apiEnvelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code,omitempty"`
	Description string          `json:"description,omitempty"`
}

func (c *Client) call(ctx context.Context, token, method string, timeout time.Duration, payload any, out any) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("缺少 Telegram Bot Token")
	}
	endpoint := fmt.Sprintf("%s/bot%s/%s", apiBaseURL, token, method)

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient(timeout).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}

	var env apiEnvelope
	if err := json.Unmarshal(rawBody, &env); err != nil {
		return fmt.Errorf("Telegram API 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	if !env.OK {
		return fmt.Errorf("Telegram API 错误 (%d): %s", env.ErrorCode, env.Description)
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("解析 Telegram 响应失败: %w", err)
		}
	}
	return nil
}

func (c *Client) GetMe(ctx context.Context, token string) (*User, error) {
	var u User
	if err := c.call(ctx, token, "getMe", 15*time.Second, nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

func (c *Client) GetUpdates(ctx context.Context, token string, offset int64) ([]Update, error) {
	payload := map[string]any{
		"offset":          offset,
		"timeout":         pollTimeoutSec,
		"allowed_updates": []string{"message", "callback_query"},
	}
	var updates []Update
	err := c.call(ctx, token, "getUpdates", time.Duration(pollTimeoutSec+12)*time.Second, payload, &updates)
	if err != nil {
		return nil, err
	}
	return updates, nil
}

func (c *Client) SendMessage(
	ctx context.Context,
	token string,
	chatID int64,
	replyToMsgID int64,
	text string,
	markup *InlineKeyboardMarkup,
) (*Message, error) {
	chunks := SplitText(strings.TrimSpace(text), MaxMessageChars)
	var lastMsg *Message
	for i, chunk := range chunks {
		if chunk == "" {
			continue
		}
		payload := map[string]any{
			"chat_id": chatID,
			"text":    chunk,
		}
		if replyToMsgID > 0 && i == 0 {
			payload["reply_to_message_id"] = replyToMsgID
		}
		if markup != nil && i == len(chunks)-1 {
			payload["reply_markup"] = markup
		}
		var sent Message
		if err := c.call(ctx, token, "sendMessage", 20*time.Second, payload, &sent); err != nil {
			return lastMsg, err
		}
		lastMsg = &sent
	}
	return lastMsg, nil
}

func (c *Client) EditMessageReplyMarkup(ctx context.Context, token string, chatID, messageID int64, markup *InlineKeyboardMarkup) error {
	payload := map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
	}
	if markup != nil {
		payload["reply_markup"] = markup
	} else {
		payload["reply_markup"] = map[string]any{"inline_keyboard": [][]any{}}
	}
	return c.call(ctx, token, "editMessageReplyMarkup", 15*time.Second, payload, nil)
}

func (c *Client) AnswerCallbackQuery(ctx context.Context, token, callbackQueryID, text string) error {
	payload := map[string]any{
		"callback_query_id": callbackQueryID,
	}
	if strings.TrimSpace(text) != "" {
		payload["text"] = text
	}
	return c.call(ctx, token, "answerCallbackQuery", 10*time.Second, payload, nil)
}

func (c *Client) SendChatAction(ctx context.Context, token string, chatID int64, action string) {
	_ = c.call(ctx, token, "sendChatAction", 8*time.Second, map[string]any{
		"chat_id": chatID,
		"action":  action,
	}, nil)
}

func (c *Client) DownloadFile(ctx context.Context, token, fileID string, maxBytes int64) ([]byte, string, error) {
	var fileInfo struct {
		FilePath string `json:"file_path"`
	}
	if err := c.call(ctx, token, "getFile", 15*time.Second, map[string]any{"file_id": fileID}, &fileInfo); err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(fileInfo.FilePath) == "" {
		return nil, "", errors.New("Telegram 未返回文件路径")
	}
	dlURL := fmt.Sprintf("%s/file/bot%s/%s", apiBaseURL, strings.TrimSpace(token), strings.TrimLeft(fileInfo.FilePath, "/"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.httpClient(60 * time.Second).Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("下载 Telegram 文件失败: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, "", err
	}
	return data, fileInfo.FilePath, nil
}

func SplitText(text string, maxRunes int) []string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return []string{text}
	}
	var chunks []string
	for len(runes) > maxRunes {
		cut := maxRunes
		for i := maxRunes; i >= maxRunes*6/10; i-- {
			if runes[i-1] == '\n' {
				cut = i
				break
			}
		}
		chunks = append(chunks, strings.TrimSpace(string(runes[:cut])))
		runes = []rune(strings.TrimLeft(string(runes[cut:]), "\n"))
	}
	if len(runes) > 0 {
		chunks = append(chunks, strings.TrimSpace(string(runes)))
	}
	return chunks
}
