package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func doUserReq(t *testing.T, method, url string, cookie *http.Cookie, uid, username, isAdmin, body string) *http.Response {
	t.Helper()
	var bodyReader io.Reader
	if body != "" {
		bodyReader = bytes.NewBufferString(body)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if uid != "" {
		req.Header.Set("X-Trim-Userid", uid)
	}
	if username != "" {
		req.Header.Set("X-Trim-Username", username)
	}
	if isAdmin != "" {
		req.Header.Set("X-Trim-Isadmin", isAdmin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func setupUserTestServer(t *testing.T, trustGateway bool) (*Server, *httptest.Server, *http.Cookie) {
	t.Helper()
	srv := newTestServer(t)
	srv.SetTrustGatewayHeaders(trustGateway)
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
	return srv, ts, cookie
}

func createSessionAsUser(t *testing.T, tsURL string, cookie *http.Cookie, uid, username, isAdmin, title string) session.Session {
	t.Helper()
	resp := doUserReq(t, http.MethodPost, tsURL+"/api/sessions", cookie, uid, username, isAdmin, `{"title":"`+title+`"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("create session as %s expected 201, got %d: %s", username, resp.StatusCode, string(b))
	}
	var sess session.Session
	if err := json.NewDecoder(resp.Body).Decode(&sess); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	return sess
}

func listSessionsAsUser(t *testing.T, tsURL string, cookie *http.Cookie, uid, username, isAdmin string) []session.Summary {
	t.Helper()
	resp := doUserReq(t, http.MethodGet, tsURL+"/api/sessions", cookie, uid, username, isAdmin, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list sessions as %s expected 200, got %d", username, resp.StatusCode)
	}
	var body struct {
		Sessions []session.Summary `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	return body.Sessions
}

func uploadFileAsUser(t *testing.T, tsURL string, cookie *http.Cookie, uid, username, isAdmin, sessionID, filename, content string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("session_id", sessionID); err != nil {
		t.Fatalf("write field: %v", err)
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write([]byte(content)); err != nil {
		t.Fatalf("write file content: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, tsURL+"/api/uploads", &buf)
	if err != nil {
		t.Fatalf("new upload request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(cookie)
	if uid != "" {
		req.Header.Set("X-Trim-Userid", uid)
	}
	if username != "" {
		req.Header.Set("X-Trim-Username", username)
	}
	if isAdmin != "" {
		req.Header.Set("X-Trim-Isadmin", isAdmin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload request: %v", err)
	}
	return resp
}

func TestMultiUserSessionIsolation(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)

	sessA := createSessionAsUser(t, ts.URL, cookie, "1000", "alice", "true", "Alice 会话")
	sessB := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "Bob 会话")
	sessC := createSessionAsUser(t, ts.URL, cookie, "1002", "carol", "true", "Carol 会话")

	if sessA.OwnerID != "1000" || sessA.OwnerUsername != "alice" {
		t.Fatalf("unexpected owner metadata on sessA: %+v", sessA)
	}

	listA := listSessionsAsUser(t, ts.URL, cookie, "1000", "alice", "true")
	listB := listSessionsAsUser(t, ts.URL, cookie, "1001", "bob", "false")
	listC := listSessionsAsUser(t, ts.URL, cookie, "1002", "carol", "true")

	if len(listA) != 1 || listA[0].ID != sessA.ID {
		t.Fatalf("expected Alice to see only her session, got %+v", listA)
	}
	if len(listB) != 1 || listB[0].ID != sessB.ID {
		t.Fatalf("expected Bob to see only his session, got %+v", listB)
	}
	if len(listC) != 1 || listC[0].ID != sessC.ID {
		t.Fatalf("expected Carol to see only her session, got %+v", listC)
	}

	// Cross-user access must return 404 even when the caller is an admin.
	crossChecks := []struct {
		name           string
		callerUID      string
		callerName     string
		callerAdmin    string
		targetSessID   string
	}{
		{"admin A -> user B", "1000", "alice", "true", sessB.ID},
		{"admin A -> admin C", "1000", "alice", "true", sessC.ID},
		{"user B -> admin A", "1001", "bob", "false", sessA.ID},
	}

	for _, tc := range crossChecks {
		endpoints := []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodGet, "/api/sessions/" + tc.targetSessID, ""},
			{http.MethodPatch, "/api/sessions/" + tc.targetSessID, `{"title":"hijack"}`},
			{http.MethodDelete, "/api/sessions/" + tc.targetSessID, ""},
			{http.MethodPost, "/api/sessions/" + tc.targetSessID + "/chat", `{"prompt":"hi"}`},
			{http.MethodGet, "/api/sessions/" + tc.targetSessID + "/stream", ""},
			{http.MethodPost, "/api/sessions/" + tc.targetSessID + "/cancel", `{}`},
			{http.MethodPost, "/api/sessions/" + tc.targetSessID + "/permission", `{"request_id":"perm-1","option_id":"allow_once"}`},
		}
		for _, ep := range endpoints {
			resp := doUserReq(t, ep.method, ts.URL+ep.path, cookie, tc.callerUID, tc.callerName, tc.callerAdmin, ep.body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("%s %s %s expected 404, got %d", tc.name, ep.method, ep.path, resp.StatusCode)
			}
		}
	}
}

func TestLegacyAndBotSessionsAdminOnlyVisibility(t *testing.T) {
	srv, ts, cookie := setupUserTestServer(t, true)

	legacySess, err := srv.sessStore.Create("历史会话", "/vol1", nil, "", "", "default")
	if err != nil {
		t.Fatalf("create legacy session: %v", err)
	}
	botSess, err := srv.sessStore.Create("QQ 会话", "/vol1", nil, "", "", "default")
	if err != nil {
		t.Fatalf("create bot session: %v", err)
	}
	if _, err := srv.sessStore.Update(botSess.ID, func(s *session.Session) { s.Channel = "qq" }); err != nil {
		t.Fatalf("update bot channel: %v", err)
	}

	adminList := listSessionsAsUser(t, ts.URL, cookie, "1000", "alice", "true")
	if len(adminList) != 2 {
		t.Fatalf("expected admin to see both legacy and bot sessions, got %+v", adminList)
	}
	for _, sid := range []string{legacySess.ID, botSess.ID} {
		resp := doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sid, cookie, "1000", "alice", "true", "")
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected admin GET %s to return 200, got %d", sid, resp.StatusCode)
		}
	}

	userList := listSessionsAsUser(t, ts.URL, cookie, "1001", "bob", "false")
	if len(userList) != 0 {
		t.Fatalf("expected non-admin to see no legacy/bot sessions, got %+v", userList)
	}
	for _, sid := range []string{legacySess.ID, botSess.ID} {
		resp := doUserReq(t, http.MethodGet, ts.URL+"/api/sessions/"+sid, cookie, "1001", "bob", "false", "")
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected non-admin GET %s to return 404, got %d", sid, resp.StatusCode)
		}
	}
}

func TestUploadIsolationAcrossUsers(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)
	sessA := createSessionAsUser(t, ts.URL, cookie, "1000", "alice", "true", "Alice Upload")

	// Alice uploads to her own session and can download it.
	upResp := uploadFileAsUser(t, ts.URL, cookie, "1000", "alice", "true", sessA.ID, "note.txt", "secret-note")
	defer upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(upResp.Body)
		t.Fatalf("alice upload expected 200, got %d: %s", upResp.StatusCode, string(b))
	}
	var att session.Attachment
	if err := json.NewDecoder(upResp.Body).Decode(&att); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}

	dlA := doUserReq(t, http.MethodGet, ts.URL+att.URL, cookie, "1000", "alice", "true", "")
	dlABody, _ := io.ReadAll(dlA.Body)
	_ = dlA.Body.Close()
	if dlA.StatusCode != http.StatusOK || string(dlABody) != "secret-note" {
		t.Fatalf("alice download failed: status=%d body=%q", dlA.StatusCode, string(dlABody))
	}

	// Bob cannot upload to or download from Alice's session.
	upB := uploadFileAsUser(t, ts.URL, cookie, "1001", "bob", "false", sessA.ID, "evil.txt", "x")
	_ = upB.Body.Close()
	if upB.StatusCode != http.StatusNotFound {
		t.Fatalf("bob upload to alice session expected 404, got %d", upB.StatusCode)
	}

	dlB := doUserReq(t, http.MethodGet, ts.URL+att.URL, cookie, "1001", "bob", "false", "")
	_ = dlB.Body.Close()
	if dlB.StatusCode != http.StatusNotFound {
		t.Fatalf("bob download from alice session expected 404, got %d", dlB.StatusCode)
	}
}

func TestGatewayHeadersIgnoredWhenUntrusted(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, false)

	stResp := doUserReq(t, http.MethodGet, ts.URL+"/api/auth/status", cookie, "1000", "spoof", "false", "")
	defer stResp.Body.Close()
	var st struct {
		User RequestUser `json:"user"`
	}
	if err := json.NewDecoder(stResp.Body).Decode(&st); err != nil {
		t.Fatalf("decode auth status: %v", err)
	}
	if st.User.FromGateway {
		t.Fatalf("expected from_gateway=false when headers untrusted, got %+v", st.User)
	}

	sessA := createSessionAsUser(t, ts.URL, cookie, "1000", "alice", "true", "S1")
	_ = createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "S2")
	list := listSessionsAsUser(t, ts.URL, cookie, "9999", "other", "false")
	if len(list) != 2 {
		t.Fatalf("expected both sessions visible when untrusted, got %+v", list)
	}
	if sessA.OwnerID != "" {
		t.Fatalf("expected empty owner_id when untrusted, got %q", sessA.OwnerID)
	}
}

