package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

type sseFrame struct {
	Comment string
	Event   string
	Data    string
}

func readSSEFramesUntil(t *testing.T, r io.Reader, stop func(sseFrame) bool) []sseFrame {
	t.Helper()
	br := bufio.NewReader(r)
	var frames []sseFrame
	var cur sseFrame
	var dataLines []string
	flush := func() bool {
		if cur.Comment == "" && cur.Event == "" && len(dataLines) == 0 {
			return false
		}
		if len(dataLines) > 0 {
			cur.Data = strings.Join(dataLines, "\n")
		}
		frames = append(frames, cur)
		f := cur
		cur = sseFrame{}
		dataLines = nil
		return stop != nil && stop(f)
	}

	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				if flush() {
					return frames
				}
			} else if strings.HasPrefix(line, ":") {
				cur.Comment = strings.TrimSpace(strings.TrimPrefix(line, ":"))
			} else if strings.HasPrefix(line, "event:") {
				cur.Event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				dataLines = append(dataLines, strings.TrimPrefix(line, "data:"))
				if len(dataLines[len(dataLines)-1]) > 0 && dataLines[len(dataLines)-1][0] == ' ' {
					dataLines[len(dataLines)-1] = dataLines[len(dataLines)-1][1:]
				}
			}
		}
		if err != nil {
			flush()
			return frames
		}
	}
}

func setupAuthedTestServer(t *testing.T) (*Server, *httptest.Server, *http.Cookie, string) {
	t.Helper()
	srv := newTestServer(t)
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	resp, err := http.Post(ts.URL+"/api/auth/setup", "application/json", bytes.NewBufferString(`{"password":"secret-password"}`))
	if err != nil {
		t.Fatalf("setup auth: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("setup auth status %d", resp.StatusCode)
	}
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Value != "" {
			cookie = c
			break
		}
	}
	if cookie == nil {
		t.Fatalf("expected auth cookie")
	}

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions", bytes.NewBufferString(`{"title":"测试"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	sResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sResp.Body.Close()
	if sResp.StatusCode != http.StatusCreated {
		t.Fatalf("create session status %d", sResp.StatusCode)
	}
	var sess session.Session
	if err := json.NewDecoder(sResp.Body).Decode(&sess); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	return srv, ts, cookie, sess.ID
}

func postJSON(t *testing.T, url string, cookie *http.Cookie, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func getWithCookie(t *testing.T, url string, cookie *http.Cookie) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	return resp
}

func waitForRunInactive(t *testing.T, srv *Server, sessionID string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !srv.runMgr.IsRunning(sessionID) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for session %s run to finish", sessionID)
}

func TestSessionChatSSEHeartbeat(t *testing.T) {
	srv, ts, cookie, sessID := setupAuthedTestServer(t)
	srv.sseHeartbeat = 20 * time.Millisecond
	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		time.Sleep(90 * time.Millisecond)
		emit(agy.ChatEvent{Type: "text", Delta: "after-silence"})
		emit(agy.ChatEvent{Type: "done", ConversationID: "conv-1"})
		return &agy.ChatResult{
			ConversationID: "conv-1",
			Message:        session.Message{Role: "assistant", Content: "after-silence"},
		}, nil
	}

	resp := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/chat", cookie, `{"prompt":"hi"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	frames := readSSEFramesUntil(t, resp.Body, nil)
	var gotConnected, gotPing, gotSnapshot, gotText, gotDone bool
	for _, f := range frames {
		if f.Comment == "connected" {
			gotConnected = true
		}
		if f.Comment == "ping" {
			gotPing = true
		}
		if f.Event == "snapshot" {
			gotSnapshot = true
		}
		if f.Event == "text" && strings.Contains(f.Data, "after-silence") {
			gotText = true
		}
		if f.Event == "done" {
			gotDone = true
		}
	}
	if !gotConnected || !gotPing || !gotSnapshot || !gotText || !gotDone {
		t.Fatalf("missing expected SSE frames (connected=%v ping=%v snapshot=%v text=%v done=%v): %+v",
			gotConnected, gotPing, gotSnapshot, gotText, gotDone, frames)
	}
}

