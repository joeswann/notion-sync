package main

import (
	"strings"
	"testing"
)

func TestBlocksToMarkdownParagraph(t *testing.T) {
	blocks := []Block{{
		Type:      "paragraph",
		Paragraph: &TextBlock{RichText: plainRichText("Hello world")},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "Hello world") {
		t.Errorf("expected 'Hello world', got %q", got)
	}
}

func TestBlocksToMarkdownHeadings(t *testing.T) {
	blocks := []Block{
		{Type: "heading_1", Heading1: &TextBlock{RichText: plainRichText("H1")}},
		{Type: "heading_2", Heading2: &TextBlock{RichText: plainRichText("H2")}},
		{Type: "heading_3", Heading3: &TextBlock{RichText: plainRichText("H3")}},
	}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "# H1") {
		t.Errorf("missing h1")
	}
	if !strings.Contains(got, "## H2") {
		t.Errorf("missing h2")
	}
	if !strings.Contains(got, "### H3") {
		t.Errorf("missing h3")
	}
}

func TestBlocksToMarkdownBulletList(t *testing.T) {
	blocks := []Block{{
		Type:         "bulleted_list_item",
		BulletedList: &TextBlock{RichText: plainRichText("item one")},
	}, {
		Type:         "bulleted_list_item",
		BulletedList: &TextBlock{RichText: plainRichText("item two")},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "- item one") || !strings.Contains(got, "- item two") {
		t.Errorf("unexpected: %q", got)
	}
}

func TestBlocksToMarkdownNestedList(t *testing.T) {
	blocks := []Block{{
		Type:         "bulleted_list_item",
		BulletedList: &TextBlock{RichText: plainRichText("parent")},
		Children: []Block{{
			Type:         "bulleted_list_item",
			BulletedList: &TextBlock{RichText: plainRichText("child")},
		}},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "- parent") {
		t.Errorf("missing parent")
	}
	if !strings.Contains(got, "  - child") {
		t.Errorf("missing indented child, got %q", got)
	}
}

func TestBlocksToMarkdownToDo(t *testing.T) {
	blocks := []Block{
		{Type: "to_do", ToDo: &ToDoBlock{RichText: plainRichText("unchecked"), Checked: false}},
		{Type: "to_do", ToDo: &ToDoBlock{RichText: plainRichText("checked"), Checked: true}},
	}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "- [ ] unchecked") {
		t.Errorf("missing unchecked todo")
	}
	if !strings.Contains(got, "- [x] checked") {
		t.Errorf("missing checked todo")
	}
}

func TestBlocksToMarkdownCodeBlock(t *testing.T) {
	blocks := []Block{{
		Type: "code",
		Code: &CodeBlock{
			RichText: plainRichText("fmt.Println(\"hello\")"),
			Language: "go",
		},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "```go") {
		t.Errorf("missing language marker")
	}
	if !strings.Contains(got, "fmt.Println") {
		t.Errorf("missing code content")
	}
}

func TestBlocksToMarkdownPlainTextCode(t *testing.T) {
	blocks := []Block{{
		Type: "code",
		Code: &CodeBlock{
			RichText: plainRichText("some text"),
			Language: "plain text",
		},
	}}
	got := BlocksToMarkdown(blocks)
	// plain text language should produce ``` without language
	if strings.Contains(got, "```plain") {
		t.Errorf("plain text should not appear as language, got %q", got)
	}
}

func TestBlocksToMarkdownDivider(t *testing.T) {
	blocks := []Block{{Type: "divider", Divider: &struct{}{}}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "---") {
		t.Errorf("missing divider")
	}
}

func TestBlocksToMarkdownQuote(t *testing.T) {
	blocks := []Block{{
		Type:  "quote",
		Quote: &TextBlock{RichText: plainRichText("a quote")},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "> a quote") {
		t.Errorf("missing quote, got %q", got)
	}
}

func TestMarkdownToBlocksParagraph(t *testing.T) {
	blocks := MarkdownToBlocks("Hello world\n")
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}
	if blocks[0].Type != "paragraph" {
		t.Errorf("expected paragraph, got %s", blocks[0].Type)
	}
}

func TestMarkdownToBlocksHeadings(t *testing.T) {
	md := "# H1\n\n## H2\n\n### H3\n"
	blocks := MarkdownToBlocks(md)
	types := []string{}
	for _, b := range blocks {
		types = append(types, b.Type)
	}
	expected := []string{"heading_1", "heading_2", "heading_3"}
	for i, e := range expected {
		if i >= len(types) || types[i] != e {
			t.Errorf("block %d: got %v, want %s", i, types, e)
		}
	}
}

func TestMarkdownToBlocksBulletList(t *testing.T) {
	md := "- item one\n- item two\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}
	for _, b := range blocks {
		if b.Type != "bulleted_list_item" {
			t.Errorf("expected bulleted_list_item, got %s", b.Type)
		}
	}
}

func TestMarkdownToBlocksNestedList(t *testing.T) {
	md := "- parent\n  - child\n  - child2\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 top-level block, got %d", len(blocks))
	}
	if len(blocks[0].Children) != 2 {
		t.Errorf("expected 2 children, got %d", len(blocks[0].Children))
	}
}

