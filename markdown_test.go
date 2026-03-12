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
		{"Hello World", "hello_world"},
		{"test: subtitle", "test_subtitle"},
		{"  spaces  everywhere  ", "spaces_everywhere"},
		{"a*b?c<d>e|f", "abcdef"},
		{"", "untitled"},
		// date normalisation
		{"21/06/2024 Meeting", "2024_06_21_meeting"},
		{"17/05/2023", "2023_05_17"},
		{"2024-03-15 Notes", "2024_03_15_notes"},
		{"2024/03/15 Notes", "2024_03_15_notes"},
		{"01.12.2023 call", "2023_12_01_call"},
		// slashes that aren't dates
		{"Referrals / Contacts", "referrals_contacts"},
		// obsidian-restricted characters
		{"[28/01/26] Post Launch Notes", "28_01_26_post_launch_notes"},
		{"[28/01/2026] Post Launch Notes", "2026_01_28_post_launch_notes"},
		{"[2601] And Studio: Website Updates", "2601_and_studio_website_updates"},
		{"Section #1 heading", "section_1_heading"},
		{"test^ref", "testref"},
		// en/em dashes, ampersand, plus
		{"Version 0.3 – Build", "version_0.3_build"},
		{"IESANZ — Proposal", "iesanz_proposal"},
		{"Content & Microsite", "content_microsite"},
		{"Cart + Quote System", "cart_quote_system"},
		// hyphens become underscores
		{"J.Hannah - Hand-off", "j.hannah_hand_off"},
		{"04-03-25 Accountant Call", "04_03_25_accountant_call"},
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

// Link block type tests

