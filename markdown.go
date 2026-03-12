package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	numberedListRe   = regexp.MustCompile(`^(\s*)\d+\.\s(.*)`)
	collapseNewlines = regexp.MustCompile(`\n{3,}`)
	imageRe          = regexp.MustCompile(`^!\[([^\]]*)\]\(([^)]+)\)$`)
	wikiImageRe      = regexp.MustCompile(`^!\[\[([^\]]+)\]\]$`)
	notionTypeRe     = regexp.MustCompile(`^<!-- notion:(\w+) -->$`)
	mdLinkRe         = regexp.MustCompile(`^\[([^\]]*)\]\(([^)]+)\)$`)
	autoLinkRe       = regexp.MustCompile(`^<(https?://[^>]+)>$`)
)

// BlocksToMarkdown converts Notion blocks to markdown text, handling nesting.
func BlocksToMarkdown(blocks []Block) string {
	lines := blocksToLines(blocks, 0)
	result := strings.Join(lines, "\n")
	result = collapseNewlines.ReplaceAllString(result, "\n\n")
	return strings.TrimRight(result, "\n") + "\n"
}

func blocksToLines(blocks []Block, depth int) []string {
	indent := strings.Repeat("  ", depth)
	var lines []string

	for _, b := range blocks {
		switch b.Type {
		case "paragraph":
			if b.Paragraph != nil {
				text := richTextToMarkdown(b.Paragraph.RichText)
				if depth > 0 && text == "" {
					continue // skip empty paragraphs in nested context
				}
				lines = append(lines, indent+text)
				if depth == 0 {
					lines = append(lines, "")
				}
			}

		case "heading_1":
			if b.Heading1 != nil {
				lines = append(lines, indent+"# "+richTextToMarkdown(b.Heading1.RichText), "")
			}
		case "heading_2":
			if b.Heading2 != nil {
				lines = append(lines, indent+"## "+richTextToMarkdown(b.Heading2.RichText), "")
			}
		case "heading_3":
			if b.Heading3 != nil {
				lines = append(lines, indent+"### "+richTextToMarkdown(b.Heading3.RichText), "")
			}

		case "bulleted_list_item":
			if b.BulletedList != nil {
				lines = append(lines, indent+"- "+richTextToMarkdown(b.BulletedList.RichText))
				if len(b.Children) > 0 {
					lines = append(lines, blocksToLines(b.Children, depth+1)...)
				}
			}
		case "numbered_list_item":
			if b.NumberedList != nil {
				lines = append(lines, indent+"1. "+richTextToMarkdown(b.NumberedList.RichText))
				if len(b.Children) > 0 {
					lines = append(lines, blocksToLines(b.Children, depth+1)...)
				}
			}

		case "to_do":
			if b.ToDo != nil {
				check := " "
				if b.ToDo.Checked {
					check = "x"
				}
				lines = append(lines, fmt.Sprintf("%s- [%s] %s", indent, check, richTextToMarkdown(b.ToDo.RichText)))
				if len(b.Children) > 0 {
					lines = append(lines, blocksToLines(b.Children, depth+1)...)
				}
			}

		case "toggle":
			if b.Toggle != nil {
				// render toggles as bold text with nested children
				lines = append(lines, indent+"- **"+richTextToMarkdown(b.Toggle.RichText)+"**")
				if len(b.Children) > 0 {
					lines = append(lines, blocksToLines(b.Children, depth+1)...)
				}
			}

		case "quote":
			if b.Quote != nil {
				text := richTextToMarkdown(b.Quote.RichText)
				for _, ql := range strings.Split(text, "\n") {
					lines = append(lines, indent+"> "+ql)
				}
				if len(b.Children) > 0 {
					for _, cl := range blocksToLines(b.Children, 0) {
						if cl == "" {
							lines = append(lines, indent+">")
						} else {
							lines = append(lines, indent+"> "+cl)
						}
					}
				}
				lines = append(lines, "")
			}

		case "callout":
			if b.Callout != nil {
				emoji := ""
				if b.Callout.Icon != nil && b.Callout.Icon.Emoji != "" {
					emoji = b.Callout.Icon.Emoji + " "
				}
				text := richTextToMarkdown(b.Callout.RichText)
				lines = append(lines, indent+"> "+emoji+text)
				if len(b.Children) > 0 {
					for _, cl := range blocksToLines(b.Children, 0) {
						if cl == "" {
							lines = append(lines, indent+">")
						} else {
							lines = append(lines, indent+"> "+cl)
						}
					}
				}
				lines = append(lines, "")
			}

		case "code":
			if b.Code != nil {
				lang := b.Code.Language
				if lang == "plain text" {
					lang = ""
				}
				lines = append(lines, indent+"```"+lang)
				lines = append(lines, indent+richTextToPlain(b.Code.RichText))
				lines = append(lines, indent+"```", "")
			}

		case "image":
			if b.Image != nil {
				url := imageURL(b.Image)
				caption := richTextToPlain(b.Image.Caption)
				if url != "" {
					lines = append(lines, fmt.Sprintf("%s![%s](%s)", indent, caption, url), "")
				}
			}

		case "video":
			if b.Video != nil {
				url := mediaURL(b.Video)
				caption := richTextToPlain(b.Video.Caption)
				if url != "" {
					lines = append(lines, indent+"<!-- notion:video -->")
					if caption != "" {
						lines = append(lines, fmt.Sprintf("%s[%s](%s)", indent, caption, url), "")
					} else {
						lines = append(lines, indent+url, "")
					}
				}
			}

		case "file":
			if b.FileBlock != nil {
				url := mediaURL(b.FileBlock)
				name := b.FileBlock.Name
				if name == "" {
					name = richTextToPlain(b.FileBlock.Caption)
				}
				if name == "" {
					name = filepath.Base(url)
				}
				if url != "" {
					lines = append(lines, indent+"<!-- notion:file -->")
					lines = append(lines, fmt.Sprintf("%s[%s](%s)", indent, name, url), "")
				}
			}

		case "pdf":
			if b.PDF != nil {
				url := mediaURL(b.PDF)
				caption := richTextToPlain(b.PDF.Caption)
				if caption == "" {
					caption = filepath.Base(url)
				}
				if url != "" {
					lines = append(lines, indent+"<!-- notion:pdf -->")
					lines = append(lines, fmt.Sprintf("%s[%s](%s)", indent, caption, url), "")
				}
			}

		case "bookmark":
			if b.Bookmark != nil {
				url := b.Bookmark.URL
				caption := richTextToPlain(b.Bookmark.Caption)
				if url != "" {
					lines = append(lines, indent+"<!-- notion:bookmark -->")
					if caption != "" {
						lines = append(lines, fmt.Sprintf("%s[%s](%s)", indent, caption, url), "")
					} else {
						lines = append(lines, fmt.Sprintf("%s<%s>", indent, url), "")
					}
				}
			}

		case "embed":
			if b.Embed != nil {
				url := b.Embed.URL
				caption := richTextToPlain(b.Embed.Caption)
				if url != "" {
					lines = append(lines, indent+"<!-- notion:embed -->")
					if caption != "" {
						lines = append(lines, fmt.Sprintf("%s[%s](%s)", indent, caption, url), "")
					} else {
						lines = append(lines, fmt.Sprintf("%s<%s>", indent, url), "")
					}
				}
			}

		case "link_preview":
			if b.LinkPreview != nil && b.LinkPreview.URL != "" {
				lines = append(lines, indent+"<!-- notion:link_preview -->")
				lines = append(lines, fmt.Sprintf("%s<%s>", indent, b.LinkPreview.URL), "")
			}

		case "table":
			if b.Table != nil && len(b.Children) > 0 {
				lines = append(lines, tableToMarkdown(b, indent)...)
				lines = append(lines, "")
			}

		case "link_to_page":
			if b.LinkToPage != nil && b.LinkToPage.PageID != "" {
				// the page title will be resolved by the sync engine before
				// rendering; if not resolved, fall back to the page ID
				title := b.LinkToPage.PageID
				lines = append(lines, fmt.Sprintf("%s[[%s]]", indent, title), "")
			}

		case "divider":
			lines = append(lines, indent+"---", "")

		case "child_page":
			if b.ChildPage != nil {
				lines = append(lines, fmt.Sprintf("%s[[%s]]", indent, b.ChildPage.Title), "")
			}

		default:
			lines = append(lines, fmt.Sprintf("%s<!-- unsupported: %s -->", indent, b.Type), "")
		}
	}

	return lines
}

