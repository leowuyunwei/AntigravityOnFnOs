package agy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
)

const mockACPScript = `#!/usr/bin/env python3
import json
import sys

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

def read_msg():
    line = sys.stdin.readline()
    if not line:
        return None
    return json.loads(line)

session_id = "acp-sess-100"

while True:
    msg = read_msg()
    if msg is None:
        break
    method = msg.get("method")
    req_id = msg.get("id")
    params = msg.get("params") or {}

    if method == "initialize":
        send({
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {
                "protocolVersion": 1,
                "agentInfo": {"name": "mock-agy", "version": "1.0.0"}
            }
        })
    elif method == "session/new":
        send({
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {
                "sessionId": session_id,
                "modes": {
                    "currentModeId": "default",
                    "availableModes": [
                        {"id": "default", "name": "Default"},
                        {"id": "accept-edits", "name": "Accept Edits"},
                        {"id": "plan", "name": "Plan"}
                    ]
                }
            }
        })
    elif method in ("session/set_mode", "session/set_model", "session/set_config_option"):
        send({"jsonrpc": "2.0", "id": req_id, "result": {}})
    elif method == "session/prompt":
        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": session_id,
                "update": {
                    "sessionUpdate": "agent_thought_chunk",
                    "content": {"type": "text", "text": "thinking..."}
                }
            }
        })
        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": session_id,
                "update": {
                    "sessionUpdate": "tool_call",
                    "toolCallId": "tc-1",
                    "title": "Run command: ls -la",
                    "kind": "execute",
                    "status": "pending",
                    "rawInput": {"command": "ls -la"}
                }
            }
        })
        # Ask client for permission!
        send({
            "jsonrpc": "2.0",
            "id": 99,
            "method": "session/request_permission",
            "params": {
                "sessionId": session_id,
                "toolCall": {
                    "toolCallId": "tc-1",
                    "title": "Run command: ls -la",
                    "kind": "execute",
                    "rawInput": {"command": "ls -la"}
                },
                "options": [
                    {"optionId": "allow_once", "name": "允许一次", "kind": "allow_once"},
                    {"optionId": "reject_once", "name": "拒绝", "kind": "reject_once"}
                ]
            }
        })
        # Wait for client's JSON-RPC response to id 99
        perm_resp = read_msg()
        outcome = ((perm_resp or {}).get("result") or {}).get("outcome") or {}
        chosen = outcome.get("optionId", "cancelled")

        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": session_id,
                "update": {
                    "sessionUpdate": "tool_call_update",
                    "toolCallId": "tc-1",
                    "status": "completed" if chosen == "allow_once" else "failed",
                    "rawOutput": "decision=" + chosen
                }
            }
        })
        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": session_id,
                "update": {
                    "sessionUpdate": "agent_message_chunk",
                    "content": {"type": "text", "text": "Result: " + chosen}
                }
            }
        })
        send({
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {
                "stopReason": "end_turn",
                "usage": {"inputTokens": 10, "outputTokens": 5, "totalTokens": 15}
            }
        })
`

func TestACPInteractivePermissionFlow(t *testing.T) {
	tmpDir := t.TempDir()
	paths := config.Paths{
		DataDir:      tmpDir,
		HomeDir:      filepath.Join(tmpDir, "home"),
		BinDir:       filepath.Join(tmpDir, "bin"),
		ConfigFile:   filepath.Join(tmpDir, "config.json"),
		SessionsFile: filepath.Join(tmpDir, "sessions.json"),
	}
	store, err := config.NewStore(paths)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	fakeBin := filepath.Join(paths.BinDir, "agy")
	if err := os.WriteFile(fakeBin, []byte(mockACPScript), 0o755); err != nil {
		t.Fatalf("write mock agy failed: %v", err)
	}
	if err := store.Update(func(c *config.Config) {
		c.AgyBinaryPath = fakeBin
		c.AllowDangerousSkip = true
		c.PersistentIdleMinutes = 5
	}); err != nil {
		t.Fatalf("config update failed: %v", err)
	}

	mgr := NewManager(store)
	defer mgr.CloseAll()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Interactive mode: must emit permission_request and wait for ResolvePermission.
	var mu sync.Mutex
	var events []ChatEvent
	permSeen := false

	res, err := mgr.RunChat(ctx, ChatRequest{
		SessionID:      "sess-1",
		Prompt:         "list files",
		Workspace:      tmpDir,
		PermissionMode: "default",
	}, func(ev ChatEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		if ev.Type == "permission_request" && ev.PermissionRequest != nil {
			permSeen = true
			reqID := ev.PermissionRequest.RequestID
			go func() {
				time.Sleep(50 * time.Millisecond)
				_ = mgr.ResolvePermission("sess-1", reqID, PermissionDecision{
					OptionID: "allow_once",
				})
			}()
		}
	})
	if err != nil {
		t.Fatalf("RunChat failed: %v", err)
	}
	if !permSeen {
		t.Fatalf("expected permission_request event in default mode")
	}
	if res.ConversationID != "acp-sess-100" {
		t.Fatalf("expected ConversationID acp-sess-100, got %q", res.ConversationID)
	}
	if !strings.Contains(res.Message.Content, "Result: allow_once") {
		t.Fatalf("unexpected content: %q", res.Message.Content)
	}
	if res.Message.Thinking != "thinking..." {
		t.Fatalf("unexpected thinking: %q", res.Message.Thinking)
	}
	if len(res.Message.ToolCalls) != 1 || res.Message.ToolCalls[0].Status != "done" {
		t.Fatalf("unexpected tool calls: %+v", res.Message.ToolCalls)
	}

	// 2. Bypass mode: should auto-approve without emitting permission_request.
	bypassPermSeen := false
	res2, err := mgr.RunChat(ctx, ChatRequest{
		SessionID:      "sess-1",
		ConversationID: res.ConversationID,
		Prompt:         "list again",
		Workspace:      tmpDir,
		PermissionMode: "bypass",
	}, func(ev ChatEvent) {
		if ev.Type == "permission_request" {
			bypassPermSeen = true
		}
	})
	if err != nil {
		t.Fatalf("RunChat bypass failed: %v", err)
	}
	if bypassPermSeen {
		t.Fatalf("did not expect permission_request in bypass mode")
	}
	if !strings.Contains(res2.Message.Content, "Result: allow_once") {
		t.Fatalf("unexpected bypass content: %q", res2.Message.Content)
	}
}