func TestSessionChatDisconnectDoesNotCancelBackgroundRun(t *testing.T) {
	srv, ts, cookie, sessID := setupAuthedTestServer(t)
	started := make(chan struct{})
	release := make(chan struct{})
	runnerCtxErrCh := make(chan error, 1)

	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		close(started)
		<-release
		runnerCtxErrCh <- ctx.Err()
		emit(agy.ChatEvent{Type: "text", Delta: "finished-after-disconnect"})
		return &agy.ChatResult{
			ConversationID: "conv-bg",
			Message:        session.Message{Role: "assistant", Content: "finished-after-disconnect"},
		}, nil
	}

	reqCtx, cancelReq := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodPost, ts.URL+"/api/sessions/"+sessID+"/chat", bytes.NewBufferString(`{"prompt":"long task"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST chat: %v", err)
	}
	<-started
	readSSEFramesUntil(t, resp.Body, func(f sseFrame) bool { return f.Event == "snapshot" })

	// Simulate FN Connect / mobile disconnect.
	cancelReq()
	_ = resp.Body.Close()
	time.Sleep(40 * time.Millisecond)

	if !srv.runMgr.IsRunning(sessID) {
		t.Fatalf("expected background run to remain active after HTTP disconnect")
	}

	close(release)
	if err := <-runnerCtxErrCh; err != nil {
		t.Fatalf("expected background runner ctx to remain active, got %v", err)
	}
	waitForRunInactive(t, srv, sessID)

	sess, err := srv.sessStore.Get(sessID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if len(sess.Messages) != 2 || sess.Messages[1].Content != "finished-after-disconnect" {
		t.Fatalf("expected final assistant message persisted, got %+v", sess.Messages)
	}
	if sess.ConversationID != "conv-bg" {
		t.Fatalf("expected conversation_id conv-bg, got %q", sess.ConversationID)
	}
}

func TestSessionStreamReconnectSnapshotAndLiveEvents(t *testing.T) {
	srv, ts, cookie, sessID := setupAuthedTestServer(t)
	midway := make(chan struct{})
	proceed := make(chan struct{})

	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		emit(agy.ChatEvent{Type: "thinking", Delta: "plan "})
		emit(agy.ChatEvent{Type: "text", Delta: "hello "})
		emit(agy.ChatEvent{Type: "tool_call", ToolCall: &session.ToolCall{ID: "t1", Name: "run_cmd", Status: "running"}})
		emit(agy.ChatEvent{Type: "permission_request", PermissionRequest: &agy.PermissionRequest{
			RequestID: "p1",
			SessionID: req.SessionID,
			Title:     "Run ls",
			Options:   []agy.PermissionOption{{OptionID: "allow_once", Name: "Allow", Kind: "allow_once"}},
		}})
		close(midway)
		<-proceed
		emit(agy.ChatEvent{Type: "permission_resolved", PermissionRequest: &agy.PermissionRequest{RequestID: "p1", SessionID: req.SessionID}})
		emit(agy.ChatEvent{Type: "text", Delta: "world"})
		return &agy.ChatResult{
			ConversationID: "conv-reconnect",
			Message:        session.Message{Role: "assistant", Content: "hello world", Thinking: "plan "},
		}, nil
	}

	reqCtx, cancelReq := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodPost, ts.URL+"/api/sessions/"+sessID+"/chat", bytes.NewBufferString(`{"prompt":"test"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	resp1, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST chat: %v", err)
	}
	<-midway
	readSSEFramesUntil(t, resp1.Body, func(f sseFrame) bool { return f.Event == "permission_request" })
	cancelReq()
	_ = resp1.Body.Close()

	// Reconnect on GET /stream
	resp2 := getWithCookie(t, ts.URL+"/api/sessions/"+sessID+"/stream", cookie)
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on stream, got %d", resp2.StatusCode)
	}

	snapFrames := readSSEFramesUntil(t, resp2.Body, func(f sseFrame) bool { return f.Event == "snapshot" })
	var snapEv runStreamEvent
	foundSnap := false
	for _, f := range snapFrames {
		if f.Event == "snapshot" {
			if err := json.Unmarshal([]byte(f.Data), &snapEv); err != nil {
				t.Fatalf("unmarshal snapshot: %v", err)
			}
			foundSnap = true
		}
	}
	if !foundSnap || snapEv.Snapshot == nil {
		t.Fatalf("expected snapshot frame on reconnect, got %+v", snapFrames)
	}
	snap := snapEv.Snapshot
	if snap.Content != "hello " || snap.Thinking != "plan " || len(snap.ToolCalls) != 1 ||
		len(snap.PendingPerms) != 1 || snap.PendingPerms[0].RequestID != "p1" {
		t.Fatalf("unexpected snapshot state: %+v", snap)
	}

	close(proceed)
	liveFrames := readSSEFramesUntil(t, resp2.Body, func(f sseFrame) bool { return f.Event == "done" })
	var gotPermResolved, gotWorld, gotDone bool
	for _, f := range liveFrames {
		if f.Event == "permission_resolved" {
			gotPermResolved = true
		}
		if f.Event == "text" && strings.Contains(f.Data, "world") {
			gotWorld = true
		}
		if f.Event == "done" {
			gotDone = true
		}
	}
	if !gotPermResolved || !gotWorld || !gotDone {
		t.Fatalf("missing live events after reconnect (permResolved=%v world=%v done=%v): %+v",
			gotPermResolved, gotWorld, gotDone, liveFrames)
	}
	waitForRunInactive(t, srv, sessID)

	sess, err := srv.sessStore.Get(sessID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if len(sess.Messages) != 2 || sess.Messages[1].Content != "hello world" {
		t.Fatalf("expected persisted hello world, got %+v", sess.Messages)
	}
}

