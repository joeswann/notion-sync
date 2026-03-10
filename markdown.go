package main

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	numberedListRe = regexp.MustCompile(`^(\s*)\d+\.\s(.*)`)
	collapseNewlines = regexp.MustCompile(`\n{3,}`)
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

func sanitizeFilename(title string) string {
	replacer := strings.NewReplacer(
		"/", "-",
		"\\", "-",
		":", " -",
		"*", "",
		"?", "",
		"\"", "",
		"<", "",
		">", "",
		"|", "",
	)
	name := replacer.Replace(title)
	// collapse whitespace
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		name = "untitled"
	}
	return name
}
