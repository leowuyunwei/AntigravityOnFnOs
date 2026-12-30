package agy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
)

const OfficialInstallURL = "https://antigravity.google/cli/install.sh"
const OfficialManifestBaseURL = "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests"

const defaultSystemPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
const latestVersionCacheTTL = 10 * time.Minute
const (
	authCheckTimeout     = 10 * time.Second
	authPositiveCacheTTL = 45 * time.Second
	authFallbackCacheTTL = 15 * time.Second
)

type authCheckCall struct {
	done   chan struct{}
	bin    string
	home   string
	gen    uint64
	result bool
}

var (
	semverPattern = regexp.MustCompile(`v?(\d+\.\d+(?:\.\d+)?)`)
	ansiCSIRegexp = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
)

const (
	modelsFetchTimeout = 12 * time.Second
	modelsCacheTTL     = 5 * time.Minute
)

type modelsFetchCall struct {
	done   chan struct{}
	bin    string
	home   string
	gen    uint64
	models []ModelOption
	err    error
}

func stripANSI(s string) string {
	return ansiCSIRegexp.ReplaceAllString(s, "")
}

type Status struct {
	Installed         bool     `json:"installed"`
	BinaryPath        string   `json:"binary_path"`
	Version           string   `json:"version"`
	LatestVersion     string   `json:"latest_version,omitempty"`
	UpdateAvailable   bool     `json:"update_available"`
	VersionCheckError string   `json:"version_check_error,omitempty"`
	Authenticated     bool     `json:"authenticated"`
	HomeDir           string   `json:"home_dir"`
	ProxyActive       bool     `json:"proxy_active"`
	WarmSessions      []string `json:"warm_sessions,omitempty"`
}

type ProxyTestResult struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMs  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
	TargetURL  string `json:"target_url"`
}

type Manager struct {
	cfgStore     *config.Store
	acpPool      *acpPool
	rc           *remoteControlSupervisor
	audit        *auditLog
	permsMu      sync.Mutex
	pendingPerms map[string]*pendingPermission
	permSeq      atomic.Int64
	installMu    sync.Mutex
	installing   bool

	latestMu        sync.Mutex
	latestVersion   string
	latestErr       string
	latestCheckedAt time.Time

	authMu          sync.Mutex
	authGen         uint64
	authCachedOK    bool
	authHadCredFile bool
	authCachedBin   string
	authCachedHome  string
	authCheckedAt   time.Time
	authCacheTTL    time.Duration
	authInFlight    *authCheckCall

	versionMu      sync.Mutex
	versionBin     string
	versionModTime time.Time
	versionSize    int64
	versionValue   string

	modelsMu       sync.Mutex
	modelsGen      uint64
	modelsCached   []ModelOption
	modelsCachedBin string
	modelsCachedHome string
	modelsCachedAt time.Time
	modelsInFlight *modelsFetchCall

	usageMu        sync.Mutex
	usageGen       uint64
	usageCached    *UsageReport
	usageCachedBin string
	usageCachedHome string
	usageCachedAt  time.Time
	usageInFlight  *usageFetchCall
}

func NewManager(cfgStore *config.Store) *Manager {
	m := &Manager{
		cfgStore:     cfgStore,
		acpPool:      newACPPool(),
		audit:        newAuditLog(filepath.Join(cfgStore.Paths().DataDir, "auto_approve_audit.json")),
		pendingPerms: make(map[string]*pendingPermission),
	}
	m.rc = newRemoteControlSupervisor(m)
	return m
}

// StartBackgroundServices starts persistent background features configured by the user.
func (m *Manager) StartBackgroundServices() {
	m.SyncRemoteControl()
}

// SyncRemoteControl ensures the managed remote-control daemon matches the persisted config.
func (m *Manager) SyncRemoteControl() {
	if m.rc == nil {
		return
	}
	if m.cfgStore.Get().RemoteControlEnabled {
		m.rc.Start()
	} else {
		m.rc.Stop()
	}
}

