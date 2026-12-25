package agy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
)

func newTestManager(t *testing.T) (*Manager, string) {
	t.Helper()
	tmp := t.TempDir()
	paths := config.Paths{
		DataDir:      tmp,
		HomeDir:      filepath.Join(tmp, "home"),
		BinDir:       filepath.Join(tmp, "bin"),
		ConfigFile:   filepath.Join(tmp, "config.json"),
		SessionsFile: filepath.Join(tmp, "sessions.json"),
	}
	store, err := config.NewStore(paths)
	if err != nil {
		t.Fatalf("config.NewStore failed: %v", err)
	}
	return NewManager(store), store.Paths().HomeDir
}

func TestBuildEnvForcesFileTokenStorage(t *testing.T) {
	mgr, _ := newTestManager(t)
	env := mgr.BuildEnv()
	foundCLI := false
	foundACP := false
	for _, kv := range env {
		if kv == "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1" {
			foundCLI = true
		}
		if kv == "AGY_ACP_FORCE_FILE_STORAGE=1" {
			foundACP = true
		}
	}
	if !foundCLI || !foundACP {
		t.Fatalf("expected file token storage env vars to be set (cli=%v, acp=%v)", foundCLI, foundACP)
	}
}

func TestHasCredentialFilesIgnoresNonTokenFiles(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")

	mgr, homeDir := newTestManager(t)
	cliDir := filepath.Join(homeDir, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(filepath.Join(cliDir, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "installation_id"), []byte("abc123"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "cache", "acp-auth-state.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if mgr.hasCredentialFiles(homeDir) {
		t.Fatalf("expected hasCredentialFiles=false when only settings/cache/installation_id exist")
	}

	// 0-byte unified session file must not be treated as authenticated
	unifiedSessionPath := filepath.Join(cliDir, "antigravity-oauth-token-unified-session")
	if err := os.WriteFile(unifiedSessionPath, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	if mgr.hasCredentialFiles(homeDir) {
		t.Fatalf("expected hasCredentialFiles=false when only 0-byte unified session file exists")
	}

	// Non-empty unified token file used by agy v1.6+ must be recognized
	unifiedTokenPath := filepath.Join(cliDir, "antigravity-oauth-token-unified")
	if err := os.WriteFile(unifiedTokenPath, []byte(`{"access_token":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !mgr.hasCredentialFiles(homeDir) {
		t.Fatalf("expected hasCredentialFiles=true when antigravity-oauth-token-unified exists")
	}

	if err := os.Remove(unifiedTokenPath); err != nil {
		t.Fatal(err)
	}
	tokenPath := filepath.Join(cliDir, "antigravity-oauth-token")
	if err := os.WriteFile(tokenPath, []byte(`{"access_token":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !mgr.hasCredentialFiles(homeDir) {
		t.Fatalf("expected hasCredentialFiles=true when antigravity-oauth-token exists")
	}
}

func TestCheckAuthenticatedUsesLoginStatusWithFallback(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")

	mgr, homeDir := newTestManager(t)
	binDir := t.TempDir()

	writeScript := func(name, body string) string {
		p := filepath.Join(binDir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. `agy login --status` exits 0 => authenticated
	okBin := writeScript("agy-ok", `exit 0`)
	if !mgr.checkAuthenticated(context.Background(), okBin, homeDir) {
		t.Fatalf("expected authenticated=true when agy login --status exits 0")
	}

	// 2. `agy login --status` exits 1 => unauthenticated even if a stale token file exists
	cliDir := filepath.Join(homeDir, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "antigravity-oauth-token"), []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	unauthBin := writeScript("agy-unauth", `echo "Not signed in" >&2; exit 1`)
	if mgr.checkAuthenticated(context.Background(), unauthBin, homeDir) {
		t.Fatalf("expected authenticated=false when agy login --status exits 1")
	}

	// 3. Older CLI without `login` subcommand => falls back to strict token file check
	legacyBin := writeScript("agy-legacy", `echo 'Error: unknown command "login" for "agy"' >&2; exit 1`)
	if !mgr.checkAuthenticated(context.Background(), legacyBin, homeDir) {
		t.Fatalf("expected legacy CLI fallback to detect antigravity-oauth-token")
	}

	// 4. Transient network/proxy errors must fall back to local unified token file
	if err := os.Remove(filepath.Join(cliDir, "antigravity-oauth-token")); err != nil {
		t.Fatal(err)
	}
	unifiedPath := filepath.Join(cliDir, "antigravity-oauth-token-unified")
	if err := os.WriteFile(unifiedPath, []byte(`{"access_token":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	proxyErrBin := writeScript("agy-proxy-err", `echo 'Error: could not verify saved credentials: Post "https://oauth2.googleapis.com/token": proxyconnect tcp: dial tcp 127.0.0.1:1: connect: connection refused' >&2; exit 1`)
	if !mgr.checkAuthenticated(context.Background(), proxyErrBin, homeDir) {
		t.Fatalf("expected transient proxyconnect error to fall back to unified token file")
	}

	eofErrBin := writeScript("agy-eof-err", `echo 'Post "https://oauth2.googleapis.com/token": EOF' >&2; exit 1`)
	if !mgr.checkAuthenticated(context.Background(), eofErrBin, homeDir) {
		t.Fatalf("expected transient EOF error to fall back to unified token file")
	}

	timeoutErrBin := writeScript("agy-timeout-err", `echo 'context deadline exceeded (Client.Timeout exceeded while awaiting headers)' >&2; exit 1`)
	if !mgr.checkAuthenticated(context.Background(), timeoutErrBin, homeDir) {
		t.Fatalf("expected transient timeout error to fall back to unified token file")
	}

	// 5. Permanent revocation must still return false even if unified token file exists
	revokedBin := writeScript("agy-revoked", `echo 'Error: could not verify saved credentials: oauth2: "invalid_grant" "Token has been expired or revoked."' >&2; exit 1`)
	if mgr.checkAuthenticated(context.Background(), revokedBin, homeDir) {
		t.Fatalf("expected invalid_grant / revoked error to return authenticated=false")
	}

	// 6. Without local token file, transient network error falls back to false
	if err := os.Remove(unifiedPath); err != nil {
		t.Fatal(err)
	}
	if mgr.checkAuthenticated(context.Background(), proxyErrBin, homeDir) {
		t.Fatalf("expected transient proxy error with no local token file to return false")
	}
}

func TestGetStatusAuthAndVersionCaching(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")

	mgr, homeDir := newTestManager(t)
	cliDir := filepath.Join(homeDir, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	unifiedPath := filepath.Join(cliDir, "antigravity-oauth-token-unified")
	if err := os.WriteFile(unifiedPath, []byte(`{"access_token":"tok"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	counterFile := filepath.Join(t.TempDir(), "calls.log")
	fakeBin := filepath.Join(mgr.cfgStore.Paths().BinDir, "agy")
	script := "#!/bin/sh\necho \"$*\" >> '" + counterFile + "'\n" +
		"if [ \"$1\" = \"--version\" ]; then echo \"1.6.4\"; exit 0; fi\n" +
		"if [ \"$1\" = \"login\" ] && [ \"$2\" = \"--status\" ]; then echo \"Signed in\"; exit 0; fi\n" +
		"exit 1\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := mgr.cfgStore.Update(func(c *config.Config) {
		c.AgyBinaryPath = fakeBin
		c.HTTPProxy = "http://127.0.0.1:1"
	}); err != nil {
		t.Fatal(err)
	}

	countCalls := func() (loginCalls, verCalls int) {
		data, err := os.ReadFile(counterFile)
		if err != nil {
			return 0, 0
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if line == "login --status" {
				loginCalls++
			} else if line == "--version" {
				verCalls++
			}
		}
		return loginCalls, verCalls
	}

	st1 := mgr.GetStatusWithRefresh(context.Background(), false)
	if !st1.Authenticated || st1.Version != "1.6.4" {
		t.Fatalf("unexpected initial status: %+v", st1)
	}
	st2 := mgr.GetStatusWithRefresh(context.Background(), false)
	if !st2.Authenticated || st2.Version != "1.6.4" {
		t.Fatalf("unexpected cached status: %+v", st2)
	}
	lc, vc := countCalls()
	if lc != 1 || vc != 1 {
		t.Fatalf("expected cached calls (login=1, version=1), got (login=%d, version=%d)", lc, vc)
	}

	// forceRefresh bypasses cache
	_ = mgr.GetStatusWithRefresh(context.Background(), true)
	lc, vc = countCalls()
	if lc != 2 || vc != 2 {
		t.Fatalf("expected forceRefresh to re-run checks (login=2, version=2), got (login=%d, version=%d)", lc, vc)
	}

	// InvalidateAuthCache clears both auth and version caches
	mgr.InvalidateAuthCache()
	_ = mgr.GetStatusWithRefresh(context.Background(), false)
	lc, vc = countCalls()
	if lc != 3 || vc != 3 {
		t.Fatalf("expected InvalidateAuthCache to re-run checks (login=3, version=3), got (login=%d, version=%d)", lc, vc)
	}

	// Removing unified token file invalidates positive auth cache immediately
	if err := os.Remove(unifiedPath); err != nil {
		t.Fatal(err)
	}
	_ = mgr.GetStatusWithRefresh(context.Background(), false)
	lc, vc = countCalls()
	if lc != 4 || vc != 3 {
		t.Fatalf("expected token deletion to re-check auth only (login=4, version=3), got (login=%d, version=%d)", lc, vc)
	}
}

func TestACPNetworkVsAuthErrorClassification(t *testing.T) {
	eofErr := &rpcError{Code: -32000, Message: `Post "https://oauth2.googleapis.com/token": EOF`}
	if !isACPNetworkError(eofErr) {
		t.Fatalf("expected -32000 EOF to be classified as network error")
	}
	if isACPAuthError(eofErr) {
		t.Fatalf("did not expect -32000 EOF to be classified as auth error")
	}
	netMsg := formatACPNetworkError(eofErr).Error()
	if !strings.Contains(netMsg, "网络或代理抖动") || strings.Contains(netMsg, "尚未登录") {
		t.Fatalf("unexpected formatted network error: %s", netMsg)
	}

	proxyErr := &rpcError{Code: -32000, Message: "proxyconnect tcp: dial tcp 127.0.0.1:7890: connection refused"}
	if !isACPNetworkError(proxyErr) || isACPAuthError(proxyErr) {
		t.Fatalf("expected proxyconnect error to be classified as network error only")
	}

	authErr := &rpcError{Code: -32000, Message: "Authentication required"}
	if isACPNetworkError(authErr) {
		t.Fatalf("did not expect Authentication required to be classified as network error")
	}
	if !isACPAuthError(authErr) {
		t.Fatalf("expected Authentication required to be classified as auth error")
	}
}

func TestFormatACPAuthError(t *testing.T) {
	rpcErr := &rpcError{Code: -32000, Message: "Authentication required"}
	if !isACPAuthError(rpcErr) {
		t.Fatalf("expected -32000 Authentication required to be recognized as auth error")
	}
	formatted := formatACPAuthError(rpcErr).Error()
	if !strings.Contains(formatted, "尚未登录") || !strings.Contains(formatted, "内置 Web 终端") || !strings.Contains(formatted, "Authentication required") {
		t.Fatalf("unexpected formatted auth error: %s", formatted)
	}
}