func TestBlocksToMarkdownBookmark(t *testing.T) {
	blocks := []Block{{
		Type:     "bookmark",
		Bookmark: &BookmarkBlock{URL: "https://example.com", Caption: plainRichText("Example Site")},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "<!-- notion:bookmark -->") {
		t.Errorf("missing bookmark comment, got %q", got)
	}
	if !strings.Contains(got, "[Example Site](https://example.com)") {
		t.Errorf("missing bookmark link, got %q", got)
	}
}

func TestBlocksToMarkdownBookmarkNoCaption(t *testing.T) {
	blocks := []Block{{
		Type:     "bookmark",
		Bookmark: &BookmarkBlock{URL: "https://example.com"},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "<https://example.com>") {
		t.Errorf("expected autolink for captionless bookmark, got %q", got)
	}
}

func TestBlocksToMarkdownVideo(t *testing.T) {
	blocks := []Block{{
		Type: "video",
		Video: &MediaBlock{
			Type:     "external",
			External: &FileRef{URL: "https://youtube.com/watch?v=abc"},
			Caption:  plainRichText("My Video"),
		},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "<!-- notion:video -->") {
		t.Errorf("missing video comment, got %q", got)
	}
	if !strings.Contains(got, "[My Video](https://youtube.com/watch?v=abc)") {
		t.Errorf("missing video link, got %q", got)
	}
}

func TestBlocksToMarkdownEmbed(t *testing.T) {
	blocks := []Block{{
		Type:  "embed",
		Embed: &EmbedBlock{URL: "https://twitter.com/post/123"},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "<!-- notion:embed -->") {
		t.Errorf("missing embed comment, got %q", got)
	}
	if !strings.Contains(got, "<https://twitter.com/post/123>") {
		t.Errorf("missing embed URL, got %q", got)
	}
}

func TestBlocksToMarkdownFile(t *testing.T) {
	blocks := []Block{{
		Type: "file",
		FileBlock: &MediaBlock{
			Type:     "external",
			External: &FileRef{URL: "https://example.com/doc.pdf"},
			Name:     "doc.pdf",
		},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "<!-- notion:file -->") {
		t.Errorf("missing file comment, got %q", got)
	}
	if !strings.Contains(got, "[doc.pdf](https://example.com/doc.pdf)") {
		t.Errorf("missing file link, got %q", got)
	}
}

func TestBlocksToMarkdownPDF(t *testing.T) {
	blocks := []Block{{
		Type: "pdf",
		PDF: &MediaBlock{
			Type:     "external",
			External: &FileRef{URL: "https://example.com/report.pdf"},
			Caption:  plainRichText("Annual Report"),
		},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "<!-- notion:pdf -->") {
		t.Errorf("missing pdf comment, got %q", got)
	}
	if !strings.Contains(got, "[Annual Report](https://example.com/report.pdf)") {
		t.Errorf("missing pdf link, got %q", got)
	}
}

func TestBlocksToMarkdownLinkPreview(t *testing.T) {
	blocks := []Block{{
		Type:        "link_preview",
		LinkPreview: &LinkPreview{URL: "https://github.com/org/repo/pull/42"},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "<!-- notion:link_preview -->") {
		t.Errorf("missing link_preview comment, got %q", got)
	}
	if !strings.Contains(got, "<https://github.com/org/repo/pull/42>") {
		t.Errorf("missing link_preview URL, got %q", got)
	}
}

// Round-trip tests for link types

func TestRoundTripBookmark(t *testing.T) {
	original := []Block{{
		Type:     "bookmark",
		Bookmark: &BookmarkBlock{URL: "https://example.com", Caption: plainRichText("Example")},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	if blocks[0].Type != "bookmark" {
		t.Errorf("expected bookmark, got %s", blocks[0].Type)
	}
	if blocks[0].Bookmark == nil || blocks[0].Bookmark.URL != "https://example.com" {
		t.Errorf("bookmark URL mismatch")
	}
}

func TestRoundTripBookmarkNoCaption(t *testing.T) {
	original := []Block{{
		Type:     "bookmark",
		Bookmark: &BookmarkBlock{URL: "https://example.com"},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	if blocks[0].Type != "bookmark" {
		t.Errorf("expected bookmark, got %s", blocks[0].Type)
	}
	if blocks[0].Bookmark == nil || blocks[0].Bookmark.URL != "https://example.com" {
		t.Errorf("bookmark URL mismatch")
	}
}

func TestRoundTripVideo(t *testing.T) {
	original := []Block{{
		Type: "video",
		Video: &MediaBlock{
			Type:     "external",
			External: &FileRef{URL: "https://youtube.com/watch?v=abc"},
			Caption:  plainRichText("My Video"),
		},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	if blocks[0].Type != "video" {
		t.Errorf("expected video, got %s", blocks[0].Type)
	}
	if blocks[0].Video == nil || blocks[0].Video.External == nil || blocks[0].Video.External.URL != "https://youtube.com/watch?v=abc" {
		t.Errorf("video URL mismatch")
	}
}

func TestRoundTripEmbed(t *testing.T) {
	original := []Block{{
		Type:  "embed",
		Embed: &EmbedBlock{URL: "https://twitter.com/post/123"},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	if blocks[0].Type != "embed" {
		t.Errorf("expected embed, got %s", blocks[0].Type)
	}
	if blocks[0].Embed == nil || blocks[0].Embed.URL != "https://twitter.com/post/123" {
		t.Errorf("embed URL mismatch")
	}
}

func TestRoundTripFile(t *testing.T) {
	original := []Block{{
		Type: "file",
		FileBlock: &MediaBlock{
			Type:     "external",
			External: &FileRef{URL: "https://example.com/doc.pdf"},
			Name:     "doc.pdf",
		},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	if blocks[0].Type != "file" {
		t.Errorf("expected file, got %s", blocks[0].Type)
	}
	if blocks[0].FileBlock == nil || blocks[0].FileBlock.External == nil || blocks[0].FileBlock.External.URL != "https://example.com/doc.pdf" {
		t.Errorf("file URL mismatch")
	}
}

func TestRoundTripPDF(t *testing.T) {
	original := []Block{{
		Type: "pdf",
		PDF: &MediaBlock{
			Type:     "external",
			External: &FileRef{URL: "https://example.com/report.pdf"},
			Caption:  plainRichText("Report"),
		},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	if blocks[0].Type != "pdf" {
		t.Errorf("expected pdf, got %s", blocks[0].Type)
	}
	if blocks[0].PDF == nil || blocks[0].PDF.External == nil || blocks[0].PDF.External.URL != "https://example.com/report.pdf" {
		t.Errorf("pdf URL mismatch")
	}
}

func TestRoundTripLinkPreview(t *testing.T) {
	// link_preview is read-only in API, so it should round-trip as bookmark
	original := []Block{{
		Type:        "link_preview",
		LinkPreview: &LinkPreview{URL: "https://github.com/org/repo/pull/42"},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	// link_preview can't be created via API, so it becomes a bookmark
	if blocks[0].Type != "bookmark" {
		t.Errorf("expected bookmark (from link_preview), got %s", blocks[0].Type)
	}
	if blocks[0].Bookmark == nil || blocks[0].Bookmark.URL != "https://github.com/org/repo/pull/42" {
		t.Errorf("URL mismatch")
	}
}

// Table tests

func TestBlocksToMarkdownTable(t *testing.T) {
	blocks := []Block{{
		Type:  "table",
		Table: &TableBlock{TableWidth: 2, HasColumnHeader: true},
		Children: []Block{
			{Type: "table_row", TableRow: &TableRowBlock{Cells: [][]RichText{
				plainRichText("Name"), plainRichText("Value"),
			}}},
			{Type: "table_row", TableRow: &TableRowBlock{Cells: [][]RichText{
				plainRichText("foo"), plainRichText("bar"),
			}}},
		},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "| Name | Value |") {
		t.Errorf("missing header row, got %q", got)
	}
	if !strings.Contains(got, "| --- | --- |") {
		t.Errorf("missing separator, got %q", got)
	}
	if !strings.Contains(got, "| foo | bar |") {
		t.Errorf("missing data row, got %q", got)
	}
}

func TestMarkdownToBlocksTable(t *testing.T) {
	md := "| Name | Value |\n| --- | --- |\n| foo | bar |\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}
	if blocks[0].Type != "table" {
		t.Fatalf("expected table, got %s", blocks[0].Type)
	}
	if blocks[0].Table.TableWidth != 2 {
		t.Errorf("expected width 2, got %d", blocks[0].Table.TableWidth)
	}
	if len(blocks[0].Children) != 2 {
		t.Errorf("expected 2 rows (separator skipped), got %d", len(blocks[0].Children))
	}
}

func TestRoundTripTable(t *testing.T) {
	original := []Block{{
		Type:  "table",
		Table: &TableBlock{TableWidth: 3, HasColumnHeader: true},
		Children: []Block{
			{Type: "table_row", TableRow: &TableRowBlock{Cells: [][]RichText{
				plainRichText("A"), plainRichText("B"), plainRichText("C"),
			}}},
			{Type: "table_row", TableRow: &TableRowBlock{Cells: [][]RichText{
				plainRichText("1"), plainRichText("2"), plainRichText("3"),
			}}},
			{Type: "table_row", TableRow: &TableRowBlock{Cells: [][]RichText{
				plainRichText("x"), plainRichText("y"), plainRichText("z"),
			}}},
		},
	}}
	md := BlocksToMarkdown(original)
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d: %q", len(blocks), md)
	}
	if blocks[0].Type != "table" {
		t.Errorf("expected table, got %s", blocks[0].Type)
	}
	if blocks[0].Table.TableWidth != 3 {
		t.Errorf("expected width 3, got %d", blocks[0].Table.TableWidth)
	}
	// 3 data rows (separator stripped)
	if len(blocks[0].Children) != 3 {
		t.Errorf("expected 3 rows, got %d", len(blocks[0].Children))
	}
}

func TestTableWithPipesInContent(t *testing.T) {
	blocks := []Block{{
		Type:  "table",
		Table: &TableBlock{TableWidth: 2, HasColumnHeader: true},
		Children: []Block{
			{Type: "table_row", TableRow: &TableRowBlock{Cells: [][]RichText{
				plainRichText("Col"), plainRichText("Val"),
			}}},
			{Type: "table_row", TableRow: &TableRowBlock{Cells: [][]RichText{
				plainRichText("a|b"), plainRichText("c"),
			}}},
		},
	}}
	md := BlocksToMarkdown(blocks)
	if !strings.Contains(md, "a\\|b") {
		t.Errorf("expected escaped pipe, got %q", md)
	}
	// round-trip should preserve the pipe in content
	rt := MarkdownToBlocks(md)
	if rt[0].Children[1].TableRow == nil {
		t.Fatal("missing table row")
	}
	cell := richTextToPlain(rt[0].Children[1].TableRow.Cells[0])
	if cell != "a|b" {
		t.Errorf("expected 'a|b', got %q", cell)
	}
}

func TestBlocksToMarkdownLinkToPage(t *testing.T) {
	blocks := []Block{{
		Type:       "link_to_page",
		LinkToPage: &LinkToPage{Type: "page_id", PageID: "My Linked Page"},
	}}
	got := BlocksToMarkdown(blocks)
	if !strings.Contains(got, "[[My Linked Page]]") {
		t.Errorf("expected wikilink, got %q", got)
	}
}

// Ensure typed links don't interfere with normal paragraphs
func TestNotionCommentDoesNotAffectParagraphs(t *testing.T) {
	md := "Some text with [a link](https://example.com) in a paragraph.\n"
	blocks := MarkdownToBlocks(md)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}
	if blocks[0].Type != "paragraph" {
		t.Errorf("expected paragraph, got %s", blocks[0].Type)
	}
}