// RestartRemoteControl restarts the managed remote-control daemon if it is currently enabled.
func (m *Manager) RestartRemoteControl() bool {
	if m.rc == nil {
		return false
	}
	return m.rc.Restart()
}

// RemoteControlStatus returns the live runtime state and recent logs of the remote-control daemon.
func (m *Manager) RemoteControlStatus() RemoteControlStatus {
	if m.rc == nil {
		return RemoteControlStatus{State: "stopped", Logs: []string{}}
	}
	return m.rc.Status()
}

func (m *Manager) CloseSession(sessionID string) {
	if m.acpPool != nil {
		m.acpPool.closeSession(sessionID)
	}
}

func (m *Manager) CloseChatPool() {
	if m.acpPool != nil {
		m.acpPool.closeAll()
	}
}

func (m *Manager) CloseAll() {
	m.CloseChatPool()
	if m.rc != nil {
		m.rc.Stop()
	}
}

// ResolveShell returns an absolute path to bash or sh without relying on daemon PATH.
func (m *Manager) ResolveShell() string {
	for _, candidate := range []string{
		"/bin/bash",
		"/usr/bin/bash",
		"/usr/local/bin/bash",
		"/bin/sh",
		"/usr/bin/sh",
	} {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return candidate
		}
	}
	if p, err := exec.LookPath("bash"); err == nil {
		return p
	}
	if p, err := exec.LookPath("sh"); err == nil {
		return p
	}
	return "/bin/sh"
}

// ResolveBinary locates the agy executable across custom, app-local, and system paths.
func (m *Manager) ResolveBinary() string {
	cfg := m.cfgStore.Get()
	paths := m.cfgStore.Paths()

	candidates := []string{}
	if cfg.AgyBinaryPath != "" {
		candidates = append(candidates, cfg.AgyBinaryPath)
	}
	candidates = append(candidates,
		filepath.Join(paths.BinDir, "agy"),
		filepath.Join(paths.HomeDir, ".local", "bin", "agy"),
		filepath.Join(paths.HomeDir, ".antigravity", "bin", "agy"),
		"/usr/local/bin/agy",
		"/usr/bin/agy",
	)

	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c
		}
	}

	if p, err := exec.LookPath("agy"); err == nil {
		return p
	}
	return ""
}

// BuildEnv constructs the isolated environment for agy child processes with proxy injection.
func (m *Manager) BuildEnv(extra ...string) []string {
	cfg := m.cfgStore.Get()
	paths := m.cfgStore.Paths()

	seenPath := make(map[string]bool)
	var pathParts []string
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seenPath[p] {
			return
		}
		seenPath[p] = true
		pathParts = append(pathParts, p)
	}

	addPath(paths.BinDir)
	addPath(filepath.Join(paths.HomeDir, ".local", "bin"))
	addPath(filepath.Join(paths.HomeDir, ".antigravity", "bin"))
	for _, p := range strings.Split(os.Getenv("PATH"), ":") {
		addPath(p)
	}
	for _, p := range strings.Split(defaultSystemPath, ":") {
		addPath(p)
	}

	envMap := make(map[string]string)
	for _, kv := range os.Environ() {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			envMap[kv[:idx]] = kv[idx+1:]
		}
	}

	envMap["HOME"] = paths.HomeDir
	envMap["XDG_CONFIG_HOME"] = filepath.Join(paths.HomeDir, ".config")
	envMap["XDG_DATA_HOME"] = filepath.Join(paths.HomeDir, ".local", "share")
	envMap["XDG_CACHE_HOME"] = filepath.Join(paths.HomeDir, ".cache")
	envMap["PATH"] = strings.Join(pathParts, ":")
	envMap["TERM"] = "xterm-256color"
	envMap["COLORTERM"] = "truecolor"
	envMap["LANG"] = "C.UTF-8"
	// Keep OAuth tokens in file storage under the isolated HOME so headless fnOS
	// daemons without a desktop D-Bus keyring share credentials reliably between
	// Web Terminal login and `agy acp`.
	envMap["AGY_CLI_FORCE_FILE_TOKEN_STORAGE"] = "1"
	envMap["AGY_ACP_FORCE_FILE_STORAGE"] = "1"

	// Inject proxy settings cleanly
	if cfg.HTTPProxy != "" {
		envMap["HTTP_PROXY"] = cfg.HTTPProxy
		envMap["http_proxy"] = cfg.HTTPProxy
	} else {
		delete(envMap, "HTTP_PROXY")
		delete(envMap, "http_proxy")
	}

	httpsProxy := cfg.HTTPSProxy
	if httpsProxy == "" {
		httpsProxy = cfg.HTTPProxy
	}
	if httpsProxy != "" {
		envMap["HTTPS_PROXY"] = httpsProxy
		envMap["https_proxy"] = httpsProxy
	} else {
		delete(envMap, "HTTPS_PROXY")
		delete(envMap, "https_proxy")
	}

	if cfg.NoProxy != "" {
		envMap["NO_PROXY"] = cfg.NoProxy
		envMap["no_proxy"] = cfg.NoProxy
	} else {
		delete(envMap, "NO_PROXY")
		delete(envMap, "no_proxy")
	}

	for _, kv := range extra {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			envMap[kv[:idx]] = kv[idx+1:]
		}
	}

	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	return out
}