func richTextToMarkdown(texts []RichText) string {
	var parts []string
	for _, t := range texts {
		text := t.PlainText
		if t.Text != nil {
			text = t.Text.Content
		}
		if text == "" {
			continue
		}

		ann := t.Annotations
		if ann != nil {
			if ann.Code {
				text = "`" + text + "`"
			}
			if ann.Bold && ann.Italic {
				text = "***" + text + "***"
			} else if ann.Bold {
				text = "**" + text + "**"
			} else if ann.Italic {
				text = "*" + text + "*"
			}
			if ann.Strikethrough {
				text = "~~" + text + "~~"
			}
		}

		if t.Text != nil && t.Text.Link != nil {
			text = fmt.Sprintf("[%s](%s)", text, t.Text.Link.URL)
		}

		parts = append(parts, text)
	}
	return strings.Join(parts, "")
}

func richTextToPlain(texts []RichText) string {
	var parts []string
	for _, t := range texts {
		if t.PlainText != "" {
			parts = append(parts, t.PlainText)
		} else if t.Text != nil {
			parts = append(parts, t.Text.Content)
		}
	}
	return strings.Join(parts, "")
}

// imageURL extracts the download URL from an image block.
func imageURL(img *ImageBlock) string {
	switch img.Type {
	case "external":
		if img.External != nil {
			return img.External.URL
		}
	case "file":
		if img.File != nil {
			return img.File.URL
		}
	}
	return ""
}

