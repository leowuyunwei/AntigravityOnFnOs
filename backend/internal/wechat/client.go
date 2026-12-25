package wechat

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultQRBaseURL    = "https://ilinkai.weixin.qq.com/"
	DefaultCDNBaseURL   = "https://novac2c.cdn.weixin.qq.com/c2c"
	ProtocolVersion     = "2.4.6"
	DefaultBotType      = "3"
	ILinkAppID          = "bot"
	ILinkClientVersion  = (2 << 16) | (4 << 8) | 6
	MaxMessageChars     = 1800
	defaultTimeout      = 15 * time.Second
	defaultLongPollTime = 38 * time.Second
)

type Client struct {
	httpClient *http.Client
	pollClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: defaultTimeout},
		pollClient: &http.Client{Timeout: defaultLongPollTime + 10*time.Second},
	}
}

func isWeixinHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "weixin.qq.com" || strings.HasSuffix(h, ".weixin.qq.com") ||
		h == "wechat.com" || strings.HasSuffix(h, ".wechat.com")
}

func normalizeBaseURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultQRBaseURL, nil
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("无效的微信服务地址: %w", err)
	}
	if u.Scheme != "https" || !isWeixinHost(u.Hostname()) {
		return "", fmt.Errorf("拒绝访问不受信任的微信服务地址: %s", u.Host)
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u.String(), nil
}

func baseInfo() map[string]string {
	return map[string]string{
		"channel_version": ProtocolVersion,
		"bot_agent":       "AntigravityOnFnOs/1.0",
	}
}

func randomWechatUIN() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	n := binary.BigEndian.Uint32(b[:])
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(n), 10)))
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) doJSON(
	ctx context.Context,
	httpClient *http.Client,
	method string,
	baseURL string,
	endpoint string,
	token string,
	authenticated bool,
	payload any,
	out any,
) error {
	normBase, err := normalizeBaseURL(baseURL)
	if err != nil {
		return err
	}
	base, err := url.Parse(normBase)
	if err != nil {
		return err
	}
	rel, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	target := base.ResolveReference(rel)
	if !isWeixinHost(target.Hostname()) {
		return fmt.Errorf("不受信任的微信端点: %s", target.Host)
	}

	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, target.String(), bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("iLink-App-Id", ILinkAppID)
	req.Header.Set("iLink-App-ClientVersion", strconv.Itoa(ILinkClientVersion))
	if authenticated {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("AuthorizationType", "ilink_bot_token")
		req.Header.Set("X-WECHAT-UIN", randomWechatUIN())
		if strings.TrimSpace(token) != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
		}
	} else if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("微信服务返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody)))
	}
	if out != nil && len(rawBody) > 0 {
		if err := json.Unmarshal(rawBody, out); err != nil {
			return fmt.Errorf("解析微信响应失败: %w", err)
		}
	}
	return nil
}

type QRStartResponse struct {
	QRCode           string `json:"qrcode"`
	QRCodeImgContent string `json:"qrcode_img_content"`
	Ret              int    `json:"ret"`
	ErrCode          int    `json:"errcode"`
	ErrMsg           string `json:"errmsg"`
}

func (c *Client) BeginLogin(ctx context.Context) (*QRStartResponse, error) {
	var resp QRStartResponse
	err := c.doJSON(
		ctx,
		c.httpClient,
		http.MethodPost,
		DefaultQRBaseURL,
		"ilink/bot/get_bot_qrcode?bot_type="+url.QueryEscape(DefaultBotType),
		"",
		true,
		map[string]any{"local_token_list": []string{}},
		&resp,
	)
	if err != nil {
		return nil, err
	}
	if resp.Ret != 0 || resp.ErrCode != 0 {
		return nil, fmt.Errorf("微信服务拒绝了二维码申请 (ret=%d errcode=%d %s)", resp.Ret, resp.ErrCode, resp.ErrMsg)
	}
	if strings.TrimSpace(resp.QRCode) == "" || strings.TrimSpace(resp.QRCodeImgContent) == "" {
		return nil, errors.New("微信服务未返回有效的扫码地址")
	}
	return &resp, nil
}

type QRStatusResponse struct {
	Status          string `json:"status"` // wait | scaned | confirmed | expired | scaned_but_redirect | ...
	BotToken        string `json:"bot_token"`
	ILinkBotID      string `json:"ilink_bot_id"`
	ILinkUserID     string `json:"ilink_user_id"`
	BaseURL         string `json:"baseurl"`
	RedirectBaseURL string `json:"redirect_base_url"`
	Ret             int    `json:"ret"`
	ErrCode         int    `json:"errcode"`
}