// GetStatus inspects agy installation, version, latest release version, and local auth credential presence.
func (m *Manager) GetStatus(ctx context.Context) Status {
	return m.GetStatusWithRefresh(ctx, false)
}

// InvalidateAuthCache clears cached authentication status and binary version info.
func (m *Manager) InvalidateAuthCache() {
	m.authMu.Lock()
	m.authGen++
	m.authCachedOK = false
	m.authHadCredFile = false
	m.authCachedBin = ""
	m.authCachedHome = ""
	m.authCheckedAt = time.Time{}
	m.authCacheTTL = 0
	m.authMu.Unlock()

	m.versionMu.Lock()
	m.versionBin = ""
	m.versionModTime = time.Time{}
	m.versionSize = 0
	m.versionValue = ""
	m.versionMu.Unlock()

	m.modelsMu.Lock()
	m.modelsGen++
	m.modelsCached = nil
	m.modelsCachedBin = ""
	m.modelsCachedHome = ""
	m.modelsCachedAt = time.Time{}
	m.modelsMu.Unlock()

	m.usageMu.Lock()
	m.usageGen++
	m.usageCached = nil
	m.usageCachedBin = ""
	m.usageCachedHome = ""
	m.usageCachedAt = time.Time{}
	m.usageMu.Unlock()
}

// GetStatusWithRefresh inspects agy status and optionally bypasses cached auth/version checks.
func (m *Manager) GetStatusWithRefresh(ctx context.Context, forceRefresh bool) Status {
	cfg := m.cfgStore.Get()
	paths := m.cfgStore.Paths()
	bin := m.ResolveBinary()

	st := Status{
		Installed:     bin != "",
		BinaryPath:    bin,
		HomeDir:       paths.HomeDir,
		ProxyActive:   cfg.HTTPProxy != "" || cfg.HTTPSProxy != "",
		Authenticated: m.checkAuthenticatedCached(ctx, bin, paths.HomeDir, forceRefresh),
		WarmSessions:  m.acpPool.activeSessionIDs(),
		Version:       m.detectVersion(ctx, bin, forceRefresh),
	}

	latest, checkErr := m.fetchLatestVersion(ctx, forceRefresh)
	st.LatestVersion = latest
	st.VersionCheckError = checkErr
	if st.Installed && latest != "" && st.Version != "" {
		st.UpdateAvailable = CompareVersions(st.Version, latest) < 0
	}

	return st
}

