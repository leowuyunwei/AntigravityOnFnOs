package agy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
)

type PTYOptions struct {
	Mode           string // agy | shell | login
	Workspace      string
	ConversationID string
	Cols           uint16
	Rows           uint16
}

type wsControlMsg struct {
	Type string `json:"type"` // input | resize | ping
	Data string `json:"data,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

// ServePTY attaches a WebSocket connection to an interactive PTY running agy, login flow, or bash.
func (m *Manager) ServePTY(conn *websocket.Conn, opts PTYOptions) error {
	cfg := m.cfgStore.Get()
	cwd := opts.Workspace
	if cwd == "" {
		cwd = cfg.DefaultWorkspace
	}
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		cwd = m.cfgStore.Paths().HomeDir
	}

	shellBin := m.ResolveShell()
	var cmd *exec.Cmd
	switch opts.Mode {
	case "shell":
		cmd = exec.Command(shellBin, "-l")
	case "login":
		bin := m.ResolveBinary()
		if bin != "" {
			loginScript := `
printf '\033[1;36m[Antigravity for fnOS]\033[0m 正在启动无浏览器 OAuth 登录流程...\n'
printf '请点击或复制下方 Google 授权链接到浏览器打开，完成登录后将授权码粘贴回此处并按回车。\n\n'
if "$1" login --help >/dev/null 2>&1; then
  "$1" login --no-browser
  rc=$?
elif "$1" acp --help 2>&1 | grep -q -- '--login'; then
  "$1" acp --login
  rc=$?
else
  exec "$1"
fi
if [ "$rc" -eq 0 ]; then
  printf '\n\033[1;32m[Antigravity for fnOS] 登录成功！现在可以切回「Web 对话」开始使用。\033[0m\n'
else
  printf '\n\033[1;33m[Antigravity for fnOS] 登录未完成（退出码 %s）。可点击右上角「重连」重试，或切换至「TUI」模式手动登录。\033[0m\n' "$rc"
fi
`
			cmd = exec.Command(shellBin, "-c", loginScript, "_", bin)
		} else {
			banner := fmt.Sprintf(`printf "\033[1;33m[Antigravity for fnOS]\033[0m 未检测到 agy，可前往「设置中心」一键安装，或直接在此运行：\n  curl -fsSL https://antigravity.google/cli/install.sh | bash\n\n"; exec %q`, shellBin)
			cmd = exec.Command(shellBin, "-c", banner)
		}
	default:
		bin := m.ResolveBinary()
		if bin != "" {
			args := []string{}
			if opts.ConversationID != "" {
				args = append(args, "--conversation", opts.ConversationID)
			}
			cmd = exec.Command(bin, args...)
		} else {
			// Helpful fallback shell if agy isn't installed yet
			banner := fmt.Sprintf(`printf "\033[1;33m[Antigravity for fnOS]\033[0m 未检测到 agy，可前往「设置中心」一键安装，或直接在此运行：\n  curl -fsSL https://antigravity.google/cli/install.sh | bash\n\n"; exec %q`, shellBin)
			cmd = exec.Command(shellBin, "-c", banner)
		}
	}

	cmd.Dir = cwd
	cmd.Env = m.BuildEnv()

	cols := opts.Cols
	rows := opts.Rows
	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 34
	}

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: rows, Cols: cols})
	if err != nil {
		return fmt.Errorf("failed to start PTY: %w", err)
	}

	var closeOnce sync.Once
	cleanup := func() {
		closeOnce.Do(func() {
			_ = ptmx.Close()
			if cmd.Process != nil {
				// Kill the PTY session process group so child processes don't linger
				pid := cmd.Process.Pid
				_ = syscall.Kill(-pid, syscall.SIGHUP)
				_ = syscall.Kill(-pid, syscall.SIGTERM)
				killTimer := time.AfterFunc(500*time.Millisecond, func() {
					_ = syscall.Kill(-pid, syscall.SIGKILL)
				})
				_ = cmd.Wait()
				killTimer.Stop()
			} else {
				_ = cmd.Wait()
			}
		})
	}
	defer cleanup()

	conn.SetReadLimit(1 << 20)

	var wsWriteMu sync.Mutex
	writeWS := func(msgType int, data []byte) error {
		wsWriteMu.Lock()
		defer wsWriteMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return conn.WriteMessage(msgType, data)
	}

	// Keepalive ping loop
	stopPing := make(chan struct{})
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := writeWS(websocket.PingMessage, nil); err != nil {
					return
				}
			case <-stopPing:
				return
			}
		}
	}()
	defer close(stopPing)

	wsDone := make(chan struct{})

	// PTY -> WebSocket
	ptyDone := make(chan struct{})
	go func() {
		defer close(ptyDone)
		buf := make([]byte, 8192)
		for {
			n, readErr := ptmx.Read(buf)
			if n > 0 {
				if err := writeWS(websocket.BinaryMessage, buf[:n]); err != nil {
					return
				}
			}
			if readErr != nil {
				if readErr != io.EOF && !errors.Is(readErr, syscall.EIO) {
					select {
					case <-wsDone:
					default:
						_ = writeWS(websocket.TextMessage, []byte(fmt.Sprintf("\r\n\x1b[31m[终端已退出: %v]\x1b[0m\r\n", readErr)))
					}
				}
				return
			}
		}
	}()

	// WebSocket -> PTY
	go func() {
		defer close(wsDone)
		for {
			msgType, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if msgType == websocket.TextMessage {
				var ctrl wsControlMsg
				if json.Unmarshal(payload, &ctrl) == nil && ctrl.Type != "" {
					switch ctrl.Type {
					case "resize":
						if ctrl.Cols > 0 && ctrl.Rows > 0 {
							_ = pty.Setsize(ptmx, &pty.Winsize{Rows: ctrl.Rows, Cols: ctrl.Cols})
						}
					case "input":
						_, _ = ptmx.Write([]byte(ctrl.Data))
					case "ping":
						_ = writeWS(websocket.TextMessage, []byte(`{"type":"pong"}`))
					}
					continue
				}
			}
			_, _ = ptmx.Write(payload)
		}
	}()

	select {
	case <-ptyDone:
	case <-wsDone:
	}

	cleanup()
	if opts.Mode == "login" || opts.Mode == "" || opts.Mode == "agy" {
		m.InvalidateAuthCache()
	}

	return nil
}