func TestMarkdownToBlocksCodeBlock(t *testing.T) {
	md := "```go\nfmt.Println()\n```\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}
	if blocks[0].Type != "code" {
		t.Errorf("expected code, got %s", blocks[0].Type)
	}
	if blocks[0].Code.Language != "go" {
		t.Errorf("expected go language, got %s", blocks[0].Code.Language)
	}
}

func TestMarkdownToBlocksCodeBlockPlainText(t *testing.T) {
	md := "```\nsome text\n```\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}
	if blocks[0].Code.Language != "plain text" {
		t.Errorf("expected 'plain text', got %q", blocks[0].Code.Language)
	}
}

func TestMarkdownToBlocksToDo(t *testing.T) {
	md := "- [ ] unchecked\n- [x] checked\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}
	if blocks[0].ToDo.Checked {
		t.Error("first should be unchecked")
	}
	if !blocks[1].ToDo.Checked {
		t.Error("second should be checked")
	}
}

func TestMarkdownToBlocksDivider(t *testing.T) {
	md := "---\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 || blocks[0].Type != "divider" {
		t.Errorf("expected divider block")
	}
}

func TestMarkdownToBlocksQuote(t *testing.T) {
	md := "> quoted text\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 || blocks[0].Type != "quote" {
		t.Errorf("expected quote block, got %v", blocks)
	}
}

// Inline formatting tests

func TestInlineMarkdownBold(t *testing.T) {
	result := parseInlineMarkdown("some **bold** text")
	found := false
	for _, r := range result {
		if r.Annotations != nil && r.Annotations.Bold && r.Text.Content == "bold" {
			found = true
		}
	}
	if !found {
		t.Error("expected bold annotation")
	}
}

func TestInlineMarkdownItalic(t *testing.T) {
	result := parseInlineMarkdown("some *italic* text")
	found := false
	for _, r := range result {
		if r.Annotations != nil && r.Annotations.Italic && r.Text.Content == "italic" {
			found = true
		}
	}
	if !found {
		t.Error("expected italic annotation")
	}
}

func TestInlineMarkdownBoldItalic(t *testing.T) {
	result := parseInlineMarkdown("***bold and italic***")
	found := false
	for _, r := range result {
		if r.Annotations != nil && r.Annotations.Bold && r.Annotations.Italic {
			found = true
		}
	}
	if !found {
		t.Error("expected bold+italic annotation")
	}
}

func TestInlineMarkdownCode(t *testing.T) {
	result := parseInlineMarkdown("use `fmt.Println` here")
	found := false
	for _, r := range result {
		if r.Annotations != nil && r.Annotations.Code && r.Text.Content == "fmt.Println" {
			found = true
		}
	}
	if !found {
		t.Error("expected code annotation")
	}
}

func TestInlineMarkdownStrikethrough(t *testing.T) {
	result := parseInlineMarkdown("~~deleted~~")
	found := false
	for _, r := range result {
		if r.Annotations != nil && r.Annotations.Strikethrough && r.Text.Content == "deleted" {
			found = true
		}
	}
	if !found {
		t.Error("expected strikethrough annotation")
	}
}

func TestInlineMarkdownLink(t *testing.T) {
	result := parseInlineMarkdown("[click](https://example.com)")
	found := false
	for _, r := range result {
		if r.Text != nil && r.Text.Link != nil && r.Text.Link.URL == "https://example.com" {
			found = true
		}
	}
	if !found {
		t.Error("expected link")
	}
}

func TestInlineMarkdownWikilink(t *testing.T) {
	result := parseInlineMarkdown("see [[My Page]]")
	found := false
	for _, r := range result {
		if r.Text != nil && r.Text.Content == "My Page" {
			found = true
		}
	}
	if !found {
		t.Error("expected wikilink content")
	}
}

func TestSanitizeFilename(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Hello World", "Hello World"},
		{"test/file", "test-file"},
		{"test: subtitle", "test - subtitle"},
		{"  spaces  everywhere  ", "spaces everywhere"},
		{"a*b?c<d>e|f", "abcdef"},
		{"", "untitled"},
	}
	for _, tt := range tests {
		got := sanitizeFilename(tt.input)
		if got != tt.expected {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

// Round-trip test: blocks -> markdown -> blocks should preserve structure
func TestRoundTripBasic(t *testing.T) {
	original := []Block{
		{Type: "heading_1", Heading1: &TextBlock{RichText: plainRichText("Title")}},
		{Type: "paragraph", Paragraph: &TextBlock{RichText: plainRichText("Some text here.")}},
		{Type: "bulleted_list_item", BulletedList: &TextBlock{RichText: plainRichText("item")}},
	}

	md := BlocksToMarkdown(original)
	roundTripped := MarkdownToBlocks(md)

	if len(roundTripped) != 3 {
		t.Fatalf("expected 3 blocks, got %d", len(roundTripped))
	}
	expectedTypes := []string{"heading_1", "paragraph", "bulleted_list_item"}
	for i, et := range expectedTypes {
		if roundTripped[i].Type != et {
			t.Errorf("block %d: got %s, want %s", i, roundTripped[i].Type, et)
		}
	}
}

func TestMarkdownToBlocksEmpty(t *testing.T) {
	blocks := MarkdownToBlocks("")
	if len(blocks) != 0 {
		t.Errorf("expected 0 blocks for empty input, got %d", len(blocks))
	}
}
