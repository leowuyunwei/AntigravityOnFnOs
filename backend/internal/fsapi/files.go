package fsapi

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const defaultPreviewMaxBytes = 256 * 1024

type WorkspaceFileEntry struct {
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time,omitempty"`
	IsImage bool   `json:"is_image,omitempty"`
	IsText  bool   `json:"is_text,omitempty"`
}

type WorkspaceFilesResponse struct {
	RootName   string               `json:"root_name"`
	CurrentRel string               `json:"current_rel"`
	ParentRel  string               `json:"parent_rel"`
	Entries    []WorkspaceFileEntry `json:"entries"`
}

type WorkspaceFilePreview struct {
	Name      string `json:"name"`
	RelPath   string `json:"rel_path"`
	Size      int64  `json:"size"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
	IsBinary  bool   `json:"is_binary,omitempty"`
}

// ResolveWithinWorkspace safely joins a slash-separated relative path under workspaceDir,
// rejecting absolute paths, traversal segments, null bytes, and escaping symlinks.
func ResolveWithinWorkspace(workspaceDir, relPath string) (string, string, error) {
	if strings.ContainsRune(workspaceDir, 0) || strings.ContainsRune(relPath, 0) {
		return "", "", ErrOutsideRoot
	}
	cleanWS := filepath.Clean(strings.TrimSpace(workspaceDir))
	if !filepath.IsAbs(cleanWS) {
		return "", "", ErrOutsideRoot
	}

	raw := strings.TrimSpace(strings.ReplaceAll(relPath, "\\", "/"))
	if raw == "" || raw == "." || raw == "/" {
		return cleanWS, "", nil
	}
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
		return "", "", ErrOutsideRoot
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", "", ErrOutsideRoot
		}
	}

	cleanRel := path.Clean(raw)
	if cleanRel == "." {
		return cleanWS, "", nil
	}
	if cleanRel == ".." || strings.HasPrefix(cleanRel, "../") || strings.HasPrefix(cleanRel, "/") {
		return "", "", ErrOutsideRoot
	}

	candidate := filepath.Join(cleanWS, filepath.FromSlash(cleanRel))
	if !IsWithinRoot(cleanWS, candidate) {
		return "", "", ErrOutsideRoot
	}
	rel, err := filepath.Rel(cleanWS, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", ErrOutsideRoot
	}
	normRel := filepath.ToSlash(rel)
	if normRel == "." {
		normRel = ""
	}
	return candidate, normRel, nil
}

func isWorkspaceImageExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

func isWorkspaceTextExt(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	switch base {
	case "makefile", "dockerfile", "readme", "license", ".gitignore", ".dockerignore":
		return true
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".txt", ".json", ".jsonl", ".yaml", ".yml", ".toml",
		".xml", ".csv", ".tsv", ".log", ".ini", ".conf", ".cfg", ".env",
		".sh", ".bash", ".zsh", ".py", ".go", ".ts", ".tsx", ".js", ".jsx",
		".mjs", ".cjs", ".css", ".scss", ".html", ".htm", ".sql", ".rs",
		".java", ".c", ".h", ".cpp", ".hpp", ".rb", ".php", ".vue", ".svelte":
		return true
	default:
		return false
	}
}

// ListWorkspaceFiles returns directories and files strictly within workspaceDir/relPath.
func ListWorkspaceFiles(workspaceDir, relPath string, showHidden bool) (*WorkspaceFilesResponse, error) {
	absDir, cleanRel, err := ResolveWithinWorkspace(workspaceDir, relPath)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(absDir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errors.New("指定路径不是文件夹")
	}

	dirEntries, err := os.ReadDir(absDir)
	if err != nil {
		return nil, err
	}

	entries := make([]WorkspaceFileEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(absDir, name)
		isDir := de.IsDir()
		isRegular := !isDir
		var size int64
		var modTime string

		if de.Type()&os.ModeSymlink != 0 {
			if !IsWithinRoot(workspaceDir, full) {
				continue
			}
			targetStat, statErr := os.Stat(full)
			if statErr != nil {
				continue
			}
			isDir = targetStat.IsDir()
			isRegular = targetStat.Mode().IsRegular()
			if !isDir {
				size = targetStat.Size()
			}
			modTime = targetStat.ModTime().UTC().Format(time.RFC3339)
		} else if info, infoErr := de.Info(); infoErr == nil {
			isRegular = info.Mode().IsRegular()
			if !isDir {
				size = info.Size()
			}
			modTime = info.ModTime().UTC().Format(time.RFC3339)
		}

		entryRel := name
		if cleanRel != "" {
			entryRel = cleanRel + "/" + name
		}
		entries = append(entries, WorkspaceFileEntry{
			Name:    name,
			RelPath: entryRel,
			IsDir:   isDir,
			Size:    size,
			ModTime: modTime,
			IsImage: isRegular && isWorkspaceImageExt(name),
			IsText:  isRegular && isWorkspaceTextExt(name),
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	parentRel := ""
	if cleanRel != "" {
		p := path.Dir(cleanRel)
		if p != "." && p != "/" {
			parentRel = p
		}
	}

	return &WorkspaceFilesResponse{
		RootName:   filepath.Base(filepath.Clean(workspaceDir)),
		CurrentRel: cleanRel,
		ParentRel:  parentRel,
		Entries:    entries,
	}, nil
}

// ReadWorkspaceFilePreview reads up to maxBytes of a UTF-8 text file for inline preview.
func ReadWorkspaceFilePreview(workspaceDir, relPath string, maxBytes int64) (*WorkspaceFilePreview, error) {
	if maxBytes <= 0 {
		maxBytes = defaultPreviewMaxBytes
	}
	absPath, cleanRel, err := ResolveWithinWorkspace(workspaceDir, relPath)
	if err != nil {
		return nil, err
	}
	if cleanRel == "" {
		return nil, errors.New("无法预览根目录")
	}
	st, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, errors.New("不能预览文件夹")
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("仅支持预览普通文件")
	}

	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	truncated := int64(len(buf)) > maxBytes
	if truncated {
		buf = buf[:maxBytes]
	}

	if bytes.IndexByte(buf, 0) >= 0 {
		return &WorkspaceFilePreview{
			Name:      filepath.Base(absPath),
			RelPath:   cleanRel,
			Size:      st.Size(),
			Truncated: truncated,
			IsBinary:  true,
		}, nil
	}

	checkBuf := buf
	if truncated {
		// Trim up to 3 trailing bytes in case the cut split a multi-byte UTF-8 rune.
		for trim := 0; trim < 3 && len(checkBuf) > 0 && !utf8.Valid(checkBuf); trim++ {
			checkBuf = checkBuf[:len(checkBuf)-1]
		}
	}
	if !utf8.Valid(checkBuf) {
		return &WorkspaceFilePreview{
			Name:      filepath.Base(absPath),
			RelPath:   cleanRel,
			Size:      st.Size(),
			Truncated: truncated,
			IsBinary:  true,
		}, nil
	}

	return &WorkspaceFilePreview{
		Name:      filepath.Base(absPath),
		RelPath:   cleanRel,
		Size:      st.Size(),
		Content:   string(checkBuf),
		Truncated: truncated,
		IsBinary:  false,
	}, nil
}

// CreateWorkspaceSubdir creates a single direct subdirectory under workspaceDir/parentRel.
func CreateWorkspaceSubdir(workspaceDir, parentRel, rawName string) (WorkspaceFileEntry, error) {
	name, err := ValidateFolderName(rawName)
	if err != nil {
		return WorkspaceFileEntry{}, err
	}
	absParent, cleanParent, err := ResolveWithinWorkspace(workspaceDir, parentRel)
	if err != nil {
		return WorkspaceFileEntry{}, err
	}
	target := filepath.Join(absParent, name)
	if !IsWithinRoot(workspaceDir, target) {
		return WorkspaceFileEntry{}, ErrOutsideRoot
	}
	if _, err := os.Lstat(target); err == nil {
		return WorkspaceFileEntry{}, ErrFolderExists
	} else if !os.IsNotExist(err) {
		return WorkspaceFileEntry{}, err
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		if os.IsExist(err) {
			return WorkspaceFileEntry{}, ErrFolderExists
		}
		return WorkspaceFileEntry{}, err
	}
	entryRel := name
	if cleanParent != "" {
		entryRel = cleanParent + "/" + name
	}
	modTime := time.Now().UTC().Format(time.RFC3339)
	if st, err := os.Stat(target); err == nil {
		modTime = st.ModTime().UTC().Format(time.RFC3339)
	}
	return WorkspaceFileEntry{
		Name:    name,
		RelPath: entryRel,
		IsDir:   true,
		ModTime: modTime,
	}, nil
}

// SanitizeWorkspaceFilename cleans a user-uploaded filename while preserving Unicode/Chinese characters.
func SanitizeWorkspaceFilename(raw string) (string, error) {
	base := strings.TrimSpace(filepath.Base(strings.ReplaceAll(raw, "\\", "/")))
	if base == "" || base == "." || base == ".." {
		return "", errors.New("文件名无效")
	}
	var sb strings.Builder
	for _, r := range base {
		if r < 0x20 || r == 0 || r == '/' || r == '\\' || strings.ContainsRune(`:*?"<>|`, r) {
			sb.WriteRune('_')
		} else {
			sb.WriteRune(r)
		}
	}
	clean := strings.TrimLeft(strings.TrimSpace(sb.String()), ".")
	clean = strings.TrimSpace(clean)
	if clean == "" || clean == "." || clean == ".." {
		return "", errors.New("文件名无效")
	}

	const maxRunes = 120
	rs := []rune(clean)
	if len(rs) > maxRunes {
		ext := filepath.Ext(clean)
		extRunes := []rune(ext)
		if len(extRunes) > 0 && len(extRunes) <= 20 && len(extRunes) < maxRunes {
			stemLen := maxRunes - len(extRunes)
			clean = strings.TrimSpace(string(rs[:stemLen])) + ext
		} else {
			clean = strings.TrimSpace(string(rs[:maxRunes]))
		}
		if clean == "" {
			return "", errors.New("文件名无效")
		}
	}
	return clean, nil
}

