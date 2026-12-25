package fsapi

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateFolderName(t *testing.T) {
	valid := []string{"旅行计划", "Work 2026", "photos_raw", "报告-final"}
	for _, v := range valid {
		if got, err := ValidateFolderName(v); err != nil || got != v {
			t.Fatalf("expected %q valid, got got=%q err=%v", v, got, err)
		}
	}

	invalid := []string{"", "   ", ".", "..", ".hidden", "a/b", `a\b`, "a:b", "a*b", "a?b", "bad\x00name"}
	for _, inv := range invalid {
		if _, err := ValidateFolderName(inv); err == nil {
			t.Fatalf("expected %q invalid", inv)
		}
	}
}

func TestScopedFoldersLifecycleAndConfinement(t *testing.T) {
	parent := t.TempDir()
	rootA := filepath.Join(parent, "family-space")
	outside := filepath.Join(parent, "secret")
	if err := os.MkdirAll(rootA, 0o755); err != nil {
		t.Fatalf("mkdir rootA: %v", err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}
	// Hidden dir and regular file should not appear in ListScopedFolders.
	_ = os.Mkdir(filepath.Join(rootA, ".cache"), 0o755)
	_ = os.WriteFile(filepath.Join(rootA, "readme.txt"), []byte("hi"), 0o644)

	// Symlink pointing outside rootA must be excluded.
	_ = os.Symlink(outside, filepath.Join(rootA, "escape-link"))

	// Create folder inside rootA.
	folder, fullPath, err := CreateScopedFolder(rootA, "旅行计划")
	if err != nil {
		t.Fatalf("CreateScopedFolder: %v", err)
	}
	if folder.Name != "旅行计划" || fullPath != filepath.Join(rootA, "旅行计划") {
		t.Fatalf("unexpected created folder: %+v %q", folder, fullPath)
	}

	// Duplicate returns ErrFolderExists.
	if _, _, err := CreateScopedFolder(rootA, "旅行计划"); !errors.Is(err, ErrFolderExists) {
		t.Fatalf("expected ErrFolderExists, got %v", err)
	}

	// List returns only direct non-hidden safe directory.
	resp, err := ListScopedFolders(rootA)
	if err != nil {
		t.Fatalf("ListScopedFolders: %v", err)
	}
	if !resp.Scoped || resp.RootName != "family-space" || len(resp.Folders) != 1 || resp.Folders[0].Name != "旅行计划" {
		t.Fatalf("unexpected ListScopedFolders response: %+v", resp)
	}

	// ResolveScopedWorkspace.
	wsRoot, err := ResolveScopedWorkspace(rootA, "")
	if err != nil || wsRoot != rootA {
		t.Fatalf("ResolveScopedWorkspace root got=%q err=%v", wsRoot, err)
	}
	wsSub, err := ResolveScopedWorkspace(rootA, "旅行计划")
	if err != nil || wsSub != fullPath {
		t.Fatalf("ResolveScopedWorkspace sub got=%q err=%v", wsSub, err)
	}
	if _, err := ResolveScopedWorkspace(rootA, "../secret"); err == nil {
		t.Fatalf("expected traversal rejected")
	}

	// IsWithinRoot checks.
	if !IsWithinRoot(rootA, rootA) || !IsWithinRoot(rootA, fullPath) {
		t.Fatalf("expected paths inside rootA allowed")
	}
	if IsWithinRoot(rootA, outside) || IsWithinRoot(rootA, filepath.Join(rootA, "escape-link")) {
		t.Fatalf("expected outside/symlink escape denied")
	}

	// BrowseScoped confinement.
	if _, err := BrowseScoped(rootA, outside, false); !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("expected BrowseScoped outside ErrOutsideRoot, got %v", err)
	}
	br, err := BrowseScoped(rootA, "", false)
	if err != nil {
		t.Fatalf("BrowseScoped root: %v", err)
	}
	if br.Parent != "" || len(br.Roots) != 1 || br.Roots[0].Label != "family-space" {
		t.Fatalf("unexpected BrowseScoped root: %+v", br)
	}

	// FormatWorkspaceLabel never exposes full paths.
	if got := FormatWorkspaceLabel(rootA, rootA); got != "family-space" {
		t.Fatalf("expected root label, got %q", got)
	}
	if got := FormatWorkspaceLabel(rootA, fullPath); got != "family-space / 旅行计划" {
		t.Fatalf("expected sub label, got %q", got)
	}
	if got := FormatWorkspaceLabel(rootA, outside); got != "family-space" {
		t.Fatalf("expected fallback root label for outside path, got %q", got)
	}
}
