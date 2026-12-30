package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

const maxUploadSize = 20 << 20 // 20 MB per file

var safeSegmentRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeSegmentMax(s string, maxLen int) string {
	s = strings.TrimSpace(filepath.Base(s))
	s = safeSegmentRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "._")
	if s == "" {
		return "file"
	}
	if maxLen > 0 && len(s) > maxLen {
		ext := filepath.Ext(s)
		if len(ext) > 0 && len(ext) <= 16 && len(ext) < maxLen {
			s = s[:maxLen-len(ext)] + ext
		} else {
			s = s[:maxLen]
		}
		s = strings.Trim(s, "._")
		if s == "" {
			return "file"
		}
	}
	return s
}

func sanitizeSegment(s string) string {
	return sanitizeSegmentMax(s, 80)
}

func validatePathSegment(s string) (string, bool) {
	if s == "" || s == "." || s == ".." {
		return "", false
	}
	if strings.ContainsAny(s, "/\\\x00") || strings.Contains(s, "..") {
		return "", false
	}
	if filepath.Base(s) != s {
		return "", false
	}
	return s, true
}

func isSafeRasterImage(filePath string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico":
	default:
		return false
	}
	f, err := os.Open(filePath)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false
	}
	detected := strings.ToLower(http.DetectContentType(buf[:n]))
	switch detected {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon", "image/vnd.microsoft.icon":
		return true
	default:
		return false
	}
}

func (s *Server) uploadsBaseDir() string {
	return filepath.Join(s.cfgStore.Paths().DataDir, "uploads")
}

func (s *Server) sanitizeChatAttachments(sessionID string, user RequestUser, raw []session.Attachment) ([]session.Attachment, []string, error) {
	if len(raw) == 0 {
		return nil, nil, nil
	}
	cleanSessionID, ok := validatePathSegment(strings.TrimSpace(sessionID))
	if !ok {
		return nil, nil, errors.New("无效的会话 ID")
	}

	base := filepath.Clean(s.uploadsBaseDir())
	cleaned := make([]session.Attachment, 0, len(raw))
	seenDirs := make(map[string]bool)
	var uploadDirs []string

	for _, att := range raw {
		var bucket, filename string
		rawURL := strings.TrimSpace(att.URL)
		if rawURL != "" {
			if s.gatewayPrefix != "" && strings.HasPrefix(rawURL, s.gatewayPrefix+"/") {
				rawURL = strings.TrimPrefix(rawURL, s.gatewayPrefix)
			}
			if !strings.HasPrefix(rawURL, "/api/uploads/") {
				return nil, nil, errors.New("无效的附件路径")
			}
			parts := strings.Split(strings.TrimPrefix(rawURL, "/api/uploads/"), "/")
			if len(parts) != 2 {
				return nil, nil, errors.New("无效的附件路径")
			}
			bucket, filename = parts[0], parts[1]
		} else {
			rawPath := strings.TrimSpace(att.Path)
			if rawPath == "" {
				return nil, nil, errors.New("无效的附件路径")
			}
			rel, err := filepath.Rel(base, filepath.Clean(rawPath))
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, nil, errors.New("无效的附件路径")
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) != 2 {
				return nil, nil, errors.New("无效的附件路径")
			}
			bucket, filename = parts[0], parts[1]
		}

		bucket, ok = validatePathSegment(bucket)
		if !ok {
			return nil, nil, errors.New("无效的附件路径")
		}
		filename, ok = validatePathSegment(filename)
		if !ok {
			return nil, nil, errors.New("无效的附件路径")
		}
		if bucket != cleanSessionID && !(bucket == "shared" && !user.FromGateway) {
			return nil, nil, errors.New("无效的附件路径")
		}

		fullPath := filepath.Join(base, bucket, filename)
		rel, err := filepath.Rel(base, fullPath)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, nil, errors.New("无效的附件路径")
		}
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() || !info.Mode().IsRegular() {
			return nil, nil, errors.New("附件文件不存在")
		}

		name := strings.TrimSpace(att.Name)
		if name == "" {
			name = filename
		}
		cleaned = append(cleaned, session.Attachment{
			ID:       att.ID,
			Name:     name,
			Path:     fullPath,
			URL:      "/api/uploads/" + bucket + "/" + filename,
			MimeType: att.MimeType,
			Size:     info.Size(),
			IsImage:  att.IsImage && isSafeRasterImage(fullPath),
		})

		bucketDir := filepath.Join(base, bucket)
		if !seenDirs[bucketDir] {
			seenDirs[bucketDir] = true
			uploadDirs = append(uploadDirs, bucketDir)
		}
	}

	return cleaned, uploadDirs, nil
}