// mediaURL extracts the URL from a media block (video/file/pdf).
func mediaURL(m *MediaBlock) string {
	switch m.Type {
	case "external":
		if m.External != nil {
			return m.External.URL
		}
	case "file":
		if m.File != nil {
			return m.File.URL
		}
	}
	return ""
}

// isExternalURL returns true if the path looks like an absolute URL.
func isExternalURL(path string) bool {
	return strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://")
}

// imageExtFromContentType maps a MIME type to file extension.
func imageExtFromContentType(ct string) string {
	ct = strings.Split(ct, ";")[0]
	switch ct {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/svg+xml":
		return ".svg"
	case "image/webp":
		return ".webp"
	case "image/bmp":
		return ".bmp"
	case "image/tiff":
		return ".tiff"
	default:
		return ".png"
	}
}

// mimeFromExt returns a MIME type for common image extensions.
func mimeFromExt(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".tiff", ".tif":
		return "image/tiff"
	default:
		return "application/octet-stream"
	}
}

// tableToMarkdown renders a Notion table block (with children) as a markdown table.
func tableToMarkdown(b Block, indent string) []string {
	var lines []string
	rows := b.Children
	if len(rows) == 0 {
		return lines
	}

	for rowIdx, row := range rows {
		if row.TableRow == nil {
			continue
		}
		var cells []string
		for _, cell := range row.TableRow.Cells {
			text := richTextToMarkdown(cell)
			// escape pipes in cell content
			text = strings.ReplaceAll(text, "|", "\\|")
			cells = append(cells, text)
		}
		lines = append(lines, indent+"| "+strings.Join(cells, " | ")+" |")

		// add separator after header row
		if rowIdx == 0 {
			var sep []string
			for range cells {
				sep = append(sep, "---")
			}
			lines = append(lines, indent+"| "+strings.Join(sep, " | ")+" |")
		}
	}
	return lines
}

// parseMarkdownTable parses a markdown table starting at line i.
// Returns the parsed table block and the next line index.
func parseMarkdownTable(lines []string, i, indentLevel int) (Block, int) {
	var rows [][]string
	startI := i

	for i < len(lines) {
		line := stripIndent(lines[i], indentLevel)
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") {
			break
		}
		cells := parseTableRow(trimmed)
		// skip separator rows (all cells are just dashes/colons)
		if isSeparatorRow(cells) {
			i++
			continue
		}
		rows = append(rows, cells)
		i++
	}

	if len(rows) == 0 {
		return Block{}, startI
	}

	// determine table width from the widest row
	width := 0
	for _, row := range rows {
		if len(row) > width {
			width = len(row)
		}
	}

	// build table block with children
	var children []Block
	for _, row := range rows {
		var cells [][]RichText
		for j := 0; j < width; j++ {
			if j < len(row) {
				// unescape pipes
				text := strings.ReplaceAll(row[j], "\\|", "|")
				cells = append(cells, parseInlineMarkdown(text))
			} else {
				cells = append(cells, []RichText{})
			}
		}
		children = append(children, Block{
			Type:     "table_row",
			TableRow: &TableRowBlock{Cells: cells},
		})
	}

	hasHeader := len(rows) > 0
	block := Block{
		Type: "table",
		Table: &TableBlock{
			TableWidth:      width,
			HasColumnHeader: hasHeader,
		},
		Children: children,
	}
	return block, i
}

