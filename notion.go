package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	notionAPI     = "https://api.notion.com/v1"
	notionVersion = "2026-03-11"
	maxRetries    = 3
)

type NotionClient struct {
	token      string
	httpClient *http.Client
	mu         sync.Mutex
	lastReq    time.Time
}

// NotionAPI is the interface used by SyncEngine for testability.
type NotionAPI interface {
	GetPage(ctx context.Context, pageID string) (NotionPage, error)
	GetBlockChildren(ctx context.Context, blockID string) ([]Block, error)
	GetBlockChildrenRecursive(ctx context.Context, blockID string, maxDepth int) ([]Block, error)
	AppendBlocks(ctx context.Context, parentID string, blocks []Block) ([]Block, error)
	DeleteBlock(ctx context.Context, blockID string) error
	CreatePage(ctx context.Context, parentID, title string, blocks []Block) (NotionPage, error)
	UpdatePageTitle(ctx context.Context, pageID, title string) error
	ReplacePageContent(ctx context.Context, pageID string, blocks []Block) error
	CreateComment(ctx context.Context, pageID, text string) error
	GetComments(ctx context.Context, pageID string) ([]Comment, error)
	UploadFile(ctx context.Context, filename, contentType string, data []byte) (FileUploadResponse, error)
	DownloadFile(ctx context.Context, url string) ([]byte, string, error)
}

func NewNotionClient(token string) *NotionClient {
	return &NotionClient{
		token:      token,
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *NotionClient) rateLimit() {
	c.mu.Lock()
	defer c.mu.Unlock()
	since := time.Since(c.lastReq)
	if since < 350*time.Millisecond {
		time.Sleep(350*time.Millisecond - since)
	}
	c.lastReq = time.Now()
}

func (c *NotionClient) do(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	return c.doWithRetry(ctx, method, path, body, 0)
}

func (c *NotionClient) doWithRetry(ctx context.Context, method, path string, body any, attempt int) (json.RawMessage, error) {
	c.rateLimit()

	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, notionAPI+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Notion-Version", notionVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == 429 {
		if attempt >= maxRetries {
			return nil, fmt.Errorf("notion API rate limited after %d retries", maxRetries)
		}
		wait := 2 * time.Second
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if secs, err := strconv.Atoi(ra); err == nil {
				wait = time.Duration(secs) * time.Second
			}
		}
		log.Printf("rate limited, waiting %s (attempt %d/%d)", wait, attempt+1, maxRetries)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return c.doWithRetry(ctx, method, path, body, attempt+1)
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("notion API %s %s: %d %s", method, path, resp.StatusCode, string(respBody))
	}

	return json.RawMessage(respBody), nil
}

// Page types

type NotionPage struct {
	ID             string    `json:"id"`
	LastEditedTime time.Time `json:"last_edited_time"`
	Properties     struct {
		Title struct {
			Title []RichText `json:"title"`
		} `json:"title"`
	} `json:"properties"`
	Parent struct {
		Type   string `json:"type"`
		PageID string `json:"page_id"`
	} `json:"parent"`
}

func (p NotionPage) TitleText() string {
	var parts []string
	for _, t := range p.Properties.Title.Title {
		parts = append(parts, t.PlainText)
	}
	return strings.Join(parts, "")
}

// Block types

type Block struct {
	ID             string          `json:"id,omitempty"`
	Type           string          `json:"type"`
	HasChildren    bool            `json:"has_children,omitempty"`
	LastEditedTime time.Time       `json:"last_edited_time,omitempty"`
	Paragraph      *TextBlock      `json:"paragraph,omitempty"`
	Heading1       *TextBlock      `json:"heading_1,omitempty"`
	Heading2       *TextBlock      `json:"heading_2,omitempty"`
	Heading3       *TextBlock      `json:"heading_3,omitempty"`
	BulletedList   *TextBlock      `json:"bulleted_list_item,omitempty"`
	NumberedList   *TextBlock      `json:"numbered_list_item,omitempty"`
	ToDo           *ToDoBlock      `json:"to_do,omitempty"`
	Toggle         *TextBlock      `json:"toggle,omitempty"`
	Quote          *TextBlock      `json:"quote,omitempty"`
	Callout        *CalloutBlock   `json:"callout,omitempty"`
	Code           *CodeBlock      `json:"code,omitempty"`
	Image          *ImageBlock     `json:"image,omitempty"`
	Video          *MediaBlock     `json:"video,omitempty"`
	FileBlock      *MediaBlock     `json:"file,omitempty"`
	PDF            *MediaBlock     `json:"pdf,omitempty"`
	Bookmark       *BookmarkBlock  `json:"bookmark,omitempty"`
	Embed          *EmbedBlock     `json:"embed,omitempty"`
	LinkPreview    *LinkPreview    `json:"link_preview,omitempty"`
	Table          *TableBlock     `json:"table,omitempty"`
	TableRow       *TableRowBlock  `json:"table_row,omitempty"`
	LinkToPage     *LinkToPage     `json:"link_to_page,omitempty"`
	Divider        *struct{}       `json:"divider,omitempty"`
	ChildPage      *ChildPageBlock `json:"child_page,omitempty"`
	Children       []Block         `json:"-"` // populated by recursive fetch, not serialized
}