// ResolveUniqueWorkspaceFilePath resolves a non-colliding file path strictly inside workspaceDir/parentRel.
func ResolveUniqueWorkspaceFilePath(workspaceDir, parentRel, rawName string) (absPath, finalName, entryRel string, err error) {
	name, err := SanitizeWorkspaceFilename(rawName)
	if err != nil {
		return "", "", "", err
	}
	absParent, cleanParent, err := ResolveWithinWorkspace(workspaceDir, parentRel)
	if err != nil {
		return "", "", "", err
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" {
		stem = name
		ext = ""
	}

	for i := 0; i <= 99; i++ {
		candidateName := name
		if i > 0 {
			candidateName = stem + " (" + intToASCII(i) + ")" + ext
		}
		candidatePath := filepath.Join(absParent, candidateName)
		if !IsWithinRoot(workspaceDir, candidatePath) {
			return "", "", "", ErrOutsideRoot
		}
		if _, statErr := os.Lstat(candidatePath); os.IsNotExist(statErr) {
			rel := candidateName
			if cleanParent != "" {
				rel = cleanParent + "/" + candidateName
			}
			return candidatePath, candidateName, rel, nil
		} else if statErr != nil {
			return "", "", "", statErr
		}
	}
	return "", "", "", errors.New("同名文件过多，请先重命名后上传")
}

func intToASCII(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// BuildWorkspaceFileEntry builds metadata for a newly created regular workspace file.
func BuildWorkspaceFileEntry(name, relPath string, size int64, modTime time.Time) WorkspaceFileEntry {
	return WorkspaceFileEntry{
		Name:    name,
		RelPath: relPath,
		IsDir:   false,
		Size:    size,
		ModTime: modTime.UTC().Format(time.RFC3339),
		IsImage: isWorkspaceImageExt(name),
		IsText:  isWorkspaceTextExt(name),
	}
}