func (m *Manager) detectVersion(ctx context.Context, bin string, forceRefresh bool) string {
	if bin == "" {
		return ""
	}
	info, statErr := os.Stat(bin)
	if !forceRefresh && statErr == nil {
		m.versionMu.Lock()
		if m.versionBin == bin && m.versionSize == info.Size() && m.versionModTime.Equal(info.ModTime()) && m.versionValue != "" {
			v := m.versionValue
			m.versionMu.Unlock()
			return v
		}
		m.versionMu.Unlock()
	}

	verCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(verCtx, bin, "--version")
	cmd.Env = m.BuildEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	ver := strings.TrimSpace(string(out))
	if ver != "" && statErr == nil {
		m.versionMu.Lock()
		m.versionBin = bin
		m.versionModTime = info.ModTime()
		m.versionSize = info.Size()
		m.versionValue = ver
		m.versionMu.Unlock()
	}
	return ver
}

func (m *Manager) fetchLatestVersion(ctx context.Context, forceRefresh bool) (string, string) {
	m.latestMu.Lock()
	if !forceRefresh && !m.latestCheckedAt.IsZero() && time.Since(m.latestCheckedAt) < latestVersionCacheTTL {
		v, e := m.latestVersion, m.latestErr
		m.latestMu.Unlock()
		return v, e
	}
	m.latestMu.Unlock()

	cfg := m.cfgStore.Get()
	platform := detectManifestPlatform()
	manifestURL := fmt.Sprintf("%s/%s.json", OfficialManifestBaseURL, platform)

	checkCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	client, err := m.httpClientWithProxy(cfg.HTTPProxy, cfg.HTTPSProxy, 6*time.Second)
	if err != nil {
		return m.recordLatestVersion("", err.Error())
	}

	req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return m.recordLatestVersion("", err.Error())
	}
	resp, err := client.Do(req)
	if err != nil {
		return m.recordLatestVersion("", "获取最新版本失败（请检查网络或代理）")
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return m.recordLatestVersion("", fmt.Sprintf("版本检测接口返回 HTTP %d", resp.StatusCode))
	}

	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&manifest); err != nil {
		return m.recordLatestVersion("", "解析版本清单失败")
	}
	ver := strings.TrimSpace(manifest.Version)
	if ver == "" {
		return m.recordLatestVersion("", "版本清单缺少 version 字段")
	}
	return m.recordLatestVersion(ver, "")
}

func (m *Manager) recordLatestVersion(ver, errMsg string) (string, string) {
	m.latestMu.Lock()
	defer m.latestMu.Unlock()
	if ver != "" {
		m.latestVersion = ver
		m.latestErr = ""
		m.latestCheckedAt = time.Now()
		return m.latestVersion, ""
	}
	m.latestErr = errMsg
	m.latestCheckedAt = time.Now().Add(-latestVersionCacheTTL + 30*time.Second)
	return m.latestVersion, errMsg
}

func detectManifestPlatform() string {
	osName := runtime.GOOS
	if osName != "darwin" && osName != "linux" {
		osName = "linux"
	}
	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		arch = "amd64"
	}
	return osName + "_" + arch
}

// ExtractSemver extracts the first dotted numeric version (e.g. "1.5.28") from a raw string.
func ExtractSemver(raw string) string {
	m := semverPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// CompareVersions compares two version strings numerically.
// Returns -1 if a < b, 0 if equal (or unparseable), 1 if a > b.
func CompareVersions(a, b string) int {
	va := ExtractSemver(a)
	vb := ExtractSemver(b)
	if va == "" || vb == "" {
		return 0
	}
	pa := strings.Split(va, ".")
	pb := strings.Split(vb, ".")
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		var na, nb int
		if i < len(pa) {
			na, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			nb, _ = strconv.Atoi(pb[i])
		}
		if na < nb {
			return -1
		}
		if na > nb {
			return 1
		}
	}
	return 0
}

type ModelOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// CachedModels returns a copy of cached `agy models` entries without blocking on CLI execution.
func (m *Manager) CachedModels() []ModelOption {
	m.modelsMu.Lock()
	defer m.modelsMu.Unlock()
	if len(m.modelsCached) == 0 {
		return nil
	}
	return append([]ModelOption(nil), m.modelsCached...)
}