type TextBlock struct {
	RichText []RichText `json:"rich_text"`
	Children []Block    `json:"children,omitempty"` // for API create with nested blocks
}

type ToDoBlock struct {
	RichText []RichText `json:"rich_text"`
	Checked  bool       `json:"checked"`
	Children []Block    `json:"children,omitempty"`
}

type CalloutBlock struct {
	RichText []RichText `json:"rich_text"`
	Icon     *Icon      `json:"icon,omitempty"`
}

type Icon struct {
	Type  string `json:"type"`
	Emoji string `json:"emoji,omitempty"`
}

type CodeBlock struct {
	RichText []RichText `json:"rich_text"`
	Language string     `json:"language"`
}

type ImageBlock struct {
	Type       string      `json:"type"`                  // "external", "file", or "file_upload"
	External   *FileRef    `json:"external,omitempty"`
	File       *FileRef    `json:"file,omitempty"`
	FileUpload *FileUpload `json:"file_upload,omitempty"`
	Caption    []RichText  `json:"caption,omitempty"`
}

// MediaBlock is used by video, file, and pdf blocks which share the same
// structure: a file reference (external/Notion-hosted) plus optional caption.
type MediaBlock struct {
	Type     string     `json:"type"`
	External *FileRef   `json:"external,omitempty"`
	File     *FileRef   `json:"file,omitempty"`
	Caption  []RichText `json:"caption,omitempty"`
	Name     string     `json:"name,omitempty"` // file block only
}

type BookmarkBlock struct {
	URL     string     `json:"url"`
	Caption []RichText `json:"caption,omitempty"`
}

type EmbedBlock struct {
	URL     string     `json:"url"`
	Caption []RichText `json:"caption,omitempty"`
}

type LinkPreview struct {
	URL string `json:"url"`
}

type TableBlock struct {
	TableWidth     int  `json:"table_width"`
	HasColumnHeader bool `json:"has_column_header"`
	HasRowHeader    bool `json:"has_row_header"`
}

type TableRowBlock struct {
	Cells [][]RichText `json:"cells"`
}

type LinkToPage struct {
	Type   string `json:"type"`    // "page_id" or "database_id"
	PageID string `json:"page_id,omitempty"`
}

type FileRef struct {
	URL        string `json:"url"`
	ExpiryTime string `json:"expiry_time,omitempty"`
}

type FileUpload struct {
	ID string `json:"id"`
}

type FileUploadResponse struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	UploadURL   string `json:"upload_url,omitempty"`
	Filename    string `json:"filename,omitempty"`
	ContentType string `json:"content_type,omitempty"`
}

type ChildPageBlock struct {
	Title string `json:"title"`
}

type RichText struct {
	Type        string       `json:"type"`
	PlainText   string       `json:"plain_text,omitempty"`
	Text        *TextContent `json:"text,omitempty"`
	Annotations *Annotations `json:"annotations,omitempty"`
}

type TextContent struct {
	Content string `json:"content"`
	Link    *Link  `json:"link,omitempty"`
}

type Link struct {
	URL string `json:"url"`
}

type Annotations struct {
	Bold          bool   `json:"bold"`
	Italic        bool   `json:"italic"`
	Strikethrough bool   `json:"strikethrough"`
	Underline     bool   `json:"underline"`
	Code          bool   `json:"code"`
	Color         string `json:"color,omitempty"`
}

type Comment struct {
	ID       string     `json:"id"`
	RichText []RichText `json:"rich_text"`
}

// Page operations

func (c *NotionClient) GetPage(ctx context.Context, pageID string) (NotionPage, error) {
	data, err := c.do(ctx, "GET", "/pages/"+pageID, nil)
	if err != nil {
		return NotionPage{}, err
	}
	var page NotionPage
	return page, json.Unmarshal(data, &page)
}

// Block operations