func parseTableRow(line string) []string {
	// strip leading/trailing pipes
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "|") {
		line = line[1:]
	}
	if strings.HasSuffix(line, "|") {
		line = line[:len(line)-1]
	}

	// split on unescaped pipes
	var cells []string
	var current strings.Builder
	runes := []rune(line)
	for j := 0; j < len(runes); j++ {
		if runes[j] == '\\' && j+1 < len(runes) && runes[j+1] == '|' {
			current.WriteString("\\|")
			j++ // skip the pipe
		} else if runes[j] == '|' {
			cells = append(cells, strings.TrimSpace(current.String()))
			current.Reset()
		} else {
			current.WriteRune(runes[j])
		}
	}
	cells = append(cells, strings.TrimSpace(current.String()))
	return cells
}

func isSeparatorRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		trimmed := strings.Trim(c, " -:")
		if trimmed != "" {
			return false
		}
	}
	return true
}

// extractLink parses a markdown link [text](url) or autolink <url> or bare URL.
// Returns the URL and display text (text may be empty for bare URLs).
func extractLink(line string) (url, text string) {
	if m := mdLinkRe.FindStringSubmatch(line); m != nil {
		return m[2], m[1]
	}
	if m := autoLinkRe.FindStringSubmatch(line); m != nil {
		return m[1], ""
	}
	trimmed := strings.TrimSpace(line)
	if isExternalURL(trimmed) {
		return trimmed, ""
	}
	return "", ""
}

// linkToBlock creates the appropriate Notion block for a typed link.
func linkToBlock(notionType, url, text string) Block {
	caption := plainRichText(text)
	if text == "" {
		caption = nil
	}

	switch notionType {
	case "bookmark":
		return Block{Type: "bookmark", Bookmark: &BookmarkBlock{URL: url, Caption: caption}}
	case "video":
		return Block{Type: "video", Video: &MediaBlock{
			Type: "external", External: &FileRef{URL: url}, Caption: caption,
		}}
	case "file":
		name := text
		if name == "" {
			name = filepath.Base(url)
		}
		return Block{Type: "file", FileBlock: &MediaBlock{
			Type: "external", External: &FileRef{URL: url}, Caption: caption, Name: name,
		}}
	case "pdf":
		return Block{Type: "pdf", PDF: &MediaBlock{
			Type: "external", External: &FileRef{URL: url}, Caption: caption,
		}}
	case "embed":
		return Block{Type: "embed", Embed: &EmbedBlock{URL: url, Caption: caption}}
	case "link_preview":
		// link_preview is read-only in the API; fall back to bookmark
		return Block{Type: "bookmark", Bookmark: &BookmarkBlock{URL: url, Caption: caption}}
	default:
		// unknown type, create a bookmark as the safest default
		return Block{Type: "bookmark", Bookmark: &BookmarkBlock{URL: url, Caption: caption}}
	}
}

// MarkdownToBlocks converts markdown text to Notion blocks, handling nesting via indentation.
func MarkdownToBlocks(md string) []Block {
	lines := strings.Split(md, "\n")
	blocks, _ := parseBlocks(lines, 0, 0)
	return blocks
}