// ListModels runs `agy models` (using cached results when fresh).
func (m *Manager) ListModels(ctx context.Context) ([]ModelOption, error) {
	return m.ListModelsWithRefresh(ctx, false)
}

// ListModelsWithRefresh runs `agy models` with 12s timeout, 5m cache, single-flight dedup,
// and ANSI/CR output cleanup.
func (m *Manager) ListModelsWithRefresh(ctx context.Context, forceRefresh bool) ([]ModelOption, error) {
	bin := m.ResolveBinary()
	if bin == "" {
		return []ModelOption{}, nil
	}
	homeDir := m.cfgStore.Paths().HomeDir

	if !forceRefresh {
		m.modelsMu.Lock()
		if len(m.modelsCached) > 0 &&
			m.modelsCachedBin == bin &&
			m.modelsCachedHome == homeDir &&
			time.Since(m.modelsCachedAt) < modelsCacheTTL {
			cloned := append([]ModelOption(nil), m.modelsCached...)
			m.modelsMu.Unlock()
			return cloned, nil
		}
		m.modelsMu.Unlock()
	}

	m.modelsMu.Lock()
	if !forceRefresh &&
		m.modelsInFlight != nil &&
		m.modelsInFlight.bin == bin &&
		m.modelsInFlight.home == homeDir &&
		m.modelsInFlight.gen == m.modelsGen {
		call := m.modelsInFlight
		m.modelsMu.Unlock()
		select {
		case <-call.done:
			return append([]ModelOption(nil), call.models...), call.err
		case <-ctx.Done():
			return []ModelOption{}, ctx.Err()
		}
	}

	if forceRefresh {
		m.modelsGen++
	}
	call := &modelsFetchCall{
		done: make(chan struct{}),
		bin:  bin,
		home: homeDir,
		gen:  m.modelsGen,
	}
	m.modelsInFlight = call
	m.modelsMu.Unlock()

	go func() {
		models, err := m.fetchModels(context.Background(), bin)
		m.modelsMu.Lock()
		if m.modelsGen == call.gen && err == nil && len(models) > 0 {
			m.modelsCached = append([]ModelOption(nil), models...)
			m.modelsCachedBin = bin
			m.modelsCachedHome = homeDir
			m.modelsCachedAt = time.Now()
		}
		if m.modelsInFlight == call {
			m.modelsInFlight = nil
		}
		call.models = models
		call.err = err
		close(call.done)
		m.modelsMu.Unlock()
	}()

	select {
	case <-call.done:
		return append([]ModelOption(nil), call.models...), call.err
	case <-ctx.Done():
		return []ModelOption{}, ctx.Err()
	}
}

func (m *Manager) fetchModels(ctx context.Context, bin string) ([]ModelOption, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, modelsFetchTimeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, bin, "models")
	cmd.Env = m.BuildEnv("NO_COLOR=1")
	out, err := cmd.Output()
	if err != nil {
		return []ModelOption{}, err
	}
	return parseModelsOutput(string(out)), nil
}

func parseModelsOutput(raw string) []ModelOption {
	models := []ModelOption{}
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.ReplaceAll(stripANSI(scanner.Text()), "\r", ""))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		id := fields[0]
		// Skip header lines like "MODEL" or "Available"
		lowerID := strings.ToLower(id)
		if lowerID == "model" || lowerID == "slug" || lowerID == "available" || strings.HasSuffix(id, ":") {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		label := id
		if len(fields) > 1 {
			label = strings.TrimSpace(strings.TrimPrefix(line, id))
		}
		models = append(models, ModelOption{ID: id, Label: label})
	}
	return models
}