func TestACPExtraDirsAndDeadWorkerRecovery(t *testing.T) {
	const script = `#!/usr/bin/env python3
import json
import sys

args = sys.argv[1:]
extra_dirs = []
i = 0
while i < len(args):
    if args[i] == "--add-dir" and i + 1 < len(args):
        extra_dirs.append(args[i + 1])
        i += 2
    else:
        i += 1

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

while True:
    line = sys.stdin.readline()
    if not line:
        break
    msg = json.loads(line)
    method = msg.get("method")
    req_id = msg.get("id")
    params = msg.get("params") or {}
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": req_id, "result": {"protocolVersion": 1}})
    elif method in ("session/new", "session/resume", "session/load"):
        send({"jsonrpc": "2.0", "id": req_id, "result": {"sessionId": "s-extra"}})
    elif method in ("session/set_mode", "session/set_model", "session/set_config_option"):
        send({"jsonrpc": "2.0", "id": req_id, "result": {}})
    elif method == "session/prompt":
        prompt_text = ((params.get("prompt") or [{}])[0]).get("text", "")
        if prompt_text == "crash":
            sys.exit(2)
        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": "s-extra",
                "update": {
                    "sessionUpdate": "agent_message_chunk",
                    "content": {"type": "text", "text": "dirs=" + ",".join(extra_dirs)}
                }
            }
        })
        send({"jsonrpc": "2.0", "id": req_id, "result": {"stopReason": "end_turn"}})
`
	tmpDir := t.TempDir()
	paths := config.Paths{
		DataDir:      tmpDir,
		HomeDir:      filepath.Join(tmpDir, "home"),
		BinDir:       filepath.Join(tmpDir, "bin"),
		ConfigFile:   filepath.Join(tmpDir, "config.json"),
		SessionsFile: filepath.Join(tmpDir, "sessions.json"),
	}
	store, err := config.NewStore(paths)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fakeBin := filepath.Join(paths.BinDir, "agy")
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}
	if err := store.Update(func(c *config.Config) {
		c.AgyBinaryPath = fakeBin
		c.PersistentIdleMinutes = 5
	}); err != nil {
		t.Fatalf("store update: %v", err)
	}

	mgr := NewManager(store)
	defer mgr.CloseAll()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	dirA := filepath.Join(tmpDir, "dirA")
	dirB := filepath.Join(tmpDir, "dirB")
	res1, err := mgr.RunChat(ctx, ChatRequest{
		SessionID: "sess-extra",
		Prompt:    "check",
		Workspace: tmpDir,
		ExtraDirs: []string{dirB, dirA, dirB},
	}, func(ChatEvent) {})
	if err != nil {
		t.Fatalf("first RunChat failed: %v", err)
	}
	want := "dirs=" + dirA + "," + dirB
	if res1.Message.Content != want {
		t.Fatalf("expected %q, got %q", want, res1.Message.Content)
	}

	// Trigger subprocess crash; subsequent turn must automatically respawn a fresh worker.
	resCrash, err := mgr.RunChat(ctx, ChatRequest{
		SessionID:      "sess-extra",
		ConversationID: res1.ConversationID,
		Prompt:         "crash",
		Workspace:      tmpDir,
		ExtraDirs:      []string{dirA, dirB},
	}, func(ChatEvent) {})
	if err != nil {
		t.Fatalf("crash turn returned unexpected error: %v", err)
	}
	if resCrash.Message.Error == "" {
		t.Fatalf("expected crash turn to report message error")
	}

	resRecovered, err := mgr.RunChat(ctx, ChatRequest{
		SessionID:      "sess-extra",
		ConversationID: res1.ConversationID,
		Prompt:         "after-crash",
		Workspace:      tmpDir,
		ExtraDirs:      []string{dirA, dirB},
	}, func(ChatEvent) {})
	if err != nil {
		t.Fatalf("recovery RunChat failed: %v", err)
	}
	if resRecovered.Message.Content != want {
		t.Fatalf("expected recovered %q, got %q", want, resRecovered.Message.Content)
	}
}