// parseBlocks parses lines starting at index i, at the given indent level.
// Returns parsed blocks and the next line index to process.
func parseBlocks(lines []string, i, indentLevel int) ([]Block, int) {
	var blocks []Block

	for i < len(lines) {
		line := lines[i]

		// code block (only at current indent or deeper)
		trimmed := strings.TrimLeft(line, " \t")
		currentIndent := countIndent(line)

		if currentIndent < indentLevel && trimmed != "" {
			// we've dedented past our level, return to parent
			break
		}

		// strip the indent we expect
		content := stripIndent(line, indentLevel)

		// code block
		if strings.HasPrefix(content, "```") {
			lang := strings.TrimPrefix(content, "```")
			if lang == "" {
				lang = "plain text"
			}
			var codeLines []string
			i++
			for i < len(lines) {
				cl := stripIndent(lines[i], indentLevel)
				if strings.HasPrefix(cl, "```") {
					break
				}
				codeLines = append(codeLines, cl)
				i++
			}
			i++ // skip closing ```
			blocks = append(blocks, Block{
				Type: "code",
				Code: &CodeBlock{
					RichText: plainRichText(strings.Join(codeLines, "\n")),
					Language: lang,
				},
			})
			continue
		}

		// divider
		if content == "---" || content == "***" || content == "___" {
			blocks = append(blocks, Block{Type: "divider", Divider: &struct{}{}})
			i++
			continue
		}

		// markdown table (starts with |)
		if strings.HasPrefix(content, "|") {
			table, nextI := parseMarkdownTable(lines, i, indentLevel)
			if table.Type == "table" {
				blocks = append(blocks, table)
				i = nextI
				continue
			}
		}

		// headings
		if strings.HasPrefix(content, "# ") {
			blocks = append(blocks, Block{
				Type:     "heading_1",
				Heading1: &TextBlock{RichText: parseInlineMarkdown(strings.TrimPrefix(content, "# "))},
			})
			i++
			continue
		}
		if strings.HasPrefix(content, "## ") {
			blocks = append(blocks, Block{
				Type:     "heading_2",
				Heading2: &TextBlock{RichText: parseInlineMarkdown(strings.TrimPrefix(content, "## "))},
			})
			i++
			continue
		}
		if strings.HasPrefix(content, "### ") {
			blocks = append(blocks, Block{
				Type:     "heading_3",
				Heading3: &TextBlock{RichText: parseInlineMarkdown(strings.TrimPrefix(content, "### "))},
			})
			i++
			continue
		}

		// notion type hint: <!-- notion:TYPE --> followed by a link/URL
		if m := notionTypeRe.FindStringSubmatch(content); m != nil {
			notionType := m[1]
			// peek at the next non-empty line for the URL/link
			j := i + 1
			for j < len(lines) && strings.TrimSpace(stripIndent(lines[j], indentLevel)) == "" {
				j++
			}
			if j < len(lines) {
				nextLine := stripIndent(lines[j], indentLevel)
				url, text := extractLink(nextLine)
				if url != "" {
					block := linkToBlock(notionType, url, text)
					blocks = append(blocks, block)
					i = j + 1
					continue
				}
			}
			// no valid link follows, skip the comment line
			i++
			continue
		}

		// blockquote
		if strings.HasPrefix(content, "> ") || content == ">" {
			var quoteLines []string
			for i < len(lines) {
				ql := stripIndent(lines[i], indentLevel)
				if strings.HasPrefix(ql, "> ") {
					quoteLines = append(quoteLines, strings.TrimPrefix(ql, "> "))
				} else if ql == ">" {
					quoteLines = append(quoteLines, "")
				} else {
					break
				}
				i++
			}
			blocks = append(blocks, Block{
				Type:  "quote",
				Quote: &TextBlock{RichText: parseInlineMarkdown(strings.Join(quoteLines, "\n"))},
			})
			continue
		}

		// to-do
		if strings.HasPrefix(content, "- [x] ") || strings.HasPrefix(content, "- [ ] ") {
			checked := strings.HasPrefix(content, "- [x] ")
			text := content[6:]
			block := Block{
				Type: "to_do",
				ToDo: &ToDoBlock{
					RichText: parseInlineMarkdown(text),
					Checked:  checked,
				},
			}
			i++
			// check for nested children
			children, nextI := parseBlocks(lines, i, indentLevel+1)
			if len(children) > 0 {
				block.Children = children
			}
			blocks = append(blocks, block)
			i = nextI
			continue
		}

		// bullet list
		if strings.HasPrefix(content, "- ") || strings.HasPrefix(content, "* ") {
			text := content[2:]
			block := Block{
				Type:         "bulleted_list_item",
				BulletedList: &TextBlock{RichText: parseInlineMarkdown(text)},
			}
			i++
			children, nextI := parseBlocks(lines, i, indentLevel+1)
			if len(children) > 0 {
				block.Children = children
			}
			blocks = append(blocks, block)
			i = nextI
			continue
		}

		// numbered list
		if m := numberedListRe.FindStringSubmatch(content); m != nil {
			text := m[2]
			block := Block{
				Type:         "numbered_list_item",
				NumberedList: &TextBlock{RichText: parseInlineMarkdown(text)},
			}
			i++
			children, nextI := parseBlocks(lines, i, indentLevel+1)
			if len(children) > 0 {
				block.Children = children
			}
			blocks = append(blocks, block)
			i = nextI
			continue
		}

		// image ![alt](path) or ![[file.png]]
		if m := imageRe.FindStringSubmatch(content); m != nil {
			caption := m[1]
			src := m[2]
			block := Block{Type: "image", Image: &ImageBlock{Caption: plainRichText(caption)}}
			if isExternalURL(src) {
				block.Image.Type = "external"
				block.Image.External = &FileRef{URL: src}
			} else {
				// local file — mark for upload by sync engine
				block.Image.Type = "local"
				block.Image.External = &FileRef{URL: src} // stash path in URL field
			}
			blocks = append(blocks, block)
			i++
			continue
		}
		if m := wikiImageRe.FindStringSubmatch(content); m != nil {
			block := Block{Type: "image", Image: &ImageBlock{
				Type:     "local",
				External: &FileRef{URL: m[1]}, // stash filename
			}}
			blocks = append(blocks, block)
			i++
			continue
		}

		// empty line
		if strings.TrimSpace(content) == "" {
			i++
			continue
		}

		// paragraph (default)
		blocks = append(blocks, Block{
			Type:      "paragraph",
			Paragraph: &TextBlock{RichText: parseInlineMarkdown(content)},
		})
		i++
	}

	return blocks, i
}