func TestSessionStreamWhenIdleReturnsDoneImmediately(t *testing.T) {
	_, ts, cookie, sessID := setupAuthedTestServer(t)
	resp := getWithCookie(t, ts.URL+"/api/sessions/"+sessID+"/stream", cookie)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	frames := readSSEFramesUntil(t, resp.Body, nil)
	gotDone := false
	for _, f := range frames {
		if f.Event == "done" {
			gotDone = true
		}
	}
	if !gotDone {
		t.Fatalf("expected immediate done frame, got %+v", frames)
	}
}

func TestSessionCancelStopsBackgroundRun(t *testing.T) {
	srv, ts, cookie, sessID := setupAuthedTestServer(t)
	started := make(chan struct{})
	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}

	resp := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/chat", cookie, `{"prompt":"hang"}`)
	defer resp.Body.Close()
	<-started

	cResp := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/cancel", cookie, `{}`)
	defer cResp.Body.Close()
	if cResp.StatusCode != http.StatusOK {
		t.Fatalf("cancel expected 200, got %d", cResp.StatusCode)
	}
	var cancelRes struct {
		OK        bool `json:"ok"`
		Cancelled bool `json:"cancelled"`
	}
	if err := json.NewDecoder(cResp.Body).Decode(&cancelRes); err != nil {
		t.Fatalf("decode cancel response: %v", err)
	}
	if !cancelRes.OK || !cancelRes.Cancelled {
		t.Fatalf("expected cancelled=true, got %+v", cancelRes)
	}

	frames := readSSEFramesUntil(t, resp.Body, func(f sseFrame) bool { return f.Event == "done" })
	gotDone := false
	for _, f := range frames {
		if f.Event == "done" {
			gotDone = true
		}
	}
	if !gotDone {
		t.Fatalf("expected done frame after cancel, got %+v", frames)
	}
	waitForRunInactive(t, srv, sessID)

	sess, err := srv.sessStore.Get(sessID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if len(sess.Messages) != 2 || sess.Messages[1].Error != "已停止生成" {
		t.Fatalf("expected persisted cancellation message, got %+v", sess.Messages)
	}

	cResp2 := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/cancel", cookie, `{}`)
	defer cResp2.Body.Close()
	cancelRes = struct {
		OK        bool `json:"ok"`
		Cancelled bool `json:"cancelled"`
	}{}
	if err := json.NewDecoder(cResp2.Body).Decode(&cancelRes); err != nil {
		t.Fatalf("decode second cancel response: %v", err)
	}
	if cancelRes.Cancelled {
		t.Fatalf("expected cancelled=false on idle session, got %+v", cancelRes)
	}
}