func (c *NotionClient) GetBlockChildren(ctx context.Context, blockID string) ([]Block, error) {
	var all []Block
	cursor := ""
	for {
		path := fmt.Sprintf("/blocks/%s/children?page_size=100", blockID)
		if cursor != "" {
			path += "&start_cursor=" + cursor
		}
		data, err := c.do(ctx, "GET", path, nil)
		if err != nil {
			return nil, err
		}
		var resp struct {
			Results    []Block `json:"results"`
			HasMore    bool    `json:"has_more"`
			NextCursor string  `json:"next_cursor"`
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Results...)
		if !resp.HasMore {
			break
		}
		cursor = resp.NextCursor
	}
	return all, nil
}

func (c *NotionClient) GetBlockChildrenRecursive(ctx context.Context, blockID string, maxDepth int) ([]Block, error) {
	blocks, err := c.GetBlockChildren(ctx, blockID)
	if err != nil {
		return nil, err
	}
	if maxDepth <= 0 {
		return blocks, nil
	}
	for i := range blocks {
		if blocks[i].HasChildren && blocks[i].Type != "child_page" {
			children, err := c.GetBlockChildrenRecursive(ctx, blocks[i].ID, maxDepth-1)
			if err != nil {
				log.Printf("warning: cannot fetch children of block %s: %v", blocks[i].ID, err)
				continue
			}
			blocks[i].Children = children
		}
	}
	return blocks, nil
}

func (c *NotionClient) AppendBlocks(ctx context.Context, parentID string, blocks []Block) ([]Block, error) {
	var created []Block
	for i := 0; i < len(blocks); i += 100 {
		end := i + 100
		if end > len(blocks) {
			end = len(blocks)
		}
		body := map[string]any{"children": blocks[i:end]}
		data, err := c.do(ctx, "PATCH", "/blocks/"+parentID+"/children", body)
		if err != nil {
			return created, err
		}
		var resp struct {
			Results []Block `json:"results"`
		}
		json.Unmarshal(data, &resp)
		created = append(created, resp.Results...)
	}
	return created, nil
}

func (c *NotionClient) DeleteBlock(ctx context.Context, blockID string) error {
	_, err := c.do(ctx, "DELETE", "/blocks/"+blockID, nil)
	return err
}

func (c *NotionClient) CreatePage(ctx context.Context, parentID, title string, blocks []Block) (NotionPage, error) {
	body := map[string]any{
		"parent": map[string]string{"page_id": parentID},
		"properties": map[string]any{
			"title": map[string]any{
				"title": []map[string]any{
					{"text": map[string]string{"content": title}},
				},
			},
		},
	}

	// only first 100 children on create
	if len(blocks) > 0 {
		end := 100
		if end > len(blocks) {
			end = len(blocks)
		}
		body["children"] = blocks[:end]
	}

	data, err := c.do(ctx, "POST", "/pages", body)
	if err != nil {
		return NotionPage{}, err
	}
	var page NotionPage
	if err := json.Unmarshal(data, &page); err != nil {
		return NotionPage{}, err
	}

	// append remaining blocks if > 100
	if len(blocks) > 100 {
		if _, err := c.AppendBlocks(ctx, page.ID, blocks[100:]); err != nil {
			return page, fmt.Errorf("created page but failed appending remaining blocks: %w", err)
		}
	}

	// now handle nested children: the blocks we created don't include nested children
	// because Notion API doesn't support nested creation. We need to append children
	// to the created parent blocks.
	if len(blocks) > 0 {
		if err := c.appendNestedChildren(ctx, page.ID, blocks); err != nil {
			log.Printf("warning: some nested children may not have been created: %v", err)
		}
	}

	return page, nil
}

func (c *NotionClient) UpdatePageTitle(ctx context.Context, pageID, title string) error {
	body := map[string]any{
		"properties": map[string]any{
			"title": map[string]any{
				"title": []map[string]any{
					{"text": map[string]string{"content": title}},
				},
			},
		},
	}
	_, err := c.do(ctx, "PATCH", "/pages/"+pageID, body)
	return err
}

func (c *NotionClient) ReplacePageContent(ctx context.Context, pageID string, blocks []Block) error {
	existing, err := c.GetBlockChildren(ctx, pageID)
	if err != nil {
		return fmt.Errorf("fetching existing blocks: %w", err)
	}
	for _, b := range existing {
		if b.Type == "child_page" {
			continue // never delete child pages
		}
		if err := c.DeleteBlock(ctx, b.ID); err != nil {
			log.Printf("warning: failed to delete block %s: %v", b.ID, err)
		}
	}
	if len(blocks) > 0 {
		created, err := c.AppendBlocks(ctx, pageID, flattenForCreate(blocks))
		if err != nil {
			return err
		}
		// append nested children to their parents
		return c.appendCreatedChildren(ctx, blocks, created)
	}
	return nil
}

