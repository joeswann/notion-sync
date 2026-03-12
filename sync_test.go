package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mockNotionAPI implements NotionAPI for testing
type mockNotionAPI struct {
	pages       map[string]NotionPage
	blocks      map[string][]Block
	created     []NotionPage
	comments    map[string][]Comment
	pushCalls   int
	deleteCalls int
}

func newMockAPI() *mockNotionAPI {
	return &mockNotionAPI{
		pages:    map[string]NotionPage{},
		blocks:   map[string][]Block{},
		comments: map[string][]Comment{},
	}
}

func (m *mockNotionAPI) GetPage(_ context.Context, pageID string) (NotionPage, error) {
	if p, ok := m.pages[pageID]; ok {
		return p, nil
	}
	return NotionPage{ID: pageID, LastEditedTime: time.Now()}, nil
}

func (m *mockNotionAPI) GetBlockChildren(_ context.Context, blockID string) ([]Block, error) {
	return m.blocks[blockID], nil
}

func (m *mockNotionAPI) GetBlockChildrenRecursive(_ context.Context, blockID string, _ int) ([]Block, error) {
	return m.blocks[blockID], nil
}

func (m *mockNotionAPI) AppendBlocks(_ context.Context, parentID string, blocks []Block) ([]Block, error) {
	m.blocks[parentID] = append(m.blocks[parentID], blocks...)
	return blocks, nil
}

func (m *mockNotionAPI) DeleteBlock(_ context.Context, _ string) error {
	m.deleteCalls++
	return nil
}

func (m *mockNotionAPI) CreatePage(_ context.Context, parentID, title string, _ []Block) (NotionPage, error) {
	page := NotionPage{
		ID:             "new-" + title,
		LastEditedTime: time.Now(),
	}
	m.pages[page.ID] = page
	m.created = append(m.created, page)
	return page, nil
}

func (m *mockNotionAPI) UpdatePageTitle(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockNotionAPI) ReplacePageContent(_ context.Context, _ string, blocks []Block) error {
	m.pushCalls++
	return nil
}

func (m *mockNotionAPI) CreateComment(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockNotionAPI) GetComments(_ context.Context, pageID string) ([]Comment, error) {
	return m.comments[pageID], nil
}

func (m *mockNotionAPI) DownloadFile(_ context.Context, _ string) ([]byte, string, error) {
	return nil, "", nil
}

func (m *mockNotionAPI) UploadFile(_ context.Context, _, _ string, _ []byte) (FileUploadResponse, error) {
	return FileUploadResponse{ID: "upload-test"}, nil
}

func TestSyncNewLocalFile(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)
	os.MkdirAll(filepath.Join(notionDir, "trash"), 0755)

	// create a local file
	os.WriteFile(filepath.Join(dir, "test.md"), []byte("hello\n"), 0644)

	mock := newMockAPI()
	// parent has no child pages
	mock.blocks["parent-id"] = nil

	cfg := Config{
		PageID:    "parent-id",
		Direction: "both",
		Conflict:  "newer_wins",
		Interval:  300,
		TrashDays: 30,
	}
	state := NewStateManager(notionDir)
	engine := NewSyncEngine(mock, cfg, dir, notionDir, state)

	ctx := context.Background()
	if err := engine.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	// should have created a page in notion
	if len(mock.created) != 1 {
		t.Errorf("expected 1 created page, got %d", len(mock.created))
	}
}

func TestSyncNewNotionPage(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)
	os.MkdirAll(filepath.Join(notionDir, "trash"), 0755)

	mock := newMockAPI()
	mock.blocks["parent-id"] = []Block{{
		ID:        "page-1",
		Type:      "child_page",
		ChildPage: &ChildPageBlock{Title: "New Page"},
	}}
	mock.pages["page-1"] = NotionPage{
		ID:             "page-1",
		LastEditedTime: time.Now(),
	}
	// page content
	mock.blocks["page-1"] = []Block{{
		Type:      "paragraph",
		Paragraph: &TextBlock{RichText: plainRichText("content from notion")},
	}}

	cfg := Config{
		PageID:    "parent-id",
		Direction: "both",
		Conflict:  "newer_wins",
		Interval:  300,
		TrashDays: 30,
	}
	state := NewStateManager(notionDir)
	engine := NewSyncEngine(mock, cfg, dir, notionDir, state)

	ctx := context.Background()
	if err := engine.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	// should have pulled the file locally
	pulled := filepath.Join(dir, "new_page.md")
	if _, err := os.Stat(pulled); os.IsNotExist(err) {
		t.Error("expected local file to be created")
	}
}