func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize+1024*1024)
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		writeError(w, http.StatusBadRequest, "文件过大或上传格式错误（单文件上限 20MB）")
		return
	}

	user := s.currentUser(r)
	rawSessionID := strings.TrimSpace(r.FormValue("session_id"))
	sessionID := sanitizeSegment(rawSessionID)
	if rawSessionID == "" || rawSessionID == "shared" || sessionID == "" || sessionID == "file" {
		if user.FromGateway {
			writeError(w, http.StatusBadRequest, "缺少有效的会话 ID")
			return
		}
		sessionID = "shared"
	}
	if sessionID != "shared" {
		if _, _, err := s.getAccessibleSession(r, sessionID); err != nil {
			if errors.Is(err, session.ErrNotFound) {
				writeError(w, http.StatusNotFound, "会话不存在")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少上传文件")
		return
	}
	defer file.Close()

	// Peek first 512 bytes for MIME detection
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	head = head[:n]
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(head)
	}
	if extMime := mime.TypeByExtension(strings.ToLower(filepath.Ext(header.Filename))); extMime != "" && strings.HasPrefix(mimeType, "application/octet-stream") {
		mimeType = extMime
	}

	isImage := strings.HasPrefix(strings.ToLower(mimeType), "image/") && !strings.Contains(strings.ToLower(mimeType), "svg")
	ext := strings.ToLower(filepath.Ext(header.Filename))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		isImage = true
	case ".svg":
		isImage = false
	}

	randBuf := make([]byte, 6)
	_, _ = rand.Read(randBuf)
	id := hex.EncodeToString(randBuf)

	safeName := sanitizeSegmentMax(header.Filename, 64)
	storedName := id + "_" + safeName

	dir := filepath.Join(s.uploadsBaseDir(), sessionID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		writeError(w, http.StatusInternalServerError, "无法创建上传目录")
		return
	}

	destPath := filepath.Join(dir, storedName)
	dst, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法保存文件")
		return
	}

	writtenHead, err := dst.Write(head)
	if err != nil {
		_ = dst.Close()
		_ = os.Remove(destPath)
		writeError(w, http.StatusInternalServerError, "写入文件失败")
		return
	}
	remaining := maxUploadSize - int64(writtenHead)
	if remaining < 0 {
		remaining = 0
	}
	writtenRest, err := copyWithLimit(dst, file, remaining)
	_ = dst.Close()
	if errors.Is(err, errUploadTooLarge) {
		_ = os.Remove(destPath)
		writeError(w, http.StatusRequestEntityTooLarge, "文件超过 20MB 大小限制")
		return
	}
	if err != nil {
		_ = os.Remove(destPath)
		writeError(w, http.StatusInternalServerError, "写入文件失败")
		return
	}

	att := session.Attachment{
		ID:       id,
		Name:     header.Filename,
		Path:     destPath,
		URL:      "/api/uploads/" + sessionID + "/" + storedName,
		MimeType: mimeType,
		Size:     int64(writtenHead) + writtenRest,
		IsImage:  isImage,
	}
	writeJSON(w, http.StatusOK, att)
}

var errUploadTooLarge = errors.New("upload exceeds maximum allowed size")

func copyWithLimit(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, errUploadTooLarge
	}
	return n, nil
}