func countIndent(line string) int {
	count := 0
	for _, ch := range line {
		if ch == ' ' {
			count++
		} else if ch == '\t' {
			count += 2
		} else {
			break
		}
	}
	return count / 2
}

func stripIndent(line string, levels int) string {
	chars := levels * 2
	stripped := 0
	for i, ch := range line {
		if stripped >= chars {
			return line[i:]
		}
		if ch == ' ' {
			stripped++
		} else if ch == '\t' {
			stripped += 2
		} else {
			return line[i:]
		}
	}
	return ""
}

func plainRichText(text string) []RichText {
	if text == "" {
		return []RichText{}
	}
	return []RichText{{
		Type: "text",
		Text: &TextContent{Content: text},
	}}
}

// parseInlineMarkdown handles bold, italic, code, strikethrough, links, and wikilinks.
// Uses a character-by-character approach to handle overlapping patterns correctly.
func parseInlineMarkdown(text string) []RichText {
	if text == "" {
		return []RichText{}
	}

	var result []RichText
	var plain strings.Builder
	runes := []rune(text)
	n := len(runes)
	i := 0

	flushPlain := func() {
		if plain.Len() > 0 {
			result = append(result, RichText{
				Type: "text",
				Text: &TextContent{Content: plain.String()},
			})
			plain.Reset()
		}
	}

	for i < n {
		// wikilink [[...]]
		if i+1 < n && runes[i] == '[' && runes[i+1] == '[' {
			if end := findClosing(runes, i+2, "]]"); end >= 0 {
				flushPlain()
				content := string(runes[i+2 : end])
				result = append(result, RichText{
					Type: "text",
					Text: &TextContent{Content: content},
				})
				i = end + 2
				continue
			}
		}

		// markdown link [text](url)
		if runes[i] == '[' {
			if textEnd := findClosingBracket(runes, i+1, ']'); textEnd >= 0 {
				if textEnd+1 < n && runes[textEnd+1] == '(' {
					if urlEnd := findClosingBracket(runes, textEnd+2, ')'); urlEnd >= 0 {
						flushPlain()
						linkText := string(runes[i+1 : textEnd])
						linkURL := string(runes[textEnd+2 : urlEnd])
						result = append(result, RichText{
							Type: "text",
							Text: &TextContent{
								Content: linkText,
								Link:    &Link{URL: linkURL},
							},
						})
						i = urlEnd + 1
						continue
					}
				}
			}
		}

		// inline code `...`
		if runes[i] == '`' {
			if end := indexRune(runes, i+1, '`'); end >= 0 {
				flushPlain()
				result = append(result, RichText{
					Type:        "text",
					Text:        &TextContent{Content: string(runes[i+1 : end])},
					Annotations: &Annotations{Code: true},
				})
				i = end + 1
				continue
			}
		}

		// bold+italic ***...***
		if i+2 < n && runes[i] == '*' && runes[i+1] == '*' && runes[i+2] == '*' {
			if end := findClosing(runes, i+3, "***"); end >= 0 {
				flushPlain()
				result = append(result, RichText{
					Type:        "text",
					Text:        &TextContent{Content: string(runes[i+3 : end])},
					Annotations: &Annotations{Bold: true, Italic: true},
				})
				i = end + 3
				continue
			}
		}

		// bold **...**
		if i+1 < n && runes[i] == '*' && runes[i+1] == '*' {
			if end := findClosing(runes, i+2, "**"); end >= 0 {
				flushPlain()
				result = append(result, RichText{
					Type:        "text",
					Text:        &TextContent{Content: string(runes[i+2 : end])},
					Annotations: &Annotations{Bold: true},
				})
				i = end + 2
				continue
			}
		}

		// italic *...*
		if runes[i] == '*' {
			if end := indexRune(runes, i+1, '*'); end >= 0 && end > i+1 {
				flushPlain()
				result = append(result, RichText{
					Type:        "text",
					Text:        &TextContent{Content: string(runes[i+1 : end])},
					Annotations: &Annotations{Italic: true},
				})
				i = end + 1
				continue
			}
		}

		// strikethrough ~~...~~
		if i+1 < n && runes[i] == '~' && runes[i+1] == '~' {
			if end := findClosing(runes, i+2, "~~"); end >= 0 {
				flushPlain()
				result = append(result, RichText{
					Type:        "text",
					Text:        &TextContent{Content: string(runes[i+2 : end])},
					Annotations: &Annotations{Strikethrough: true},
				})
				i = end + 2
				continue
			}
		}

		plain.WriteRune(runes[i])
		i++
	}

	flushPlain()

	if len(result) == 0 {
		return plainRichText(text)
	}
	return result
}

