package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Config holds persistent application settings stored in ${TRIM_PKGVAR}/config.json.
type Config struct {
	PasswordHash          string `json:"password_hash,omitempty"`
	HTTPProxy             string `json:"http_proxy"`
	HTTPSProxy            string `json:"https_proxy"`
	NoProxy               string `json:"no_proxy"`
	DefaultModel          string `json:"default_model"`
	DefaultEffort         string `json:"default_effort"`
	DefaultPermissionMode string            `json:"default_permission_mode"` // default | accept-edits | auto-safe | plan | bypass
	AllowDangerousSkip    bool              `json:"allow_dangerous_skip"`
	DefaultWorkspace      string            `json:"default_workspace"`
	AgyBinaryPath         string            `json:"agy_binary_path"`
	PersistentIdleMinutes int               `json:"persistent_idle_minutes"` // 0 = disabled, default 10
	AuthDisabled          bool              `json:"auth_disabled"`
	RemoteControlEnabled  bool              `json:"remote_control_enabled"`
	UserWorkspaces        map[string]string `json:"user_workspaces,omitempty"`
	UserModes             map[string]string `json:"user_modes,omitempty"` // key -> "novice" | "expert"
	UserAutoApprove       map[string]bool   `json:"user_auto_approve,omitempty"`
	AutoApproveExtraBlocked []string        `json:"auto_approve_extra_blocked,omitempty"`
}

// PublicConfig is the sanitized configuration returned to the frontend.
type PublicConfig struct {
	HTTPProxy             string            `json:"http_proxy"`
	HTTPSProxy            string            `json:"https_proxy"`
	NoProxy               string            `json:"no_proxy"`
	DefaultModel          string            `json:"default_model"`
	DefaultEffort         string            `json:"default_effort"`
	DefaultPermissionMode string            `json:"default_permission_mode"`
	AllowDangerousSkip    bool              `json:"allow_dangerous_skip"`
	DefaultWorkspace      string            `json:"default_workspace"`
	AgyBinaryPath         string            `json:"agy_binary_path"`
	PersistentIdleMinutes int               `json:"persistent_idle_minutes"`
	AuthDisabled          bool              `json:"auth_disabled"`
	RemoteControlEnabled  bool              `json:"remote_control_enabled"`
	UserWorkspaces        map[string]string `json:"user_workspaces,omitempty"`
	UserModes             map[string]string `json:"user_modes,omitempty"`
	UserAutoApprove       map[string]bool   `json:"user_auto_approve,omitempty"`
	AutoApproveExtraBlocked []string        `json:"auto_approve_extra_blocked,omitempty"`
	UserMode              string            `json:"user_mode,omitempty"`
	AutoApprove           bool              `json:"auto_approve,omitempty"`
	WorkspaceScoped       bool              `json:"workspace_scoped,omitempty"`
	WorkspaceRootName     string            `json:"workspace_root_name,omitempty"`
	PasswordSet           bool              `json:"password_set"`
	DataDir               string            `json:"data_dir"`
	HomeDir               string            `json:"home_dir"`
	BinDir                string            `json:"bin_dir"`
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]bool, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func cloneStringSlice(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}

// WorkspaceRootForUser resolves the admin-assigned scoped workspace root (Folder A)
// for a given fnOS user identity, returning "" when no override is configured.
func (c Config) WorkspaceRootForUser(userID, uid, username string) string {
	if len(c.UserWorkspaces) == 0 {
		return ""
	}
	candidates := make([]string, 0, 4)
	if v := strings.TrimSpace(uid); v != "" {
		candidates = append(candidates, v)
	}
	if v := strings.TrimSpace(userID); v != "" {
		candidates = append(candidates, v)
	}
	if v := strings.TrimSpace(username); v != "" {
		candidates = append(candidates, "name:"+v, v)
	}
	for _, key := range candidates {
		if raw, ok := c.UserWorkspaces[key]; ok {
			trimmed := strings.TrimSpace(raw)
			if trimmed != "" && filepath.IsAbs(trimmed) {
				return filepath.Clean(trimmed)
			}
		}
	}
	return ""
}

// UserModeForUser resolves the admin-assigned UX mode ("novice" or "expert")
// for a given fnOS user identity, defaulting to "expert" when unset.
func (c Config) UserModeForUser(userID, uid, username string) string {
	if len(c.UserModes) == 0 {
		return "expert"
	}
	candidates := make([]string, 0, 4)
	if v := strings.TrimSpace(uid); v != "" {
		candidates = append(candidates, v)
	}
	if v := strings.TrimSpace(userID); v != "" {
		candidates = append(candidates, v)
	}
	if v := strings.TrimSpace(username); v != "" {
		candidates = append(candidates, "name:"+v, v)
	}
	for _, key := range candidates {
		if raw, ok := c.UserModes[key]; ok {
			if strings.EqualFold(strings.TrimSpace(raw), "novice") {
				return "novice"
			}
			return "expert"
		}
	}
	return "expert"
}

// AutoApproveForUser resolves whether the admin enabled safe auto-approval for a given fnOS user identity.
func (c Config) AutoApproveForUser(userID, uid, username string) bool {
	if len(c.UserAutoApprove) == 0 {
		return false
	}
	candidates := make([]string, 0, 4)
	if v := strings.TrimSpace(uid); v != "" {
		candidates = append(candidates, v)
	}
	if v := strings.TrimSpace(userID); v != "" {
		candidates = append(candidates, v)
	}
	if v := strings.TrimSpace(username); v != "" {
		candidates = append(candidates, "name:"+v, v)
	}
	for _, key := range candidates {
		if enabled, ok := c.UserAutoApprove[key]; ok {
			return enabled
		}
	}
	return false
}