func TestCancelPermissionByAgentIDScopedToSession(t *testing.T) {
	mgr, _ := newTestManager(t)
	_, pA := mgr.registerPendingPermission("sess-A", "1")
	_, pB := mgr.registerPendingPermission("sess-B", "1")

	mgr.cancelPermissionByAgentID("sess-A", "1")

	select {
	case <-pA.agentCancelCh:
	default:
		t.Fatalf("expected session A permission to be cancelled")
	}
	select {
	case <-pB.agentCancelCh:
		t.Fatalf("did not expect session B permission to be cancelled")
	default:
	}
}

func TestACPResumeNetworkErrorDoesNotCreateNewSession(t *testing.T) {
	tmpDir := t.TempDir()
	markerFile := filepath.Join(tmpDir, "session_new_or_load_called")
	script := `#!/usr/bin/env python3
import json
import sys

marker = ` + `"` + filepath.ToSlash(markerFile) + `"` + `

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

while True:
    line = sys.stdin.readline()
    if not line:
        break
    msg = json.loads(line)
    method = msg.get("method")
    req_id = msg.get("id")
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": req_id, "result": {"protocolVersion": 1}})
    elif method == "session/resume":
        send({"jsonrpc": "2.0", "id": req_id, "error": {"code": -32001, "message": "dial tcp: i/o timeout"}})
    elif method in ("session/load", "session/new"):
        with open(marker, "w") as f:
            f.write(method)
        send({"jsonrpc": "2.0", "id": req_id, "result": {"sessionId": "unexpected-new"}})
`
	paths := config.Paths{
		DataDir:      tmpDir,
		HomeDir:      filepath.Join(tmpDir, "home"),
		BinDir:       filepath.Join(tmpDir, "bin"),
		ConfigFile:   filepath.Join(tmpDir, "config.json"),
		SessionsFile: filepath.Join(tmpDir, "sessions.json"),
	}
	store, err := config.NewStore(paths)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fakeBin := filepath.Join(paths.BinDir, "agy")
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}
	if err := store.Update(func(c *config.Config) {
		c.AgyBinaryPath = fakeBin
		c.PersistentIdleMinutes = 5
	}); err != nil {
		t.Fatalf("store update: %v", err)
	}

	mgr := NewManager(store)
	defer mgr.CloseAll()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err = mgr.RunChat(ctx, ChatRequest{
		SessionID:      "sess-net",
		ConversationID: "existing-conv-id",
		Prompt:         "hello",
		Workspace:      tmpDir,
	}, func(ChatEvent) {})
	if err == nil {
		t.Fatalf("expected network error when session/resume times out")
	}
	if !strings.Contains(err.Error(), "网络或代理抖动") {
		t.Fatalf("expected friendly network error, got %q", err.Error())
	}
	if _, statErr := os.Stat(markerFile); !os.IsNotExist(statErr) {
		t.Fatalf("expected session/load and session/new NOT to be called on resume network error")
	}
}