func findClosing(runes []rune, start int, marker string) int {
	markerRunes := []rune(marker)
	mLen := len(markerRunes)
	for i := start; i <= len(runes)-mLen; i++ {
		match := true
		for j := 0; j < mLen; j++ {
			if runes[i+j] != markerRunes[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func findClosingBracket(runes []rune, start int, ch rune) int {
	for i := start; i < len(runes); i++ {
		if runes[i] == ch {
			return i
		}
	}
	return -1
}

func indexRune(runes []rune, start int, ch rune) int {
	for i := start; i < len(runes); i++ {
		if runes[i] == ch {
			return i
		}
	}
	return -1
}

// datePatterns normalises common date formats to YYYY_MM_DD.
var datePatterns = []*regexp.Regexp{
	// DD/MM/YYYY or DD-MM-YYYY or DD.MM.YYYY (day 1-31, month 1-12, year 2000+)
	regexp.MustCompile(`\b(\d{1,2})[/\-.](\d{1,2})[/\-.](\d{4})\b`),
	// YYYY/MM/DD or YYYY-MM-DD or YYYY.MM.DD
	regexp.MustCompile(`\b(\d{4})[/\-.](\d{1,2})[/\-.](\d{1,2})\b`),
}

func normaliseDates(s string) string {
	// YYYY/MM/DD variants first (so we don't misinterpret)
	s = datePatterns[1].ReplaceAllStringFunc(s, func(m string) string {
		parts := datePatterns[1].FindStringSubmatch(m)
		return fmt.Sprintf("%s_%02s_%02s", parts[1], parts[2], parts[3])
	})
	// DD/MM/YYYY variants
	s = datePatterns[0].ReplaceAllStringFunc(s, func(m string) string {
		parts := datePatterns[0].FindStringSubmatch(m)
		y, mo, d := parts[3], parts[2], parts[1]
		// only rewrite if year looks valid
		if y >= "2000" && y <= "2099" {
			return fmt.Sprintf("%s_%02s_%02s", y, mo, d)
		}
		return m
	})
	return s
}

func sanitizeFilename(title string) string {
	// normalise dates before replacing slashes
	title = normaliseDates(title)

	replacer := strings.NewReplacer(
		"/", " ",
		"\\", " ",
		":", " ",
		"-", " ",
		"*", "",
		"?", "",
		"\"", "",
		"<", "",
		">", "",
		"|", "",
		"#", "",
		"[", "",
		"]", "",
		"^", "",
		"–", " ", // en dash
		"—", " ", // em dash
		"&", " ",
		"+", " ",
	)
	name := replacer.Replace(title)
	// collapse whitespace into underscores
	name = strings.Join(strings.Fields(name), "_")
	// collapse repeated underscores
	for strings.Contains(name, "__") {
		name = strings.ReplaceAll(name, "__", "_")
	}
	// trim leading/trailing underscores
	name = strings.Trim(name, "_")
	// lowercase
	name = strings.ToLower(name)
	if name == "" {
		name = "untitled"
	}
	return name
}