func (c *Client) PollLogin(ctx context.Context, baseURL, qrcode string) (*QRStatusResponse, error) {
	var resp QRStatusResponse
	err := c.doJSON(
		ctx,
		c.pollClient,
		http.MethodGet,
		baseURL,
		"ilink/bot/get_qrcode_status?qrcode="+url.QueryEscape(qrcode),
		"",
		false,
		nil,
		&resp,
	)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

type rawGetUpdatesResponse struct {
	Ret           int          `json:"ret"`
	ErrCode       int          `json:"errcode"`
	ErrMsg        string       `json:"errmsg"`
	GetUpdatesBuf string       `json:"get_updates_buf"`
	Msgs          []rawMessage `json:"msgs"`
}

type rawMessage struct {
	MessageID    any       `json:"message_id"`
	ClientID     string    `json:"client_id"`
	FromUserID   string    `json:"from_user_id"`
	ToUserID     string    `json:"to_user_id"`
	ContextToken string    `json:"context_token"`
	MessageType  int       `json:"message_type"`
	ItemList     []rawItem `json:"item_list"`
}

type rawItem struct {
	Type      int           `json:"type"`
	TextItem  *rawTextItem  `json:"text_item,omitempty"`
	VoiceItem *rawVoiceItem `json:"voice_item,omitempty"`
	ImageItem *rawImageItem `json:"image_item,omitempty"`
	FileItem  *rawFileItem  `json:"file_item,omitempty"`
}

type rawTextItem struct {
	Text string `json:"text"`
}

type rawVoiceItem struct {
	Text string `json:"text"`
}

type rawMedia struct {
	EncryptQueryParam string `json:"encrypt_query_param"`
	FullURL           string `json:"full_url"`
	AESKey            string `json:"aes_key"`
}

type rawImageItem struct {
	AESKey string    `json:"aeskey"`
	Media  *rawMedia `json:"media,omitempty"`
}

type rawFileItem struct {
	FileName string    `json:"file_name"`
	Media    *rawMedia `json:"media,omitempty"`
}

type UpdatesResult struct {
	NextBuf  string
	Messages []InboundMessage
}

func (c *Client) GetUpdates(ctx context.Context, baseURL, token, buf string) (*UpdatesResult, error) {
	var raw rawGetUpdatesResponse
	err := c.doJSON(
		ctx,
		c.pollClient,
		http.MethodPost,
		baseURL,
		"ilink/bot/getupdates",
		token,
		true,
		map[string]any{
			"get_updates_buf": buf,
			"base_info":       baseInfo(),
		},
		&raw,
	)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return &UpdatesResult{NextBuf: buf}, nil
		}
		return nil, err
	}
	if raw.Ret != 0 || raw.ErrCode != 0 {
		return nil, fmt.Errorf("getupdates 失败 (ret=%d errcode=%d %s)", raw.Ret, raw.ErrCode, raw.ErrMsg)
	}

	nextBuf := raw.GetUpdatesBuf
	if nextBuf == "" {
		nextBuf = buf
	}

	out := &UpdatesResult{NextBuf: nextBuf}
	for _, m := range raw.Msgs {
		from := strings.TrimSpace(m.FromUserID)
		if from == "" {
			continue
		}
		msgID := strings.TrimSpace(fmt.Sprint(m.MessageID))
		if msgID == "" || msgID == "<nil>" {
			msgID = strings.TrimSpace(m.ClientID)
		}
		var textParts []string
		var attachments []InboundMedia
		imgIdx := 0
		for _, item := range m.ItemList {
			if item.Type == 1 && item.TextItem != nil {
				if t := strings.TrimSpace(item.TextItem.Text); t != "" {
					textParts = append(textParts, t)
				}
			}
			if item.Type == 3 && item.VoiceItem != nil {
				if t := strings.TrimSpace(item.VoiceItem.Text); t != "" {
					textParts = append(textParts, t)
				}
			}
			if item.ImageItem != nil && item.ImageItem.Media != nil {
				imgIdx++
				attachments = append(attachments, InboundMedia{
					Kind:              "image",
					Filename:          fmt.Sprintf("wechat-image-%d.jpg", imgIdx),
					EncryptQueryParam: strings.TrimSpace(item.ImageItem.Media.EncryptQueryParam),
					FullURL:           strings.TrimSpace(item.ImageItem.Media.FullURL),
					AESKeyHex:         strings.TrimSpace(item.ImageItem.AESKey),
					AESKeyBase64:      strings.TrimSpace(item.ImageItem.Media.AESKey),
				})
			}
			if item.FileItem != nil && item.FileItem.Media != nil {
				name := strings.TrimSpace(item.FileItem.FileName)
				if name == "" {
					name = "wechat-file"
				}
				attachments = append(attachments, InboundMedia{
					Kind:              "file",
					Filename:          name,
					EncryptQueryParam: strings.TrimSpace(item.FileItem.Media.EncryptQueryParam),
					FullURL:           strings.TrimSpace(item.FileItem.Media.FullURL),
					AESKeyBase64:      strings.TrimSpace(item.FileItem.Media.AESKey),
				})
			}
		}

		out.Messages = append(out.Messages, InboundMessage{
			MessageID:    msgID,
			FromUserID:   from,
			ContextToken: strings.TrimSpace(m.ContextToken),
			Text:         strings.Join(textParts, "\n"),
			Attachments:  attachments,
		})
	}
	return out, nil
}