// cleanupSessionUploads removes uploaded attachments belonging to a deleted session.
func (s *Server) cleanupSessionUploads(sessionID string) {
	seg, ok := validatePathSegment(strings.TrimSpace(sessionID))
	if !ok || seg == "shared" {
		return
	}
	base := s.uploadsBaseDir()
	target := filepath.Join(base, seg)
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return
	}
	_ = os.RemoveAll(target)
}

func copyRegularFile(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	return dst.Close()
}

// cloneSessionUploadsForFork copies attachment files owned by srcSessionID into dstSessionID
// and rewrites each copied attachment's Path and URL in msgs. Returns true if any message changed.
func (s *Server) cloneSessionUploadsForFork(srcSessionID, dstSessionID string, msgs []session.Message) bool {
	srcSeg, ok := validatePathSegment(strings.TrimSpace(srcSessionID))
	if !ok {
		return false
	}
	dstSeg, ok := validatePathSegment(strings.TrimSpace(dstSessionID))
	if !ok || srcSeg == dstSeg {
		return false
	}

	base := filepath.Clean(s.uploadsBaseDir())
	srcDir := filepath.Join(base, srcSeg)
	dstDir := filepath.Join(base, dstSeg)
	urlPrefix := "/api/uploads/" + srcSeg + "/"

	copied := make(map[string]bool)
	changed := false

	for i := range msgs {
		for j := range msgs[i].Attachments {
			att := &msgs[i].Attachments[j]
			var filename string

			rawURL := strings.TrimSpace(att.URL)
			if s.gatewayPrefix != "" && strings.HasPrefix(rawURL, s.gatewayPrefix+"/") {
				rawURL = strings.TrimPrefix(rawURL, s.gatewayPrefix)
			}
			if strings.HasPrefix(rawURL, urlPrefix) {
				filename = strings.TrimPrefix(rawURL, urlPrefix)
			} else if rawPath := strings.TrimSpace(att.Path); rawPath != "" {
				rel, err := filepath.Rel(srcDir, filepath.Clean(rawPath))
				if err == nil && rel != "." && rel != ".." && !strings.ContainsAny(rel, "/\\") {
					filename = rel
				}
			}

			filename, ok := validatePathSegment(filename)
			if !ok {
				continue
			}

			srcFile := filepath.Join(srcDir, filename)
			info, err := os.Stat(srcFile)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}

			dstFile := filepath.Join(dstDir, filename)
			if !copied[filename] {
				if err := os.MkdirAll(dstDir, 0o750); err != nil {
					continue
				}
				if err := copyRegularFile(srcFile, dstFile); err != nil {
					continue
				}
				copied[filename] = true
			}

			att.Path = dstFile
			att.URL = "/api/uploads/" + dstSeg + "/" + filename
			changed = true
		}
	}

	return changed
}

func (s *Server) handleServeUpload(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := validatePathSegment(r.PathValue("sessionId"))
	if !ok {
		writeError(w, http.StatusBadRequest, "无效路径")
		return
	}
	filename, ok := validatePathSegment(r.PathValue("filename"))
	if !ok {
		writeError(w, http.StatusBadRequest, "无效路径")
		return
	}
	if sessionID == "shared" {
		if s.currentUser(r).FromGateway {
			writeError(w, http.StatusNotFound, "文件不存在")
			return
		}
	} else {
		if _, _, err := s.getAccessibleSession(r, sessionID); err != nil {
			if errors.Is(err, session.ErrNotFound) {
				writeError(w, http.StatusNotFound, "文件不存在")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	fullPath := filepath.Join(s.uploadsBaseDir(), sessionID, filename)

	// Ensure path stays strictly inside uploadsBaseDir
	rel, err := filepath.Rel(s.uploadsBaseDir(), fullPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		writeError(w, http.StatusBadRequest, "无效路径")
		return
	}

	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "文件不存在")
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'none'; script-src 'none'; sandbox")
	if !isSafeRasterImage(fullPath) {
		disp := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
		if disp == "" {
			disp = "attachment"
		}
		w.Header().Set("Content-Disposition", disp)
	}
	http.ServeFile(w, r, fullPath)
}