func (m *Manager) checkAuthenticatedCached(ctx context.Context, bin, homeDir string, forceRefresh bool) bool {
	if !forceRefresh {
		m.authMu.Lock()
		if m.authCachedOK &&
			m.authCachedBin == bin &&
			m.authCachedHome == homeDir &&
			m.authCacheTTL > 0 &&
			time.Since(m.authCheckedAt) < m.authCacheTTL {
			hadCredFile := m.authHadCredFile
			m.authMu.Unlock()
			if !hadCredFile || m.hasCredentialFiles(homeDir) {
				return true
			}
		} else {
			m.authMu.Unlock()
		}
	}

	m.authMu.Lock()
	if !forceRefresh &&
		m.authInFlight != nil &&
		m.authInFlight.bin == bin &&
		m.authInFlight.home == homeDir &&
		m.authInFlight.gen == m.authGen {
		call := m.authInFlight
		m.authMu.Unlock()
		select {
		case <-call.done:
			return call.result
		case <-ctx.Done():
			return m.hasCredentialFiles(homeDir)
		}
	}

	if forceRefresh {
		m.authGen++
	}
	call := &authCheckCall{
		done: make(chan struct{}),
		bin:  bin,
		home: homeDir,
		gen:  m.authGen,
	}
	m.authInFlight = call
	m.authMu.Unlock()

	go func() {
		ok, verifiedByCLI := m.checkAuthenticatedWithSource(context.Background(), bin, homeDir)
		hadCred := ok && m.hasCredentialFiles(homeDir)

		m.authMu.Lock()
		if m.authGen == call.gen && ok {
			m.authCachedOK = true
			m.authHadCredFile = hadCred
			m.authCachedBin = bin
			m.authCachedHome = homeDir
			m.authCheckedAt = time.Now()
			if verifiedByCLI {
				m.authCacheTTL = authPositiveCacheTTL
			} else {
				m.authCacheTTL = authFallbackCacheTTL
			}
		} else if m.authGen == call.gen && !ok {
			m.authCachedOK = false
			m.authHadCredFile = false
			m.authCacheTTL = 0
		}
		if m.authInFlight == call {
			m.authInFlight = nil
		}
		call.result = ok
		close(call.done)
		m.authMu.Unlock()
	}()

	select {
	case <-call.done:
		return call.result
	case <-ctx.Done():
		return m.hasCredentialFiles(homeDir)
	}
}

func (m *Manager) checkAuthenticated(ctx context.Context, bin, homeDir string) bool {
	ok, _ := m.checkAuthenticatedWithSource(ctx, bin, homeDir)
	return ok
}

func (m *Manager) checkAuthenticatedWithSource(ctx context.Context, bin, homeDir string) (bool, bool) {
	if bin != "" {
		checkCtx, cancel := context.WithTimeout(ctx, authCheckTimeout)
		defer cancel()
		cmd := exec.CommandContext(checkCtx, bin, "login", "--status")
		cmd.Env = m.BuildEnv("NO_COLOR=1")
		out, err := cmd.CombinedOutput()
		if err == nil {
			return true, true
		}
		if checkCtx.Err() != nil {
			return m.hasCredentialFiles(homeDir), false
		}
		// If the CLI supports `agy login --status`, exit code 1 means not signed in
		// unless the output indicates an unsupported flag/command or transient network error.
		lower := strings.ToLower(string(out))
		unsupported := strings.Contains(lower, "unknown command") ||
			strings.Contains(lower, "unknown flag") ||
			strings.Contains(lower, "unrecognized") ||
			strings.Contains(lower, "invalid option") ||
			strings.Contains(lower, "flag provided but not defined")
		if unsupported || isTransientAuthCheckError(lower) {
			return m.hasCredentialFiles(homeDir), false
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return false, true
		}
	}
	return m.hasCredentialFiles(homeDir), false
}

func isTransientAuthCheckError(lower string) bool {
	permanentTerms := []string{
		"not signed in",
		"not logged in",
		"no saved credentials",
		"no credentials",
		"invalid_grant",
		"invalid_token",
		"expired or revoked",
		"token has been revoked",
		"unauthenticated",
		"unauthorized",
		"http 401",
		"status 401",
		"(401)",
		"access_denied",
	}
	for _, term := range permanentTerms {
		if strings.Contains(lower, term) {
			return false
		}
	}

	transientTerms := []string{
		"could not verify saved credentials",
		"eof",
		"timeout",
		"timed out",
		"deadline exceeded",
		"proxyconnect",
		"proxy ",
		"connection refused",
		"connection reset",
		"broken pipe",
		"dial tcp",
		"no such host",
		"temporary failure",
		"network is unreachable",
		"no route to host",
		"network error",
		"tls",
		"ssl",
		"x509",
		"bad gateway",
		"service unavailable",
		"gateway timeout",
		"server misbehaving",
		"i/o timeout",
		"client.timeout",
		"http 502",
		"http 503",
		"http 504",
	}
	for _, term := range transientTerms {
		if strings.Contains(lower, term) {
			return true
		}
	}
	return false
}