func (c *Client) SendText(ctx context.Context, baseURL, token, toUserID, contextToken, text string) error {
	toUserID = strings.TrimSpace(toUserID)
	text = strings.TrimSpace(text)
	if toUserID == "" || text == "" {
		return errors.New("缺少接收人或消息内容")
	}

	chunks := SplitText(text, MaxMessageChars)
	for _, chunk := range chunks {
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		msg := map[string]any{
			"from_user_id":  "",
			"to_user_id":    toUserID,
			"client_id":     "agy-wx-" + randomHex(12),
			"message_type":  2,
			"message_state": 2,
			"item_list": []map[string]any{
				{
					"type":      1,
					"text_item": map[string]string{"text": chunk},
				},
			},
		}
		if strings.TrimSpace(contextToken) != "" {
			msg["context_token"] = strings.TrimSpace(contextToken)
		}

		var resp struct {
			Ret     int    `json:"ret"`
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		err := c.doJSON(
			ctx,
			c.httpClient,
			http.MethodPost,
			baseURL,
			"ilink/bot/sendmessage",
			token,
			true,
			map[string]any{
				"msg":       msg,
				"base_info": baseInfo(),
			},
			&resp,
		)
		if err != nil {
			return err
		}
		if resp.Ret != 0 || resp.ErrCode != 0 {
			return fmt.Errorf("微信拒绝发送消息 (ret=%d errcode=%d %s)", resp.Ret, resp.ErrCode, resp.ErrMsg)
		}
	}
	return nil
}

func (c *Client) SendTyping(ctx context.Context, baseURL, token, toUserID, contextToken string, status int) {
	if strings.TrimSpace(toUserID) == "" {
		return
	}
	cfgBody := map[string]any{
		"ilink_user_id": strings.TrimSpace(toUserID),
		"base_info":     baseInfo(),
	}
	if strings.TrimSpace(contextToken) != "" {
		cfgBody["context_token"] = strings.TrimSpace(contextToken)
	}
	var cfgResp struct {
		Ret          int    `json:"ret"`
		TypingTicket string `json:"typing_ticket"`
	}
	if err := c.doJSON(ctx, c.httpClient, http.MethodPost, baseURL, "ilink/bot/getconfig", token, true, cfgBody, &cfgResp); err != nil {
		return
	}
	if cfgResp.Ret != 0 || strings.TrimSpace(cfgResp.TypingTicket) == "" {
		return
	}
	_ = c.doJSON(ctx, c.httpClient, http.MethodPost, baseURL, "ilink/bot/sendtyping", token, true, map[string]any{
		"ilink_user_id": strings.TrimSpace(toUserID),
		"typing_ticket": strings.TrimSpace(cfgResp.TypingTicket),
		"status":        status,
		"base_info":     baseInfo(),
	}, nil)
}

func (c *Client) DownloadMedia(ctx context.Context, media InboundMedia, maxBytes int64) ([]byte, error) {
	var dlURL string
	if media.EncryptQueryParam != "" {
		dlURL = DefaultCDNBaseURL + "/download?encrypted_query_param=" + url.QueryEscape(media.EncryptQueryParam)
	} else if media.FullURL != "" {
		u, err := url.Parse(media.FullURL)
		if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "novac2c.cdn.weixin.qq.com") {
			return nil, errors.New("不受信任的微信附件下载地址")
		}
		dlURL = u.String()
	} else {
		return nil, errors.New("缺少微信附件下载地址")
	}

	key, err := parseWeixinAESKey(media.AESKeyHex, media.AESKeyBase64)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载微信附件失败: HTTP %d", resp.StatusCode)
	}
	ciphertext, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+32))
	if err != nil {
		return nil, err
	}
	return decryptAES128ECB(ciphertext, key)
}

func parseWeixinAESKey(hexKey, b64Key string) ([]byte, error) {
	if len(hexKey) == 32 {
		if b, err := hex.DecodeString(hexKey); err == nil && len(b) == 16 {
			return b, nil
		}
	}
	if b64Key != "" {
		decoded, err := base64.StdEncoding.DecodeString(b64Key)
		if err == nil {
			if len(decoded) == 16 {
				return decoded, nil
			}
			if len(decoded) == 32 {
				if b, err := hex.DecodeString(string(decoded)); err == nil && len(b) == 16 {
					return b, nil
				}
			}
		}
	}
	return nil, errors.New("无效的微信附件 AES 密钥")
}

func decryptAES128ECB(ciphertext, key []byte) ([]byte, error) {
	if len(key) != 16 || len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, errors.New("无效的微信附件加密数据")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(ciphertext))
	for offset := 0; offset < len(ciphertext); offset += aes.BlockSize {
		block.Decrypt(out[offset:offset+aes.BlockSize], ciphertext[offset:offset+aes.BlockSize])
	}
	pad := int(out[len(out)-1])
	if pad <= 0 || pad > aes.BlockSize || pad > len(out) {
		return nil, errors.New("微信附件解密填充无效")
	}
	for i := len(out) - pad; i < len(out); i++ {
		if int(out[i]) != pad {
			return nil, errors.New("微信附件解密校验失败")
		}
	}
	return out[:len(out)-pad], nil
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