func TestAuthStatusAndAgyStatusUserContext(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)

	// Verify UTF-8 percent-encoded username decoding.
	stResp := doUserReq(t, http.MethodGet, ts.URL+"/api/auth/status", cookie, "1008", "%E5%B0%8F%E6%98%8E", "true", "")
	defer stResp.Body.Close()
	if stResp.StatusCode != http.StatusOK {
		t.Fatalf("auth status expected 200, got %d", stResp.StatusCode)
	}
	var st struct {
		Authenticated bool        `json:"authenticated"`
		User          RequestUser `json:"user"`
	}
	if err := json.NewDecoder(stResp.Body).Decode(&st); err != nil {
		t.Fatalf("decode auth status: %v", err)
	}
	if !st.Authenticated || !st.User.FromGateway || st.User.ID != "1008" || st.User.UID != "1008" ||
		st.User.Username != "小明" || !st.User.IsAdmin {
		t.Fatalf("unexpected auth status user context: %+v", st)
	}

	// Non-admin user receives from_gateway=true and is_admin=false.
	stResp2 := doUserReq(t, http.MethodGet, ts.URL+"/api/auth/status", cookie, "1009", "guest+1", "0", "")
	defer stResp2.Body.Close()
	st = struct {
		Authenticated bool        `json:"authenticated"`
		User          RequestUser `json:"user"`
	}{}
	if err := json.NewDecoder(stResp2.Body).Decode(&st); err != nil {
		t.Fatalf("decode second auth status: %v", err)
	}
	if !st.User.FromGateway || st.User.ID != "1009" || st.User.Username != "guest+1" || st.User.IsAdmin {
		t.Fatalf("unexpected non-admin user context: %+v", st.User)
	}

	// /api/agy/status should respond cleanly under gateway user context.
	agyResp := doUserReq(t, http.MethodGet, ts.URL+"/api/agy/status", cookie, "1009", "guest+1", "false", "")
	bodyBytes, _ := io.ReadAll(agyResp.Body)
	_ = agyResp.Body.Close()
	if agyResp.StatusCode != http.StatusOK || !strings.Contains(string(bodyBytes), `"installed"`) {
		t.Fatalf("unexpected agy status response: %d %s", agyResp.StatusCode, string(bodyBytes))
	}
}