// appendNestedChildren re-fetches created blocks and appends Children to them.
func (c *NotionClient) appendNestedChildren(ctx context.Context, pageID string, originalBlocks []Block) error {
	created, err := c.GetBlockChildren(ctx, pageID)
	if err != nil {
		return err
	}
	return c.appendCreatedChildren(ctx, originalBlocks, created)
}

func (c *NotionClient) appendCreatedChildren(ctx context.Context, originalBlocks, createdBlocks []Block) error {
	for i, orig := range originalBlocks {
		if len(orig.Children) == 0 || i >= len(createdBlocks) {
			continue
		}
		parentID := createdBlocks[i].ID
		flat := flattenForCreate(orig.Children)
		created, err := c.AppendBlocks(ctx, parentID, flat)
		if err != nil {
			return fmt.Errorf("appending children to %s: %w", parentID, err)
		}
		// recurse for deeper nesting
		if err := c.appendCreatedChildren(ctx, orig.Children, created); err != nil {
			return err
		}
	}
	return nil
}

// flattenForCreate strips Children from blocks (Notion API doesn't accept nested children).
func flattenForCreate(blocks []Block) []Block {
	flat := make([]Block, len(blocks))
	for i, b := range blocks {
		flat[i] = b
		flat[i].Children = nil
	}
	return flat
}

// File upload operations

func (c *NotionClient) UploadFile(ctx context.Context, filename, contentType string, data []byte) (FileUploadResponse, error) {
	// Step 1: Create file upload object
	c.rateLimit()
	createBody, _ := json.Marshal(map[string]string{
		"filename":     filename,
		"content_type": contentType,
	})
	req, err := http.NewRequestWithContext(ctx, "POST", notionAPI+"/file_uploads", bytes.NewReader(createBody))
	if err != nil {
		return FileUploadResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Notion-Version", notionVersion)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return FileUploadResponse{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return FileUploadResponse{}, fmt.Errorf("creating file upload: %d %s", resp.StatusCode, string(body))
	}

	var upload FileUploadResponse
	if err := json.Unmarshal(body, &upload); err != nil {
		return FileUploadResponse{}, err
	}

	// Step 2: Send file bytes
	c.rateLimit()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return FileUploadResponse{}, err
	}
	part.Write(data)
	writer.Close()

	sendURL := fmt.Sprintf("%s/file_uploads/%s/send", notionAPI, upload.ID)
	req2, err := http.NewRequestWithContext(ctx, "POST", sendURL, &buf)
	if err != nil {
		return FileUploadResponse{}, err
	}
	req2.Header.Set("Authorization", "Bearer "+c.token)
	req2.Header.Set("Notion-Version", notionVersion)
	req2.Header.Set("Content-Type", writer.FormDataContentType())

	resp2, err := c.httpClient.Do(req2)
	if err != nil {
		return FileUploadResponse{}, err
	}
	defer resp2.Body.Close()
	body2, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode >= 400 {
		return FileUploadResponse{}, fmt.Errorf("sending file upload: %d %s", resp2.StatusCode, string(body2))
	}

	var result FileUploadResponse
	if err := json.Unmarshal(body2, &result); err != nil {
		return FileUploadResponse{}, err
	}
	return result, nil
}

func (c *NotionClient) DownloadFile(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("downloading %s: %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	ct := resp.Header.Get("Content-Type")
	return data, ct, err
}

// Comment operations

func (c *NotionClient) CreateComment(ctx context.Context, pageID, text string) error {
	body := map[string]any{
		"parent":    map[string]string{"page_id": pageID},
		"rich_text": []map[string]any{{"text": map[string]string{"content": text}}},
	}
	_, err := c.do(ctx, "POST", "/comments", body)
	return err
}

func (c *NotionClient) GetComments(ctx context.Context, pageID string) ([]Comment, error) {
	var all []Comment
	cursor := ""
	for {
		path := fmt.Sprintf("/comments?block_id=%s&page_size=100", pageID)
		if cursor != "" {
			path += "&start_cursor=" + cursor
		}
		data, err := c.do(ctx, "GET", path, nil)
		if err != nil {
			return nil, err
		}
		var resp struct {
			Results    []Comment `json:"results"`
			HasMore    bool      `json:"has_more"`
			NextCursor string    `json:"next_cursor"`
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Results...)
		if !resp.HasMore {
			break
		}
		cursor = resp.NextCursor
	}
	return all, nil
}