// Paths describes resolved runtime directories for the application.
type Paths struct {
	DataDir      string
	HomeDir      string
	BinDir       string
	ConfigFile   string
	SessionsFile string
	ShareDirs    []string
}

// Store provides thread-safe access to Config and runtime Paths.
type Store struct {
	mu    sync.RWMutex
	paths Paths
	cfg   Config
}

// ResolvePaths determines runtime directories from fnOS or local dev environment variables.
func ResolvePaths() Paths {
	dataDir := os.Getenv("AGY_DATA_DIR")
	if dataDir == "" {
		dataDir = os.Getenv("TRIM_PKGVAR")
	}
	if dataDir == "" {
		wd, _ := os.Getwd()
		dataDir = filepath.Join(wd, ".local-data")
	}

	homeDir := os.Getenv("AGY_HOME_DIR")
	if homeDir == "" {
		homeDir = filepath.Join(dataDir, "home")
	}

	binDir := filepath.Join(dataDir, "bin")

	var shareDirs []string
	if rawShares := os.Getenv("TRIM_DATA_SHARE_PATHS"); rawShares != "" {
		for _, p := range strings.Split(rawShares, ":") {
			p = strings.TrimSpace(p)
			if p != "" {
				shareDirs = append(shareDirs, p)
			}
		}
	}

	return Paths{
		DataDir:      dataDir,
		HomeDir:      homeDir,
		BinDir:       binDir,
		ConfigFile:   filepath.Join(dataDir, "config.json"),
		SessionsFile: filepath.Join(dataDir, "sessions.json"),
		ShareDirs:    shareDirs,
	}
}

// NewStore initializes directories and loads existing config if present.
func NewStore(paths Paths) (*Store, error) {
	for _, dir := range []string{paths.DataDir, paths.HomeDir, paths.BinDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}

	defaultWS := ""
	if len(paths.ShareDirs) > 0 {
		defaultWS = paths.ShareDirs[0]
	} else if st, err := os.Stat("/vol1"); err == nil && st.IsDir() {
		defaultWS = "/vol1"
	} else {
		defaultWS = paths.HomeDir
	}

	s := &Store{
		paths: paths,
		cfg: Config{
			NoProxy:               "localhost,127.0.0.1,::1",
			DefaultModel:          "",
			DefaultPermissionMode: "default",
			AllowDangerousSkip:    false,
			DefaultWorkspace:      defaultWS,
			PersistentIdleMinutes: 10,
		},
	}

	if err := s.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	return s, nil
}

func (s *Store) Paths() Paths {
	return s.paths
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg := s.cfg
	cfg.UserWorkspaces = cloneStringMap(s.cfg.UserWorkspaces)
	cfg.UserModes = cloneStringMap(s.cfg.UserModes)
	cfg.UserAutoApprove = cloneBoolMap(s.cfg.UserAutoApprove)
	cfg.AutoApproveExtraBlocked = cloneStringSlice(s.cfg.AutoApproveExtraBlocked)
	return cfg
}

func (s *Store) Public() PublicConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return PublicConfig{
		HTTPProxy:             s.cfg.HTTPProxy,
		HTTPSProxy:            s.cfg.HTTPSProxy,
		NoProxy:               s.cfg.NoProxy,
		DefaultModel:          s.cfg.DefaultModel,
		DefaultEffort:         s.cfg.DefaultEffort,
		DefaultPermissionMode: s.cfg.DefaultPermissionMode,
		AllowDangerousSkip:    s.cfg.AllowDangerousSkip,
		DefaultWorkspace:      s.cfg.DefaultWorkspace,
		AgyBinaryPath:         s.cfg.AgyBinaryPath,
		PersistentIdleMinutes: s.cfg.PersistentIdleMinutes,
		AuthDisabled:          s.cfg.AuthDisabled,
		RemoteControlEnabled:  s.cfg.RemoteControlEnabled,
		UserWorkspaces:        cloneStringMap(s.cfg.UserWorkspaces),
		UserModes:             cloneStringMap(s.cfg.UserModes),
		UserAutoApprove:       cloneBoolMap(s.cfg.UserAutoApprove),
		AutoApproveExtraBlocked: cloneStringSlice(s.cfg.AutoApproveExtraBlocked),
		PasswordSet:           s.cfg.PasswordHash != "",
		DataDir:               s.paths.DataDir,
		HomeDir:               s.paths.HomeDir,
		BinDir:                s.paths.BinDir,
	}
}

// Update modifies the config via callback and atomically saves it to disk.
func (s *Store) Update(fn func(*Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	next.UserWorkspaces = cloneStringMap(s.cfg.UserWorkspaces)
	next.UserModes = cloneStringMap(s.cfg.UserModes)
	next.UserAutoApprove = cloneBoolMap(s.cfg.UserAutoApprove)
	next.AutoApproveExtraBlocked = cloneStringSlice(s.cfg.AutoApproveExtraBlocked)
	fn(&next)
	if err := s.saveConfigLocked(next); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.paths.ConfigFile)
	if err != nil {
		return err
	}
	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		return err
	}
	if loaded.DefaultPermissionMode == "" {
		loaded.DefaultPermissionMode = "default"
	}
	if loaded.DefaultWorkspace == "" {
		loaded.DefaultWorkspace = s.cfg.DefaultWorkspace
	}
	s.cfg = loaded
	return nil
}

func (s *Store) saveConfigLocked(cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.paths.ConfigFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.paths.ConfigFile)
}
