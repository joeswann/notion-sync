package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
)

func cmdRepair(ctx context.Context, syncRoot, notionDir string, autoYes bool) {
	cfg, err := LoadConfig(notionDir)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	token, err := LoadToken()
	if err != nil {
		log.Fatalf("token: %v", err)
	}
	client := NewNotionClient(token)
	state := NewStateManager(notionDir)

	if err := state.Lock(); err != nil {
		log.Fatalf("locking state: %v", err)
	}
	defer state.Unlock()

	fmt.Println("scanning local files...")
	type localFile struct {
		relPath string
		hash    string
	}
	var locals []localFile

	filepath.WalkDir(syncRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == ".notion" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, _ := filepath.Rel(syncRoot, path)
		hash, _ := ContentHash(path)
		locals = append(locals, localFile{relPath: rel, hash: hash})
		return nil
	})
	fmt.Printf("found %d local .md files\n", len(locals))

	fmt.Println("fetching notion pages...")
	repairDir(ctx, client, state, cfg, syncRoot, cfg.PageID, "", autoYes)

	for subdir, child := range cfg.Children {
		// find child page ID
		blocks, err := client.GetBlockChildren(ctx, cfg.PageID)
		if err != nil {
			log.Printf("error fetching children: %v", err)
			continue
		}
		for _, b := range blocks {
			if b.Type == "child_page" && b.ChildPage != nil && b.ChildPage.Title == child.Title {
				repairDir(ctx, client, state, cfg, syncRoot, b.ID, subdir, autoYes)
				break
			}
		}
	}

	if err := state.Save(); err != nil {
		log.Fatalf("saving state: %v", err)
	}
	fmt.Println("repair complete")
}

func repairDir(ctx context.Context, client *NotionClient, state *StateManager, cfg Config, syncRoot, parentID, subdir string, autoYes bool) {
	blocks, err := client.GetBlockChildren(ctx, parentID)
	if err != nil {
		log.Printf("error fetching notion children: %v", err)
		return
	}

	for _, b := range blocks {
		if b.Type != "child_page" || b.ChildPage == nil {
			continue
		}
		pageID := b.ID
		title := b.ChildPage.Title

		// skip child pages that are configured as subdirectories
		if subdir == "" {
			isChildDir := false
			for _, ch := range cfg.Children {
				if ch.Title == title {
					isChildDir = true
					break
				}
			}
			if isChildDir {
				continue
			}
		}

		// skip if already in state
		if state.Get(pageID) != nil {
			continue
		}

		// try to find matching local file
		matchPath := ""
		matchMethod := ""

		// 1. check recovery comments
		comments, err := client.GetComments(ctx, pageID)
		if err == nil {
			for _, c := range comments {
				text := richTextToPlain(c.RichText)
				var jsonStr string
				if strings.HasPrefix(text, "nmd:") {
					decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(text, "nmd:"))
					if err == nil {
						jsonStr = string(decoded)
					}
				} else if strings.HasPrefix(text, "notion-sync: ") {
					jsonStr = strings.TrimPrefix(text, "notion-sync: ")
				}
				if jsonStr != "" {
					var meta recoveryMeta
					if json.Unmarshal([]byte(jsonStr), &meta) == nil && meta.SyncPath != "" {
						absPath := filepath.Join(syncRoot, meta.SyncPath)
						if _, err := os.Stat(absPath); err == nil {
							matchPath = meta.SyncPath
							matchMethod = "recovery comment"
						}
					}
				}
			}
		}

		// 2. try title match
		if matchPath == "" {
			filename := sanitizeFilename(title) + ".md"
			candidate := filename
			if subdir != "" {
				candidate = filepath.Join(subdir, filename)
			}
			absPath := filepath.Join(syncRoot, candidate)
			if _, err := os.Stat(absPath); err == nil {
				matchPath = candidate
				matchMethod = "title"
			}
		}

		// 3. try content hash match
		if matchPath == "" {
			pageBlocks, err := client.GetBlockChildrenRecursive(ctx, pageID, 5)
			if err == nil {
				body := BlocksToMarkdown(pageBlocks)
				notionHash := ContentHashBytes([]byte(body))

				filepath.WalkDir(syncRoot, func(path string, d os.DirEntry, walkErr error) error {
					if walkErr != nil || d.IsDir() || matchPath != "" {
						return nil
					}
					if d.Name() == ".notion" {
						return filepath.SkipDir
					}
					if !strings.HasSuffix(d.Name(), ".md") {
						return nil
					}
					rel, _ := filepath.Rel(syncRoot, path)
					// skip files already matched
					if id, _ := state.FindByPath(rel); id != "" {
						return nil
					}
					hash, _ := ContentHash(path)
					if hash == notionHash {
						matchPath = rel
						matchMethod = "content hash"
					}
					return nil
				})
			}
		}

		if matchPath != "" {
			fmt.Printf("match: %s <-> %s (via %s)\n", title, matchPath, matchMethod)
			confirm := autoYes
			if !autoYes {
				huh.NewConfirm().
					Title(fmt.Sprintf("Link '%s' to '%s'?", title, matchPath)).
					Value(&confirm).
					Run()
			}
			if confirm {
				absPath := filepath.Join(syncRoot, matchPath)
				info, _ := os.Stat(absPath)
				ino, _ := FileInode(absPath)
				hash, _ := ContentHash(absPath)

				page, _ := client.GetPage(ctx, pageID)
				state.Set(pageID, &PageState{
					Path:        matchPath,
					Title:       title,
					NotionTime:  page.LastEditedTime.UTC().Format(time.RFC3339),
					LocalMtime:  info.ModTime().Unix(),
					ContentHash: hash,
					Inode:       ino,
					SyncedAt:    time.Now().UTC().Format(time.RFC3339),
					Status:      "synced",
				})
			}
		} else {
			fmt.Printf("no match for notion page: %s (ID: %s)\n", title, pageID)
		}
	}
}
