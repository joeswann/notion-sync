package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContentHashBytes(t *testing.T) {
	h1 := ContentHashBytes([]byte("hello"))
	h2 := ContentHashBytes([]byte("hello"))
	h3 := ContentHashBytes([]byte("world"))

	if h1 != h2 {
		t.Errorf("same input should produce same hash")
	}
	if h1 == h3 {
		t.Errorf("different input should produce different hash")
	}
	if len(h1) != 32 {
		t.Errorf("expected 32 char hex string, got %d", len(h1))
	}
}

func TestContentHash(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.md")
	os.WriteFile(path, []byte("hello world"), 0644)

	hash, err := ContentHash(path)
	if err != nil {
		t.Fatal(err)
	}
	expected := ContentHashBytes([]byte("hello world"))
	if hash != expected {
		t.Errorf("got %s, want %s", hash, expected)
	}
}

func TestContentHashMissing(t *testing.T) {
	_, err := ContentHash("/nonexistent/path")
	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestFileInode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.md")
	os.WriteFile(path, []byte("test"), 0644)

	ino, err := FileInode(path)
	if err != nil {
		t.Fatal(err)
	}
	if ino == 0 {
		t.Error("expected non-zero inode")
	}

	// same file should have same inode
	ino2, _ := FileInode(path)
	if ino != ino2 {
		t.Error("same file should have same inode")
	}

	// different file should have different inode
	path2 := filepath.Join(dir, "other.md")
	os.WriteFile(path2, []byte("other"), 0644)
	ino3, _ := FileInode(path2)
	if ino == ino3 {
		t.Error("different files should have different inodes")
	}
}
