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

func TestNonAdminForbiddenOnPrivilegedEndpoints(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)

	checks := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPut, "/api/settings", `{"http_proxy":"http://evil:8080"}`},
		{http.MethodGet, "/api/qqbot/status", ""},
		{http.MethodPost, "/api/auth/ws-ticket", ""},
		{http.MethodGet, "/api/terminal/ws?mode=shell", ""},
	}
	for _, tc := range checks {
		resp := doUserReq(t, tc.method, ts.URL+tc.path, cookie, "1001", "bob", "false", tc.body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("non-admin %s %s expected 403, got %d", tc.method, tc.path, resp.StatusCode)
		}
	}
}

func TestUploadHardeningLongNamesAndSharedIsolation(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)
	sessA := createSessionAsUser(t, ts.URL, cookie, "1000", "alice", "true", "Upload Test")

	// Gateway users cannot upload to shared bucket.
	sharedUp := uploadFileAsUser(t, ts.URL, cookie, "1000", "alice", "true", "shared", "a.txt", "data")
	_ = sharedUp.Body.Close()
	if sharedUp.StatusCode != http.StatusBadRequest {
		t.Fatalf("gateway upload to shared expected 400, got %d", sharedUp.StatusCode)
	}
	sharedDl := doUserReq(t, http.MethodGet, ts.URL+"/api/uploads/shared/a.txt", cookie, "1000", "alice", "true", "")
	_ = sharedDl.Body.Close()
	if sharedDl.StatusCode != http.StatusNotFound {
		t.Fatalf("gateway download from shared expected 404, got %d", sharedDl.StatusCode)
	}

	// Long filename (>67 chars) uploads and downloads cleanly without 404.
	longName := strings.Repeat("a", 75) + ".txt"
	longResp := uploadFileAsUser(t, ts.URL, cookie, "1000", "alice", "true", sessA.ID, longName, "long-body")
	defer longResp.Body.Close()
	if longResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(longResp.Body)
		t.Fatalf("long upload expected 200, got %d: %s", longResp.StatusCode, string(b))
	}
	var longAtt session.Attachment
	if err := json.NewDecoder(longResp.Body).Decode(&longAtt); err != nil {
		t.Fatalf("decode long att: %v", err)
	}
	dlLong := doUserReq(t, http.MethodGet, ts.URL+longAtt.URL, cookie, "1000", "alice", "true", "")
	dlLongBody, _ := io.ReadAll(dlLong.Body)
	_ = dlLong.Body.Close()
	if dlLong.StatusCode != http.StatusOK || string(dlLongBody) != "long-body" {
		t.Fatalf("long download failed: status=%d body=%q", dlLong.StatusCode, string(dlLongBody))
	}

	// Overlong extension (>80 chars) must not panic.
	extName := "a." + strings.Repeat("x", 85)
	extResp := uploadFileAsUser(t, ts.URL, cookie, "1000", "alice", "true", sessA.ID, extName, "ext-body")
	_ = extResp.Body.Close()
	if extResp.StatusCode != http.StatusOK {
		t.Fatalf("overlong ext upload expected 200, got %d", extResp.StatusCode)
	}

	// HTML and SVG uploads must include nosniff, CSP sandbox, and attachment disposition.
	for _, tc := range []struct {
		name    string
		content string
	}{
		{"evil.html", "<script>alert(1)</script>"},
		{"evil.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`},
		{"plain.txt", "hello"},
	} {
		up := uploadFileAsUser(t, ts.URL, cookie, "1000", "alice", "true", sessA.ID, tc.name, tc.content)
		if up.StatusCode != http.StatusOK {
			_ = up.Body.Close()
			t.Fatalf("upload %s expected 200, got %d", tc.name, up.StatusCode)
		}
		var att session.Attachment
		if err := json.NewDecoder(up.Body).Decode(&att); err != nil {
			_ = up.Body.Close()
			t.Fatalf("decode %s att: %v", tc.name, err)
		}
		_ = up.Body.Close()
		if tc.name == "evil.svg" && att.IsImage {
			t.Fatalf("expected svg attachment to have is_image=false")
		}
		dl := doUserReq(t, http.MethodGet, ts.URL+att.URL, cookie, "1000", "alice", "true", "")
		_ = dl.Body.Close()
		if dl.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s missing nosniff header", tc.name)
		}
		if dl.Header.Get("Content-Security-Policy") == "" {
			t.Fatalf("%s missing CSP header", tc.name)
		}
		if !strings.HasPrefix(dl.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("%s expected attachment Content-Disposition, got %q", tc.name, dl.Header.Get("Content-Disposition"))
		}
	}
}

func TestChangePasswordInvalidatesOldSessions(t *testing.T) {
	_, ts, oldCookie := setupUserTestServer(t, false)

	changeResp := doUserReq(t, http.MethodPost, ts.URL+"/api/auth/change-password", oldCookie, "", "", "", `{"current_password":"secret-password","new_password":"new-secret-password"}`)
	defer changeResp.Body.Close()
	if changeResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(changeResp.Body)
		t.Fatalf("change password expected 200, got %d: %s", changeResp.StatusCode, string(b))
	}
	var newCookie *http.Cookie
	for _, c := range changeResp.Cookies() {
		if c.Value != "" {
			newCookie = c
			break
		}
	}
	if newCookie == nil {
		t.Fatalf("expected fresh session cookie after change-password")
	}

	oldCheck := doUserReq(t, http.MethodGet, ts.URL+"/api/settings", oldCookie, "", "", "", "")
	_ = oldCheck.Body.Close()
	if oldCheck.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected old session invalidated (401), got %d", oldCheck.StatusCode)
	}

	newCheck := doUserReq(t, http.MethodGet, ts.URL+"/api/settings", newCookie, "", "", "", "")
	_ = newCheck.Body.Close()
	if newCheck.StatusCode != http.StatusOK {
		t.Fatalf("expected new session valid (200), got %d", newCheck.StatusCode)
	}
}

func TestLoginRateLimitIgnoresSpoofedXFFWhenUntrusted(t *testing.T) {
	_, ts, _ := setupUserTestServer(t, false)

	for i := 0; i < 10; i++ {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", bytes.NewBufferString(`{"password":"wrong-password"}`))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "1.2.3.1"+string(rune('0'+i)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("login attempt %d: %v", i, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i, resp.StatusCode)
		}
	}

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", bytes.NewBufferString(`{"password":"wrong-password"}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "9.9.9.9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("rate-limited attempt: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 10 failures despite spoofed XFF, got %d", resp.StatusCode)
	}
}

func TestNonAdminForbiddenOnAuthSetupAndSkip(t *testing.T) {
	srv := newTestServer(t)
	srv.SetTrustGatewayHeaders(true)
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	for _, tc := range []struct {
		path string
		body string
	}{
		{"/api/auth/setup", `{"password":"new-password"}`},
		{"/api/auth/skip", `{}`},
	} {
		resp := doUserReq(t, http.MethodPost, ts.URL+tc.path, nil, "1001", "bob", "false", tc.body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("non-admin POST %s expected 403, got %d", tc.path, resp.StatusCode)
		}
	}
	if srv.authMgr.IsInitialized() || srv.authMgr.IsAuthDisabled() {
		t.Fatalf("expected auth state unchanged after non-admin setup/skip attempts")
	}
}
