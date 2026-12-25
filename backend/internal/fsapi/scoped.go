package fsapi

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrFolderExists = errors.New("已存在同名文件夹，请换一个名称或直接选择它")
	ErrOutsideRoot  = errors.New("无权访问指定工作文件夹之外的路径")
)

type ScopedFolder struct {
	Name      string `json:"name"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type ScopedFoldersResponse struct {
	Scoped   bool           `json:"scoped"`
	RootName string         `json:"root_name,omitempty"`
	Folders  []ScopedFolder `json:"folders"`
}

// ValidateFolderName validates a single direct subfolder name inside a user's workspace root.
func ValidateFolderName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("文件夹名称不能为空")
	}
	if utf8.RuneCountInString(name) > 80 {
		return "", errors.New("文件夹名称不能超过 80 个字符")
	}
	if name == "." || name == ".." || strings.HasPrefix(name, ".") {
		return "", errors.New("文件夹名称不能以 . 开头")
	}
	for _, r := range name {
		if r < 0x20 || r == 0 || r == '/' || r == '\\' || strings.ContainsRune(`:*?"<>|`, r) {
			return "", errors.New(`文件夹名称不能包含特殊字符（/ \ : * ? " < > |）`)
		}
	}
	return name, nil
}

func resolveEvalPath(p string) string {
	clean := filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(real)
	}
	// If target does not exist yet, resolve its nearest existing parent directory.
	parent := filepath.Dir(clean)
	if parent != clean {
		if realParent, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Clean(filepath.Join(realParent, filepath.Base(clean)))
		}
	}
	return clean
}

// IsWithinRoot reports whether targetPath is equal to or strictly inside rootDir (resolving symlinks).
func IsWithinRoot(rootDir, targetPath string) bool {
	if strings.ContainsRune(rootDir, 0) || strings.ContainsRune(targetPath, 0) {
		return false
	}
	rootClean := filepath.Clean(strings.TrimSpace(rootDir))
	targetClean := filepath.Clean(strings.TrimSpace(targetPath))
	if !filepath.IsAbs(rootClean) || !filepath.IsAbs(targetClean) {
		return false
	}

	realRoot := resolveEvalPath(rootClean)
	realTarget := resolveEvalPath(targetClean)
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// EnsureScopedRoot verifies that rootDir is an accessible absolute directory (creating it if missing).
func EnsureScopedRoot(rootDir string) (string, error) {
	if strings.ContainsRune(rootDir, 0) {
		return "", errors.New("工作文件夹配置无效")
	}
	clean := filepath.Clean(strings.TrimSpace(rootDir))
	if !filepath.IsAbs(clean) {
		return "", errors.New("工作文件夹配置必须为绝对路径")
	}

	st, err := os.Stat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			if mkErr := os.MkdirAll(clean, 0o755); mkErr != nil {
				return "", fmt.Errorf("无法创建或访问你的工作文件夹，请联系管理员检查目录权限")
			}
			st, err = os.Stat(clean)
		}
		if err != nil {
			return "", fmt.Errorf("无法访问你的工作文件夹，请联系管理员检查飞牛应用文件夹授权")
		}
	}
	if !st.IsDir() {
		return "", errors.New("指定的工作区路径不是有效文件夹，请联系管理员")
	}
	return clean, nil
}

// ListScopedFolders returns direct non-hidden subdirectories inside rootDir without exposing absolute paths.
func ListScopedFolders(rootDir string) (*ScopedFoldersResponse, error) {
	cleanRoot, err := EnsureScopedRoot(rootDir)
	if err != nil {
		return nil, err
	}

	dirEntries, err := os.ReadDir(cleanRoot)
	if err != nil {
		return nil, errors.New("无法读取工作文件夹内容，请联系管理员检查权限")
	}

	folders := make([]ScopedFolder, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(cleanRoot, name)
		var info os.FileInfo
		if de.Type()&os.ModeSymlink != 0 {
			st, statErr := os.Stat(full)
			if statErr != nil || !st.IsDir() || !IsWithinRoot(cleanRoot, full) {
				continue
			}
			info = st
		} else if de.IsDir() {
			info, _ = de.Info()
		} else {
			continue
		}

		updatedAt := ""
		if info != nil {
			updatedAt = info.ModTime().UTC().Format(time.RFC3339)
		}
		folders = append(folders, ScopedFolder{
			Name:      name,
			UpdatedAt: updatedAt,
		})
	}

	sort.Slice(folders, func(i, j int) bool {
		return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name)
	})

	return &ScopedFoldersResponse{
		Scoped:   true,
		RootName: filepath.Base(cleanRoot),
		Folders:  folders,
	}, nil
}