func TestSessionChatConcurrentReturns409(t *testing.T) {
	srv, ts, cookie, sessID := setupAuthedTestServer(t)
	started := make(chan struct{})
	release := make(chan struct{})
	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		close(started)
		<-release
		return &agy.ChatResult{Message: session.Message{Role: "assistant", Content: "ok"}}, nil
	}

	resp1 := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/chat", cookie, `{"prompt":"first"}`)
	defer resp1.Body.Close()
	<-started

	resp2 := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/chat", cookie, `{"prompt":"second"}`)
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for concurrent chat, got %d", resp2.StatusCode)
	}

	close(release)
	readSSEFramesUntil(t, resp1.Body, func(f sseFrame) bool { return f.Event == "done" })
	waitForRunInactive(t, srv, sessID)

	sess, err := srv.sessStore.Get(sessID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if len(sess.Messages) != 2 {
		t.Fatalf("expected 2 messages (no duplicate user message), got %+v", sess.Messages)
	}
}

func TestSessionListAndGetReflectActiveRun(t *testing.T) {
	srv, ts, cookie, sessID := setupAuthedTestServer(t)
	started := make(chan struct{})
	release := make(chan struct{})
	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		close(started)
		<-release
		return &agy.ChatResult{Message: session.Message{Role: "assistant", Content: "done"}}, nil
	}

	resp := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/chat", cookie, `{"prompt":"work"}`)
	defer resp.Body.Close()
	<-started

	// Check active state in list and detail endpoints.
	listResp := getWithCookie(t, ts.URL+"/api/sessions", cookie)
	var listBody struct {
		Sessions []session.Summary `json:"sessions"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	_ = listResp.Body.Close()
	if len(listBody.Sessions) != 1 || !listBody.Sessions[0].Running {
		t.Fatalf("expected running=true in session list, got %+v", listBody.Sessions)
	}

	detailResp := getWithCookie(t, ts.URL+"/api/sessions/"+sessID, cookie)
	var detailBody sessionDetailResponse
	if err := json.NewDecoder(detailResp.Body).Decode(&detailBody); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	_ = detailResp.Body.Close()
	if detailBody.ActiveRun == nil || detailBody.ActiveRun.Status != "running" {
		t.Fatalf("expected active_run running, got %+v", detailBody.ActiveRun)
	}

	close(release)
	readSSEFramesUntil(t, resp.Body, func(f sseFrame) bool { return f.Event == "done" })
	waitForRunInactive(t, srv, sessID)

	listResp2 := getWithCookie(t, ts.URL+"/api/sessions", cookie)
	listBody.Sessions = nil
	if err := json.NewDecoder(listResp2.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode list after finish: %v", err)
	}
	_ = listResp2.Body.Close()
	if len(listBody.Sessions) != 1 || listBody.Sessions[0].Running {
		t.Fatalf("expected running=false after finish, got %+v", listBody.Sessions)
	}

	detailResp2 := getWithCookie(t, ts.URL+"/api/sessions/"+sessID, cookie)
	detailBody = sessionDetailResponse{}
	if err := json.NewDecoder(detailResp2.Body).Decode(&detailBody); err != nil {
		t.Fatalf("decode detail after finish: %v", err)
	}
	_ = detailResp2.Body.Close()
	if detailBody.ActiveRun != nil {
		t.Fatalf("expected active_run nil after finish, got %+v", detailBody.ActiveRun)
	}
}

func TestDeleteSessionCancelsActiveRun(t *testing.T) {
	srv, ts, cookie, sessID := setupAuthedTestServer(t)
	started := make(chan struct{})
	canceled := make(chan struct{})
	srv.chatRunner = func(ctx context.Context, req agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}

	resp := postJSON(t, ts.URL+"/api/sessions/"+sessID+"/chat", cookie, `{"prompt":"delete-me"}`)
	defer resp.Body.Close()
	<-started

	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/sessions/"+sessID, nil)
	req.AddCookie(cookie)
	delResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE session: %v", err)
	}
	defer delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on DELETE, got %d", delResp.StatusCode)
	}

	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected DELETE session to cancel active run")
	}
	waitForRunInactive(t, srv, sessID)
}
