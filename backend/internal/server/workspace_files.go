package server

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/fsapi"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func (s *Server) resolveSessionWorkspace(r *http.Request) (workspace, rootA, displayRoot string, strictScoped, isNovice bool, status int, errMsg string) {
	id := r.PathValue("id")
	sess, user, err := s.getAccessibleSession(r, id)
	if err != nil {
		if errors.Is(err, session.ErrNotFound) {
			return "", "", "", false, false, http.StatusNotFound, "会话不存在"
		}
		return "", "", "", false, false, http.StatusInternalServerError, err.Error()
	}
	if sess.NoWorkspace {
		return "", "", "", false, false, http.StatusBadRequest, "当前会话处于无工作区纯对话模式，未关联文件夹"
	}

	rootA = s.userWorkspaceRoot(user)
	strictScoped = user.FromGateway && !user.IsAdmin && rootA != ""
	isNovice = s.isNoviceUser(user)

	ws := strings.TrimSpace(sess.Workspace)
	if ws == "" {
		if rootA != "" {
			ws = rootA
		} else if def := strings.TrimSpace(s.cfgStore.Get().DefaultWorkspace); def != "" {
			ws = def
		} else {
			ws = s.cfgStore.Paths().HomeDir
		}
	}
	ws = filepath.Clean(ws)
	if strictScoped && !fsapi.IsWithinRoot(rootA, ws) {
		return "", "", "", false, false, http.StatusForbidden, fsapi.ErrOutsideRoot.Error()
	}

	if rootA != "" {
		displayRoot = fsapi.FormatWorkspaceLabel(rootA, ws)
	} else {
		displayRoot = filepath.Base(ws)
		if displayRoot == "" || displayRoot == "." || displayRoot == "/" {
			displayRoot = ws
		}
	}
	return ws, rootA, displayRoot, strictScoped, isNovice, http.StatusOK, ""
}

func (s *Server) handleListSessionFiles(w http.ResponseWriter, r *http.Request) {
	ws, _, displayRoot, _, isNovice, status, errMsg := s.resolveSessionWorkspace(r)
	if status != http.StatusOK {
		writeError(w, status, errMsg)
		return
	}
	relPath := r.URL.Query().Get("path")
	showHidden := !isNovice && r.URL.Query().Get("hidden") == "true"

	resp, err := fsapi.ListWorkspaceFiles(ws, relPath, showHidden)
	if err != nil {
		if errors.Is(err, fsapi.ErrOutsideRoot) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "目录不存在")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp.RootName = displayRoot
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePreviewSessionFile(w http.ResponseWriter, r *http.Request) {
	ws, rootA, _, strictScoped, _, status, errMsg := s.resolveSessionWorkspace(r)
	if status != http.StatusOK {
		writeError(w, status, errMsg)
		return
	}
	relPath := r.URL.Query().Get("path")
	absPath, _, err := fsapi.ResolveWithinWorkspace(ws, relPath)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if strictScoped && !fsapi.IsWithinRoot(rootA, absPath) {
		writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
		return
	}

	preview, err := fsapi.ReadWorkspaceFilePreview(ws, relPath, 256*1024)
	if err != nil {
		if errors.Is(err, fsapi.ErrOutsideRoot) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "文件不存在")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleDownloadSessionFile(w http.ResponseWriter, r *http.Request) {
	ws, rootA, _, strictScoped, _, status, errMsg := s.resolveSessionWorkspace(r)
	if status != http.StatusOK {
		writeError(w, status, errMsg)
		return
	}
	relPath := r.URL.Query().Get("path")
	absPath, cleanRel, err := fsapi.ResolveWithinWorkspace(ws, relPath)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if cleanRel == "" {
		writeError(w, http.StatusBadRequest, "无效的文件路径")
		return
	}
	if strictScoped && !fsapi.IsWithinRoot(rootA, absPath) {
		writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
		return
	}

	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "文件不存在")
		return
	}
	if !info.Mode().IsRegular() {
		writeError(w, http.StatusBadRequest, "仅支持下载普通文件")
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'none'; script-src 'none'; sandbox")
	allowInline := r.URL.Query().Get("inline") == "1" && isSafeRasterImage(absPath)
	if !allowInline {
		disp := mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(absPath)})
		if disp == "" {
			disp = "attachment"
		}
		w.Header().Set("Content-Disposition", disp)
	}
	http.ServeFile(w, r, absPath)
}

func (s *Server) handleMkdirSessionFile(w http.ResponseWriter, r *http.Request) {
	ws, rootA, _, strictScoped, _, status, errMsg := s.resolveSessionWorkspace(r)
	if status != http.StatusOK {
		writeError(w, status, errMsg)
		return
	}
	var body struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if strictScoped {
		if absParent, _, err := fsapi.ResolveWithinWorkspace(ws, body.Parent); err != nil || !fsapi.IsWithinRoot(rootA, absParent) {
			writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
			return
		}
	}
	entry, err := fsapi.CreateWorkspaceSubdir(ws, body.Parent, body.Name)
	if err != nil {
		if errors.Is(err, fsapi.ErrOutsideRoot) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, fsapi.ErrFolderExists) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

const maxWorkspaceUploadSize = 100 << 20 // 100 MB per textbook / workspace file

func (s *Server) handleUploadSessionFile(w http.ResponseWriter, r *http.Request) {
	ws, rootA, _, strictScoped, _, status, errMsg := s.resolveSessionWorkspace(r)
	if status != http.StatusOK {
		writeError(w, status, errMsg)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxWorkspaceUploadSize+2*1024*1024)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "文件过大或上传格式错误（单文件上限 100MB）")
		return
	}

	parent := strings.TrimSpace(r.FormValue("parent"))
	absParent, _, err := fsapi.ResolveWithinWorkspace(ws, parent)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if strictScoped && !fsapi.IsWithinRoot(rootA, absParent) {
		writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "缺少上传文件")
		return
	}
	defer file.Close()

	destPath, finalName, entryRel, err := fsapi.ResolveUniqueWorkspaceFilePath(ws, parent, header.Filename)
	if err != nil {
		if errors.Is(err, fsapi.ErrOutsideRoot) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strictScoped && !fsapi.IsWithinRoot(rootA, destPath) {
		writeError(w, http.StatusForbidden, fsapi.ErrOutsideRoot.Error())
		return
	}

	dst, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法保存文件到工作区")
		return
	}
	written, err := copyWithLimit(dst, file, maxWorkspaceUploadSize)
	_ = dst.Close()
	if errors.Is(err, errUploadTooLarge) {
		_ = os.Remove(destPath)
		writeError(w, http.StatusRequestEntityTooLarge, "文件超过 100MB 大小限制")
		return
	}
	if err != nil {
		_ = os.Remove(destPath)
		writeError(w, http.StatusInternalServerError, "写入文件失败")
		return
	}

	modTime := time.Now()
	if st, statErr := os.Stat(destPath); statErr == nil {
		modTime = st.ModTime()
	}
	writeJSON(w, http.StatusCreated, fsapi.BuildWorkspaceFileEntry(finalName, entryRel, written, modTime))
}