func (m *Manager) hasCredentialFiles(homeDir string) bool {
	if strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "" ||
		strings.TrimSpace(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")) != "" {
		return true
	}

	// Only treat actual OAuth / credential token files as authenticated; do not
	// match generic config/state files like settings.json or installation_id.
	tokenFiles := []string{
		filepath.Join(homeDir, ".gemini", "antigravity-cli", "antigravity-oauth-token-unified"),
		filepath.Join(homeDir, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
		filepath.Join(homeDir, ".gemini", "antigravity-cli", "acp_token.json"),
		filepath.Join(homeDir, ".gemini", "antigravity-cli", "oauth_creds.json"),
		filepath.Join(homeDir, ".gemini", "antigravity-cli", "credentials.json"),
		filepath.Join(homeDir, ".gemini", "oauth_creds.json"),
		filepath.Join(homeDir, ".gemini", "google_accounts.json"),
		filepath.Join(homeDir, ".config", "antigravity", "antigravity-oauth-token-unified"),
		filepath.Join(homeDir, ".config", "antigravity", "antigravity-oauth-token"),
		filepath.Join(homeDir, ".config", "antigravity", "oauth_creds.json"),
		filepath.Join(homeDir, ".config", "antigravity-cli", "antigravity-oauth-token-unified"),
		filepath.Join(homeDir, ".config", "antigravity-cli", "antigravity-oauth-token"),
		filepath.Join(homeDir, ".local", "share", "antigravity", "antigravity-oauth-token-unified"),
		filepath.Join(homeDir, ".local", "share", "antigravity", "antigravity-oauth-token"),
		filepath.Join(homeDir, ".local", "share", "antigravity-cli", "antigravity-oauth-token-unified"),
		filepath.Join(homeDir, ".local", "share", "antigravity-cli", "antigravity-oauth-token"),
	}
	for _, f := range tokenFiles {
		if info, err := os.Stat(f); err == nil && !info.IsDir() && info.Size() > 0 {
			return true
		}
	}
	return false
}

func (m *Manager) httpClientWithProxy(httpProxy, httpsProxy string, timeout time.Duration) (*http.Client, error) {
	proxyStr := strings.TrimSpace(httpsProxy)
	if proxyStr == "" {
		proxyStr = strings.TrimSpace(httpProxy)
	}
	transport := &http.Transport{}
	if proxyStr != "" {
		parsed, err := url.Parse(proxyStr)
		if err != nil {
			return nil, fmt.Errorf("代理地址格式无效: %w", err)
		}
		transport.Proxy = http.ProxyURL(parsed)
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}, nil
}

// InstallOrUpgrade downloads the official agy install script via Go HTTP (respecting proxy)
// and executes it with an absolute shell path, streaming log lines.
func (m *Manager) InstallOrUpgrade(ctx context.Context, onLog func(line string)) error {
	m.installMu.Lock()
	if m.installing {
		m.installMu.Unlock()
		return errors.New("installation already in progress")
	}
	m.installing = true
	m.installMu.Unlock()

	defer func() {
		m.installMu.Lock()
		m.installing = false
		m.installMu.Unlock()
	}()

	cfg := m.cfgStore.Get()
	paths := m.cfgStore.Paths()
	if err := os.MkdirAll(paths.BinDir, 0o750); err != nil {
		return err
	}

	shellBin := m.ResolveShell()
	onLog(fmt.Sprintf("[info] Downloading installer from %s ...", OfficialInstallURL))
	onLog(fmt.Sprintf("[info] Target HOME=%s, BIN=%s, SHELL=%s", paths.HomeDir, paths.BinDir, shellBin))

	client, err := m.httpClientWithProxy(cfg.HTTPProxy, cfg.HTTPSProxy, 45*time.Second)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, OfficialInstallURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载安装脚本失败（请检查网络或代理配置）: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载安装脚本返回异常状态码: HTTP %d", resp.StatusCode)
	}

	scriptBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return fmt.Errorf("读取安装脚本失败: %w", err)
	}

	scriptFile := filepath.Join(paths.DataDir, "install-agy.sh")
	if err := os.WriteFile(scriptFile, scriptBytes, 0o700); err != nil {
		return fmt.Errorf("写入临时安装脚本失败: %w", err)
	}
	defer os.Remove(scriptFile)

	// install.sh exits early if $HOME/.local/bin/agy already exists; move it aside with rollback on failure.
	defaultInstalledBin := filepath.Join(paths.HomeDir, ".local", "bin", "agy")
	backupBin := defaultInstalledBin + ".bak"
	hadExisting := false
	if _, statErr := os.Stat(defaultInstalledBin); statErr == nil {
		_ = os.Remove(backupBin)
		if renameErr := os.Rename(defaultInstalledBin, backupBin); renameErr == nil {
			hadExisting = true
			onLog("[info] Existing agy binary backed up for upgrade...")
		}
	}

	onLog("[info] Running installer script...")
	cmd := exec.CommandContext(ctx, shellBin, scriptFile)
	cmd.Env = m.BuildEnv("INSTALL_DIR=" + paths.BinDir)
	cmd.Dir = paths.HomeDir

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		if hadExisting {
			_ = os.Rename(backupBin, defaultInstalledBin)
		}
		return err
	}

	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for scanner.Scan() {
			onLog(scanner.Text())
		}
	}()

	waitErr := cmd.Wait()
	_ = pw.Close()
	<-scanDone
	_ = pr.Close()

	if waitErr != nil {
		if hadExisting {
			_ = os.Rename(backupBin, defaultInstalledBin)
		}
		return fmt.Errorf("installer failed: %w", waitErr)
	}
	if hadExisting {
		_ = os.Remove(backupBin)
	}

	// Ensure a symlink exists in ${TRIM_PKGVAR}/bin/agy if installed into ~/.local/bin or similar
	if resolved := m.ResolveBinary(); resolved != "" {
		targetLink := filepath.Join(paths.BinDir, "agy")
		if resolved != targetLink {
			_ = os.Remove(targetLink)
			_ = os.Symlink(resolved, targetLink)
		}
		onLog(fmt.Sprintf("[ok] agy installed at %s", resolved))
	} else {
		onLog("[warn] Installer exited 0, but agy binary was not detected in expected paths.")
	}

	m.latestMu.Lock()
	m.latestCheckedAt = time.Time{}
	m.latestMu.Unlock()
	m.InvalidateAuthCache()

	return nil
}

// TestProxy checks outbound connectivity through the provided proxy URLs.
func (m *Manager) TestProxy(ctx context.Context, httpProxy, httpsProxy string) ProxyTestResult {
	target := "https://antigravity.google"
	start := time.Now()

	client, err := m.httpClientWithProxy(httpProxy, httpsProxy, 8*time.Second)
	if err != nil {
		return ProxyTestResult{
			OK:        false,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     err.Error(),
			TargetURL: target,
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return ProxyTestResult{
			OK:        false,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     err.Error(),
			TargetURL: target,
		}
	}

	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return ProxyTestResult{
			OK:        false,
			LatencyMs: latency,
			Error:     err.Error(),
			TargetURL: target,
		}
	}
	defer resp.Body.Close()

	return ProxyTestResult{
		OK:         resp.StatusCode < 500,
		StatusCode: resp.StatusCode,
		LatencyMs:  latency,
		TargetURL:  target,
	}
}