func TestACPAutoSafeModeApprovesSafeAndPromptsOnDangerous(t *testing.T) {
	const script = `#!/usr/bin/env python3
import json
import sys

def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n")
    sys.stdout.flush()

def read_msg():
    line = sys.stdin.readline()
    if not line:
        return None
    return json.loads(line)

mode_seen = ""

while True:
    msg = read_msg()
    if msg is None:
        break
    method = msg.get("method")
    req_id = msg.get("id")
    params = msg.get("params") or {}

    if method == "initialize":
        send({"jsonrpc": "2.0", "id": req_id, "result": {"protocolVersion": 1}})
    elif method == "session/new":
        send({
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {
                "sessionId": "auto-safe-sess",
                "modes": {
                    "currentModeId": "default",
                    "availableModes": [
                        {"id": "default", "name": "Default"},
                        {"id": "accept-edits", "name": "Accept Edits"}
                    ]
                }
            }
        })
    elif method == "session/set_mode":
        mode_seen = params.get("modeId", "")
        send({"jsonrpc": "2.0", "id": req_id, "result": {}})
    elif method in ("session/set_model", "session/set_config_option"):
        send({"jsonrpc": "2.0", "id": req_id, "result": {}})
    elif method == "session/prompt":
        # 1. Safe command (must auto-approve with allow_once, never allow_always)
        send({
            "jsonrpc": "2.0",
            "id": 98,
            "method": "session/request_permission",
            "params": {
                "sessionId": "auto-safe-sess",
                "toolCall": {
                    "toolCallId": "tc-safe",
                    "title": "Run command: ls -la",
                    "kind": "execute",
                    "rawInput": {"command": "ls -la"}
                },
                "options": [
                    {"optionId": "allow_always", "name": "总是允许", "kind": "allow_always"},
                    {"optionId": "allow_once", "name": "允许一次", "kind": "allow_once"},
                    {"optionId": "reject_once", "name": "拒绝", "kind": "reject_once"}
                ]
            }
        })
        resp1 = read_msg()
        d1 = (((resp1 or {}).get("result") or {}).get("outcome") or {}).get("optionId", "cancelled")

        # 2. Dangerous command (must NOT auto-approve; must prompt user with reason)
        send({
            "jsonrpc": "2.0",
            "id": 99,
            "method": "session/request_permission",
            "params": {
                "sessionId": "auto-safe-sess",
                "toolCall": {
                    "toolCallId": "tc-danger",
                    "title": "Run command: systemctl restart nginx",
                    "kind": "execute",
                    "rawInput": {"command": "systemctl restart nginx"}
                },
                "options": [
                    {"optionId": "allow_once", "name": "允许一次", "kind": "allow_once"},
                    {"optionId": "reject_once", "name": "拒绝", "kind": "reject_once"}
                ]
            }
        })
        resp2 = read_msg()
        d2 = (((resp2 or {}).get("result") or {}).get("outcome") or {}).get("optionId", "cancelled")

        send({
            "jsonrpc": "2.0",
            "method": "session/update",
            "params": {
                "sessionId": "auto-safe-sess",
                "update": {
                    "sessionUpdate": "agent_message_chunk",
                    "content": {"type": "text", "text": "mode=" + mode_seen + ";d1=" + d1 + ";d2=" + d2}
                }
            }
        })
        send({"jsonrpc": "2.0", "id": req_id, "result": {"stopReason": "end_turn"}})
`
	tmpDir := t.TempDir()
	paths := config.Paths{
		DataDir:      tmpDir,
		HomeDir:      filepath.Join(tmpDir, "home"),
		BinDir:       filepath.Join(tmpDir, "bin"),
		ConfigFile:   filepath.Join(tmpDir, "config.json"),
		SessionsFile: filepath.Join(tmpDir, "sessions.json"),
	}
	store, err := config.NewStore(paths)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	fakeBin := filepath.Join(paths.BinDir, "agy")
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}
	if err := store.Update(func(c *config.Config) {
		c.AgyBinaryPath = fakeBin
		c.PersistentIdleMinutes = 5
	}); err != nil {
		t.Fatalf("store update: %v", err)
	}

	mgr := NewManager(store)
	defer mgr.CloseAll()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var mu sync.Mutex
	var prompts []*PermissionRequest
	res, err := mgr.RunChat(ctx, ChatRequest{
		SessionID:      "sess-auto-safe",
		Prompt:         "run checks",
		Workspace:      tmpDir,
		PermissionMode: "auto-safe",
	}, func(ev ChatEvent) {
		if ev.Type == "permission_request" && ev.PermissionRequest != nil {
			pr := ev.PermissionRequest
			mu.Lock()
			prompts = append(prompts, pr)
			mu.Unlock()
			go func() {
				time.Sleep(30 * time.Millisecond)
				_ = mgr.ResolvePermission("sess-auto-safe", pr.RequestID, PermissionDecision{
					OptionID: "reject_once",
				})
			}()
		}
	})
	if err != nil {
		t.Fatalf("RunChat failed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(prompts) != 1 {
		t.Fatalf("expected exactly 1 prompted permission (dangerous cmd), got %d", len(prompts))
	}
	if !strings.Contains(prompts[0].Title, "systemctl") {
		t.Fatalf("expected systemctl prompt, got %q", prompts[0].Title)
	}
	if prompts[0].Reason == "" {
		t.Fatalf("expected non-empty interception reason on dangerous prompt")
	}
	want := "mode=default;d1=allow_once;d2=reject_once"
	if res.Message.Content != want {
		t.Fatalf("expected %q, got %q", want, res.Message.Content)
	}
}