func TestSyncDetectAction(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)

	mock := newMockAPI()
	now := time.Now()

	// page unchanged
	mock.pages["page-1"] = NotionPage{
		ID:             "page-1",
		LastEditedTime: now,
	}

	cfg := Config{Direction: "both", Conflict: "newer_wins"}
	state := NewStateManager(notionDir)
	engine := NewSyncEngine(mock, cfg, dir, notionDir, state)

	// create file with known content
	testFile := filepath.Join(dir, "test.md")
	os.WriteFile(testFile, []byte("hello"), 0644)
	hash := ContentHashBytes([]byte("hello"))
	info, _ := os.Stat(testFile)

	ps := &PageState{
		Path:        "test.md",
		NotionTime:  now.UTC().Format(time.RFC3339),
		LocalMtime:  info.ModTime().Unix(),
		ContentHash: hash,
	}

	action := engine.detectAction(context.Background(), "page-1", ps, testFile, info.ModTime().Unix())
	if action != "skip" {
		t.Errorf("expected skip (no changes), got %s", action)
	}
}

func TestWriteIndex(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)

	// create some files
	os.WriteFile(filepath.Join(dir, "alpha.md"), []byte("# Alpha\n"), 0644)
	os.WriteFile(filepath.Join(dir, "beta.md"), []byte("# Beta\n"), 0644)

	// create a subdir with a file
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0755)
	os.WriteFile(filepath.Join(sub, "gamma.md"), []byte("# Gamma\n"), 0644)
	os.WriteFile(filepath.Join(sub, "data.csv"), []byte("a,b\n"), 0644)

	mock := newMockAPI()
	cfg := DefaultConfig()
	cfg.PageID = "parent-id"
	state := NewStateManager(notionDir)
	engine := NewSyncEngine(mock, cfg, dir, notionDir, state)

	if err := engine.writeIndex(dir, "My Project"); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "INDEX.md"))
	if err != nil {
		t.Fatal(err)
	}

	content := string(data)

	// check aliases
	if !strings.Contains(content, "aliases:\n  - My Project") {
		t.Error("missing aliases frontmatter")
	}
	// check file links
	if !strings.Contains(content, "- [[alpha]]") {
		t.Error("missing alpha link")
	}
	if !strings.Contains(content, "- [[beta]]") {
		t.Error("missing beta link")
	}
	// INDEX.md should not link to itself
	if strings.Contains(content, "[[INDEX]]") {
		t.Error("INDEX.md should not list itself")
	}
	// check subdir section
	if !strings.Contains(content, "### sub/") {
		t.Error("missing sub/ section")
	}
	if !strings.Contains(content, "- [[gamma]]") {
		t.Error("missing gamma link in sub/")
	}
	if !strings.Contains(content, "- sub/data.csv") {
		t.Error("missing non-md file in sub/")
	}
}

func TestWriteIndexDisabled(t *testing.T) {
	dir := t.TempDir()
	notionDir := filepath.Join(dir, ".notion")
	os.MkdirAll(notionDir, 0755)

	os.WriteFile(filepath.Join(dir, "test.md"), []byte("# Test\n"), 0644)

	mock := newMockAPI()
	cfg := DefaultConfig()
	cfg.PageID = "parent-id"
	disabled := false
	cfg.Index = &disabled
	state := NewStateManager(notionDir)
	engine := NewSyncEngine(mock, cfg, dir, notionDir, state)

	if err := engine.writeIndex(dir, "Title"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "INDEX.md")); !os.IsNotExist(err) {
		t.Error("INDEX.md should not be created when index is disabled")
	}
}

func TestIsInDir(t *testing.T) {
	tests := []struct {
		relPath  string
		dir      string
		syncRoot string
		want     bool
	}{
		{"test.md", "/sync", "/sync", true},
		{"sub/test.md", "/sync", "/sync", false},       // root dir only matches direct children
		{"sub/test.md", "/sync/sub", "/sync", true},     // subdir match
		{"other/test.md", "/sync/sub", "/sync", false},  // wrong subdir
	}
	for _, tt := range tests {
		got := isInDir(tt.relPath, tt.dir, tt.syncRoot)
		if got != tt.want {
			t.Errorf("isInDir(%q, %q, %q) = %v, want %v", tt.relPath, tt.dir, tt.syncRoot, got, tt.want)
		}
	}
}
