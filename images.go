package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const attachmentsDir = "_attachments"

// downloadImages walks blocks, downloads any Notion-hosted images to local
// _attachments/ dir, and rewrites the block URLs to relative local paths.
// Returns the blocks with rewritten image references.
//
// To avoid infinite sync loops, downloaded images use content-hash filenames.
// Same image bytes always produce the same filename, so re-pulls don't change
// the markdown output, and the content hash stays stable.
func downloadImages(ctx context.Context, client NotionAPI, blocks []Block, syncRoot string) []Block {
	attDir := filepath.Join(syncRoot, attachmentsDir)

	for i, b := range blocks {
		if b.Type == "image" && b.Image != nil {
			url := imageURL(b.Image)
			if url == "" {
				continue
			}

			data, ct, err := client.DownloadFile(ctx, url)
			if err != nil {
				log.Printf("warning: downloading image: %v", err)
				continue
			}

			// content-hash filename ensures stability across sync cycles
			ext := imageExtFromContentType(ct)
			hash := fmt.Sprintf("%x", sha256.Sum256(data))[:12]
			filename := hash + ext

			if err := os.MkdirAll(attDir, 0755); err != nil {
				log.Printf("warning: creating attachments dir: %v", err)
				continue
			}
			attPath := filepath.Join(attDir, filename)

			// only write if the file doesn't exist (content-addressed)
			if _, err := os.Stat(attPath); err != nil {
				if err := os.WriteFile(attPath, data, 0644); err != nil {
					log.Printf("warning: writing image %s: %v", filename, err)
					continue
				}
			}

			// rewrite block to point to local path
			localRef := attachmentsDir + "/" + filename
			blocks[i].Image = &ImageBlock{
				Type:     "external",
				External: &FileRef{URL: localRef},
				Caption:  b.Image.Caption,
			}
		}

		// recurse into children
		if len(b.Children) > 0 {
			blocks[i].Children = downloadImages(ctx, client, b.Children, syncRoot)
		}
	}
	return blocks
}

// uploadImages walks blocks, uploads any local images to Notion via the file
// upload API, and rewrites "local" type image blocks to "file_upload" type.
// Images in _attachments/ that were previously pulled from Notion are
// re-uploaded (since ReplacePageContent recreates all blocks), but a cache
// avoids redundant uploads within a single sync cycle.
func uploadImages(ctx context.Context, client NotionAPI, blocks []Block, mdFilePath string, syncRoot string) []Block {
	cache := map[string]*FileUploadResponse{} // absPath -> upload
	return uploadImagesInner(ctx, client, blocks, mdFilePath, syncRoot, cache)
}

func uploadImagesInner(ctx context.Context, client NotionAPI, blocks []Block, mdFilePath string, syncRoot string, cache map[string]*FileUploadResponse) []Block {
	mdDir := filepath.Dir(mdFilePath)

	for i, b := range blocks {
		if b.Type == "image" && b.Image != nil && b.Image.Type == "local" {
			src := b.Image.External.URL // local path stashed here
			caption := b.Image.Caption

			// resolve path relative to the markdown file's directory
			absPath := resolveImagePath(src, mdDir, syncRoot)
			if absPath == "" {
				log.Printf("warning: image not found: %s", src)
				// fall back to paragraph so we don't lose the reference
				blocks[i] = Block{
					Type:      "paragraph",
					Paragraph: &TextBlock{RichText: plainRichText(fmt.Sprintf("![%s](%s)", richTextToPlain(caption), src))},
				}
				continue
			}

			// check cache first (same image referenced multiple times)
			if cached, ok := cache[absPath]; ok {
				blocks[i].Image = &ImageBlock{
					Type:       "file_upload",
					FileUpload: &FileUpload{ID: cached.ID},
					Caption:    caption,
				}
				continue
			}

			data, err := os.ReadFile(absPath)
			if err != nil {
				log.Printf("warning: reading image %s: %v", absPath, err)
				blocks[i] = Block{
					Type:      "paragraph",
					Paragraph: &TextBlock{RichText: plainRichText(fmt.Sprintf("![%s](%s)", richTextToPlain(caption), src))},
				}
				continue
			}

			filename := filepath.Base(absPath)
			contentType := mimeFromExt(absPath)

			upload, err := client.UploadFile(ctx, filename, contentType, data)
			if err != nil {
				log.Printf("warning: uploading image %s: %v", filename, err)
				blocks[i] = Block{
					Type:      "paragraph",
					Paragraph: &TextBlock{RichText: plainRichText(fmt.Sprintf("![%s](%s)", richTextToPlain(caption), src))},
				}
				continue
			}

			cache[absPath] = &upload
			blocks[i].Image = &ImageBlock{
				Type:       "file_upload",
				FileUpload: &FileUpload{ID: upload.ID},
				Caption:    caption,
			}
		}

		// recurse into children
		if len(b.Children) > 0 {
			blocks[i].Children = uploadImagesInner(ctx, client, b.Children, mdFilePath, syncRoot, cache)
		}
	}
	return blocks
}

// resolveImagePath finds the absolute path of a local image reference.
// Checks relative to md file dir, then sync root, then _attachments/.
func resolveImagePath(src, mdDir, syncRoot string) string {
	// strip any leading ./
	src = strings.TrimPrefix(src, "./")

	candidates := []string{
		filepath.Join(mdDir, src),
		filepath.Join(syncRoot, src),
		filepath.Join(syncRoot, attachmentsDir, src),
	}

	// for wikilink-style (just a filename), also check _attachments directly
	if !strings.Contains(src, "/") {
		candidates = append(candidates, filepath.Join(syncRoot, attachmentsDir, src))
	}

	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
