package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectRenameByInode(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)

	// create a file
	path := filepath.Join(dir, "original.md")
	os.WriteFile(path, []byte("content"), 0644)
	ino, _ := FileInode(path)

	// set up state pointing to old name
	sm := NewStateManager(notionDir)
	sm.Set("page-1", &PageState{
		Path:        "old-name.md",
		Inode:       ino,
		ContentHash: ContentHashBytes([]byte("content")),
	})

	// "old-name.md" no longer exists, "original.md" has the same inode
	actions := DetectRenames(sm, dir)

	if len(actions) != 1 {
		t.Fatalf("expected 1 rename action, got %d", len(actions))
	}
	if actions[0].OldPath != "old-name.md" {
		t.Errorf("old path: got %q, want old-name.md", actions[0].OldPath)
	}
	if actions[0].NewPath != "original.md" {
		t.Errorf("new path: got %q, want original.md", actions[0].NewPath)
	}
	if actions[0].Method != "inode" {
		t.Errorf("method: got %q, want inode", actions[0].Method)
	}

	// state should be updated
	ps := sm.Get("page-1")
	if ps.Path != "original.md" {
		t.Errorf("state path not updated: %q", ps.Path)
	}
}

func TestDetectRenameByHash(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)

	content := []byte("unique content for hash test")
	hash := ContentHashBytes(content)

	// create new file with same content
	os.WriteFile(filepath.Join(dir, "renamed.md"), content, 0644)

	sm := NewStateManager(notionDir)
	sm.Set("page-1", &PageState{
		Path:        "old-name.md",
		Inode:       999999, // won't match anything
		ContentHash: hash,
	})

	actions := DetectRenames(sm, dir)
	if len(actions) != 1 {
		t.Fatalf("expected 1 rename, got %d", len(actions))
	}
	if actions[0].Method != "hash" {
		t.Errorf("expected hash method, got %s", actions[0].Method)
	}
	if actions[0].NewPath != "renamed.md" {
		t.Errorf("new path: got %q", actions[0].NewPath)
	}
}

func TestDetectRenameNoMatch(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)

	// file exists at original path
	os.WriteFile(filepath.Join(dir, "exists.md"), []byte("hello"), 0644)

	sm := NewStateManager(notionDir)
	sm.Set("page-1", &PageState{
		Path:        "exists.md",
		ContentHash: ContentHashBytes([]byte("hello")),
	})

	actions := DetectRenames(sm, dir)
	if len(actions) != 0 {
		t.Errorf("expected no renames when file exists at path, got %d", len(actions))
	}
}
