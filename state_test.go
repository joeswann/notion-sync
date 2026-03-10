package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateManagerRoundTrip(t *testing.T) {
	dir := t.TempDir()
	sm := NewStateManager(dir)

	sm.Set("abc-123", &PageState{
		Path:        "test.md",
		Title:       "Test",
		NotionTime:  "2026-01-01T00:00:00Z",
		LocalMtime:  1234567890,
		ContentHash: "deadbeef",
		Inode:       42,
		SyncedAt:    "2026-01-01T00:00:00Z",
		Status:      "synced",
	})

	if err := sm.Save(); err != nil {
		t.Fatal(err)
	}

	// load into fresh manager
	sm2 := NewStateManager(dir)
	if err := sm2.Load(); err != nil {
		t.Fatal(err)
	}

	ps := sm2.Get("abc-123")
	if ps == nil {
		t.Fatal("expected page state")
	}
	if ps.Path != "test.md" {
		t.Errorf("path: got %q, want %q", ps.Path, "test.md")
	}
	if ps.Title != "Test" {
		t.Errorf("title: got %q, want %q", ps.Title, "Test")
	}
	if ps.Inode != 42 {
		t.Errorf("inode: got %d, want 42", ps.Inode)
	}
}

func TestStateManagerBackup(t *testing.T) {
	dir := t.TempDir()
	sm := NewStateManager(dir)

	sm.Set("first", &PageState{Path: "first.md"})
	sm.Save()

	sm.Set("second", &PageState{Path: "second.md"})
	sm.Save()

	// .bak should exist
	bakPath := filepath.Join(dir, "state.yaml.bak")
	if _, err := os.Stat(bakPath); os.IsNotExist(err) {
		t.Error("expected backup file to exist")
	}
}

func TestStateManagerLoadMissing(t *testing.T) {
	dir := t.TempDir()
	sm := NewStateManager(dir)
	if err := sm.Load(); err != nil {
		t.Errorf("loading missing state should not error, got: %v", err)
	}
	if !sm.IsEmpty() {
		t.Error("expected empty state")
	}
}

func TestStateManagerFindByPath(t *testing.T) {
	dir := t.TempDir()
	sm := NewStateManager(dir)
	sm.Set("id-1", &PageState{Path: "notes/hello.md"})
	sm.Set("id-2", &PageState{Path: "other.md"})

	id, ps := sm.FindByPath("notes/hello.md")
	if id != "id-1" || ps == nil {
		t.Error("expected to find by path")
	}

	id, _ = sm.FindByPath("nonexistent.md")
	if id != "" {
		t.Error("expected empty for missing path")
	}
}

func TestStateManagerFindByHash(t *testing.T) {
	dir := t.TempDir()
	sm := NewStateManager(dir)
	sm.Set("id-1", &PageState{ContentHash: "abc123"})

	id, _ := sm.FindByHash("abc123")
	if id != "id-1" {
		t.Error("expected to find by hash")
	}

	id, _ = sm.FindByHash("missing")
	if id != "" {
		t.Error("expected empty for missing hash")
	}
}

func TestStateManagerFindByInode(t *testing.T) {
	dir := t.TempDir()
	sm := NewStateManager(dir)
	sm.Set("id-1", &PageState{Inode: 12345})

	id, _ := sm.FindByInode(12345)
	if id != "id-1" {
		t.Error("expected to find by inode")
	}

	// zero inode should never match
	id, _ = sm.FindByInode(0)
	if id != "" {
		t.Error("zero inode should not match")
	}
}

func TestStateManagerDelete(t *testing.T) {
	dir := t.TempDir()
	sm := NewStateManager(dir)
	sm.Set("id-1", &PageState{Path: "test.md"})
	sm.Delete("id-1")

	if sm.Get("id-1") != nil {
		t.Error("expected nil after delete")
	}
}