// CreateScopedFolder creates a single direct subfolder inside rootDir.
func CreateScopedFolder(rootDir, rawName string) (ScopedFolder, string, error) {
	name, err := ValidateFolderName(rawName)
	if err != nil {
		return ScopedFolder{}, "", err
	}
	cleanRoot, err := EnsureScopedRoot(rootDir)
	if err != nil {
		return ScopedFolder{}, "", err
	}

	target := filepath.Join(cleanRoot, name)
	if !IsWithinRoot(cleanRoot, target) {
		return ScopedFolder{}, "", ErrOutsideRoot
	}
	if _, err := os.Lstat(target); err == nil {
		return ScopedFolder{}, "", ErrFolderExists
	} else if !os.IsNotExist(err) {
		return ScopedFolder{}, "", errors.New("检查文件夹时发生错误，请稍后重试")
	}

	if err := os.Mkdir(target, 0o755); err != nil {
		if os.IsExist(err) {
			return ScopedFolder{}, "", ErrFolderExists
		}
		return ScopedFolder{}, "", errors.New("创建文件夹失败，请联系管理员检查目录权限")
	}

	updatedAt := time.Now().UTC().Format(time.RFC3339)
	if st, err := os.Stat(target); err == nil {
		updatedAt = st.ModTime().UTC().Format(time.RFC3339)
	}
	return ScopedFolder{Name: name, UpdatedAt: updatedAt}, target, nil
}

// ResolveScopedWorkspace resolves an empty string (Folder A root) or direct subfolder name inside rootDir.
func ResolveScopedWorkspace(rootDir, folderName string) (string, error) {
	cleanRoot, err := EnsureScopedRoot(rootDir)
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(folderName)
	if trimmed == "" {
		return cleanRoot, nil
	}
	name, err := ValidateFolderName(trimmed)
	if err != nil {
		return "", err
	}
	target := filepath.Join(cleanRoot, name)
	if !IsWithinRoot(cleanRoot, target) {
		return "", ErrOutsideRoot
	}
	st, err := os.Stat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return "", errors.New("所选文件夹不存在，请重新选择或新建")
		}
		return "", errors.New("无法访问所选文件夹")
	}
	if !st.IsDir() {
		return "", errors.New("所选路径不是文件夹")
	}
	return target, nil
}

// BrowseScoped confines Browse results strictly to rootDir.
func BrowseScoped(rootDir, targetPath string, showHidden bool) (*BrowseResponse, error) {
	cleanRoot, err := EnsureScopedRoot(rootDir)
	if err != nil {
		return nil, err
	}
	if strings.ContainsRune(targetPath, 0) {
		return nil, errors.New("invalid path")
	}
	target := strings.TrimSpace(targetPath)
	if target == "" {
		target = cleanRoot
	}
	cleanTarget := filepath.Clean(target)
	if !filepath.IsAbs(cleanTarget) || !IsWithinRoot(cleanRoot, cleanTarget) {
		return nil, ErrOutsideRoot
	}

	st, err := os.Stat(cleanTarget)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errors.New("not a directory")
	}

	dirEntries, err := os.ReadDir(cleanTarget)
	if err != nil {
		return nil, err
	}

	entries := make([]DirEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(cleanTarget, name)
		isDir := de.IsDir()
		if de.Type()&os.ModeSymlink != 0 {
			if targetStat, statErr := os.Stat(full); statErr == nil && targetStat.IsDir() && IsWithinRoot(cleanRoot, full) {
				isDir = true
			} else {
				isDir = false
			}
		}
		if !isDir {
			continue
		}
		entries = append(entries, DirEntry{
			Name:  name,
			Path:  full,
			IsDir: true,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	parent := ""
	if resolveEvalPath(cleanTarget) != resolveEvalPath(cleanRoot) {
		p := filepath.Dir(cleanTarget)
		if IsWithinRoot(cleanRoot, p) {
			parent = p
		}
	}

	return &BrowseResponse{
		Path:    cleanTarget,
		Parent:  parent,
		Entries: entries,
		Roots: []RootItem{
			{
				Label: filepath.Base(cleanRoot),
				Path:  cleanRoot,
				Kind:  "share",
			},
		},
	}, nil
}

// FormatWorkspaceLabel returns a friendly relative label rooted at Folder A without exposing full NAS paths.
func FormatWorkspaceLabel(rootDir, workspace string) string {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootDir))
	rootName := filepath.Base(cleanRoot)
	if strings.TrimSpace(workspace) == "" {
		return rootName
	}
	cleanWS := filepath.Clean(strings.TrimSpace(workspace))
	if cleanWS == cleanRoot {
		return rootName
	}
	if rel, err := filepath.Rel(cleanRoot, cleanWS); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return rootName + " / " + filepath.ToSlash(rel)
	}
	realRoot := resolveEvalPath(cleanRoot)
	realWS := resolveEvalPath(cleanWS)
	if realWS == realRoot {
		return rootName
	}
	if rel, err := filepath.Rel(realRoot, realWS); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return rootName + " / " + filepath.ToSlash(rel)
	}
	return rootName
}
