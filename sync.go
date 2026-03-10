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
)

type SyncEngine struct {
	client    NotionAPI
	cfg       Config
	dir       string // sync root directory
	notionDir string // .notion directory path
	state     *StateManager
}

func NewSyncEngine(client NotionAPI, cfg Config, dir, notionDir string, state *StateManager) *SyncEngine {
	return &SyncEngine{
		client:    client,
		cfg:       cfg,
		dir:       dir,
		notionDir: notionDir,
		state:     state,
	}
}

func (s *SyncEngine) Sync(ctx context.Context) error {
	log.Println("starting sync...")

	if err := s.state.Lock(); err != nil {
		return fmt.Errorf("locking state: %w", err)
	}
	defer s.state.Unlock()

	if err := s.state.Load(); err != nil {
		return fmt.Errorf("loading state: %w", err)
	}

	// detect renames before reconciliation
	renames := DetectRenames(s.state, s.dir)
	for _, r := range renames {
		ps := s.state.Get(r.NotionID)
		if ps == nil {
			continue
		}
		newTitle := strings.TrimSuffix(filepath.Base(r.NewPath), ".md")
		if newTitle != ps.Title {
			log.Printf("updating title: %s -> %s", ps.Title, newTitle)
			if err := s.client.UpdatePageTitle(ctx, r.NotionID, newTitle); err != nil {
				log.Printf("warning: updating title for %s: %v", r.NotionID, err)
			} else {
				ps.Title = newTitle
			}
		}
	}
	if len(renames) > 0 {
		if err := s.state.Save(); err != nil {
			log.Printf("warning: saving state after renames: %v", err)
		}
	}

	// sync root level
	if err := s.syncDir(ctx, s.dir, s.cfg.PageID, s.cfg.Direction); err != nil {
		return fmt.Errorf("syncing root: %w", err)
	}

	// sync configured child directories
	for subdir, child := range s.cfg.Children {
		dir := filepath.Join(s.dir, subdir)
		direction := child.Direction
		if direction == "" {
			direction = s.cfg.Direction
		}

		parentID, err := s.ensureChildPage(ctx, s.cfg.PageID, child.Title)
		if err != nil {
			log.Printf("error ensuring child page %q: %v", child.Title, err)
			continue
		}
		if err := s.syncDir(ctx, dir, parentID, direction); err != nil {
			log.Printf("error syncing %s: %v", subdir, err)
		}
	}

	// prune trash
	if s.cfg.TrashDays > 0 {
		if pruned, err := PruneTrash(s.notionDir, s.cfg.TrashDays); err != nil {
			log.Printf("warning: pruning trash: %v", err)
		} else if pruned > 0 {
			log.Printf("pruned %d items from trash", pruned)
		}
	}

	log.Println("sync complete")
	return nil
}

func (s *SyncEngine) syncDir(ctx context.Context, dir, notionParentID, direction string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	// scan local .md files
	type localFile struct {
		relPath string
		absPath string
		mtime   int64
		inode   uint64
	}

	var locals []localFile
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || s.cfg.IsExcluded(e.Name()) {
			continue
		}
		absPath := filepath.Join(dir, e.Name())
		relPath, _ := filepath.Rel(s.dir, absPath)
		info, err := e.Info()
		if err != nil {
			continue
		}
		ino, _ := FileInode(absPath)
		locals = append(locals, localFile{
			relPath: relPath,
			absPath: absPath,
			mtime:   info.ModTime().Unix(),
			inode:   ino,
		})
	}

	// build set of local paths for lookup
	localPaths := map[string]*localFile{}
	for i := range locals {
		localPaths[locals[i].relPath] = &locals[i]
	}

	// fetch Notion child pages
	blocks, err := s.client.GetBlockChildren(ctx, notionParentID)
	if err != nil {
		return fmt.Errorf("fetching notion children: %w", err)
	}

	// build set of child page titles that are configured as subdirectories
	childTitles := map[string]bool{}
	if notionParentID == s.cfg.PageID {
		for _, ch := range s.cfg.Children {
			childTitles[ch.Title] = true
		}
	}

	var childPages []Block
	for _, b := range blocks {
		if b.Type == "child_page" {
			// skip pages that are configured as child directories
			if b.ChildPage != nil && childTitles[b.ChildPage.Title] {
				continue
			}
			childPages = append(childPages, b)
		}
	}

	seenNotionIDs := map[string]bool{}
	seenLocalPaths := map[string]bool{}

	// reconcile Notion pages
	for _, cp := range childPages {
		seenNotionIDs[cp.ID] = true
		ps := s.state.Get(cp.ID)

		if ps == nil {
			// not in state: new from Notion
			if direction == "both" || direction == "down" {
				log.Printf("new from notion: %s", cp.ChildPage.Title)
				if err := s.pullPage(ctx, dir, cp.ID, cp.ChildPage.Title); err != nil {
					log.Printf("error pulling %s: %v", cp.ChildPage.Title, err)
				}
			}
			continue
		}

		seenLocalPaths[ps.Path] = true
		lf := localPaths[ps.Path]

		if lf == nil {
			// file was deleted locally
			if direction == "both" || direction == "down" {
				log.Printf("deleted locally, re-pulling: %s", ps.Title)
				if err := s.pullPage(ctx, dir, cp.ID, cp.ChildPage.Title); err != nil {
					log.Printf("error re-pulling %s: %v", cp.ChildPage.Title, err)
				}
			}
			continue
		}

		if direction == "both" {
			action := s.detectAction(ctx, cp.ID, ps, lf.absPath, lf.mtime)
			switch action {
			case "pull":
				log.Printf("pulling (notion newer): %s", cp.ChildPage.Title)
				if err := s.pullPage(ctx, dir, cp.ID, cp.ChildPage.Title); err != nil {
					log.Printf("error pulling %s: %v", cp.ChildPage.Title, err)
				}
			case "push":
				log.Printf("pushing (local newer): %s", ps.Title)
				if err := s.pushPage(ctx, lf.absPath, cp.ID, ps); err != nil {
					log.Printf("error pushing %s: %v", ps.Title, err)
				}
			default:
				// in sync, update inode if changed (e.g. file was recreated)
				if lf.inode != ps.Inode {
					ps.Inode = lf.inode
				}
			}
		} else if direction == "down" {
			// only pull if notion page has changed since last sync
			page, err := s.client.GetPage(ctx, cp.ID)
			if err != nil {
				log.Printf("warning: cannot check notion page %s: %v", cp.ID, err)
				continue
			}
			notionTime := page.LastEditedTime.UTC().Format(time.RFC3339)
			if notionTime != ps.NotionTime {
				log.Printf("pulling (down-only, changed): %s", cp.ChildPage.Title)
				if err := s.pullPage(ctx, dir, cp.ID, cp.ChildPage.Title); err != nil {
					log.Printf("error pulling %s: %v", cp.ChildPage.Title, err)
				}
			}
		} else if direction == "up" {
			// up-only: check if local is newer
			if lf.mtime != ps.LocalMtime {
				hash, _ := ContentHash(lf.absPath)
				if hash != ps.ContentHash {
					log.Printf("pushing (up-only): %s", ps.Title)
					if err := s.pushPage(ctx, lf.absPath, cp.ID, ps); err != nil {
						log.Printf("error pushing %s: %v", ps.Title, err)
					}
				}
			}
		}
	}

	// check for new local files (not in state)
	if direction == "both" || direction == "up" {
		for _, lf := range locals {
			if seenLocalPaths[lf.relPath] {
				continue
			}
			// check if any state entry points to this path
			if id, _ := s.state.FindByPath(lf.relPath); id != "" {
				continue
			}
			// new local file
			title := strings.TrimSuffix(filepath.Base(lf.absPath), ".md")
			log.Printf("creating in notion: %s", title)
			if err := s.createPage(ctx, lf.absPath, lf.relPath, notionParentID, title); err != nil {
				log.Printf("error creating %s: %v", title, err)
			} else {
				// mark as seen so deletion check doesn't trash it
				if id, _ := s.state.FindByPath(lf.relPath); id != "" {
					seenNotionIDs[id] = true
				}
			}
		}
	}

	// check for state entries that no longer exist in Notion (page deleted remotely)
	for notionID, ps := range s.state.AllPages() {
		if seenNotionIDs[notionID] {
			continue
		}
		// check this page belongs to current dir
		if !isInDir(ps.Path, dir, s.dir) {
			continue
		}
		log.Printf("notion page deleted, trashing local: %s", ps.Path)
		if err := TrashFile(s.notionDir, s.dir, ps.Path); err != nil {
			log.Printf("warning: trashing %s: %v", ps.Path, err)
		}
		s.state.Delete(notionID)
	}

	return s.state.Save()
}

func (s *SyncEngine) detectAction(ctx context.Context, notionID string, ps *PageState, absPath string, currentMtime int64) string {
	localChanged := false
	if currentMtime != ps.LocalMtime {
		hash, err := ContentHash(absPath)
		if err == nil && hash != ps.ContentHash {
			localChanged = true
		} else if err == nil {
			// mtime changed but content same, update stored mtime
			ps.LocalMtime = currentMtime
		}
	}

	// check Notion side
	page, err := s.client.GetPage(ctx, notionID)
	if err != nil {
		log.Printf("warning: cannot check notion page %s: %v", notionID, err)
		return "skip"
	}
	notionTime := page.LastEditedTime.UTC().Format(time.RFC3339)
	notionChanged := notionTime != ps.NotionTime

	if localChanged && notionChanged {
		// conflict: apply strategy
		switch s.cfg.Conflict {
		case "local_wins":
			return "push"
		case "remote_wins":
			return "pull"
		default: // newer_wins
			if page.LastEditedTime.After(time.Unix(currentMtime, 0)) {
				return "pull"
			}
			return "push"
		}
	}

	if localChanged {
		return "push"
	}
	if notionChanged {
		return "pull"
	}
	return "skip"
}

func (s *SyncEngine) pullPage(ctx context.Context, dir, pageID, title string) error {
	page, err := s.client.GetPage(ctx, pageID)
	if err != nil {
		return err
	}

	blocks, err := s.client.GetBlockChildrenRecursive(ctx, pageID, 5)
	if err != nil {
		return err
	}

	body := BlocksToMarkdown(blocks)

	// determine file path
	relPath := ""
	if ps := s.state.Get(pageID); ps != nil {
		relPath = ps.Path
	}
	if relPath == "" {
		filename := sanitizeFilename(title) + ".md"
		absPath := filepath.Join(dir, filename)
		relPath, _ = filepath.Rel(s.dir, absPath)
	}

	absPath := filepath.Join(s.dir, relPath)
	if err := os.MkdirAll(filepath.Dir(absPath), 0755); err != nil {
		return err
	}

	log.Printf("  -> %s", relPath)
	if err := os.WriteFile(absPath, []byte(body), 0644); err != nil {
		return err
	}

	// update state
	info, _ := os.Stat(absPath)
	ino, _ := FileInode(absPath)

	s.state.Set(pageID, &PageState{
		Path:        relPath,
		Title:       title,
		NotionTime:  page.LastEditedTime.UTC().Format(time.RFC3339),
		LocalMtime:  info.ModTime().Unix(),
		ContentHash: ContentHashBytes([]byte(body)),
		Inode:       ino,
		SyncedAt:    time.Now().UTC().Format(time.RFC3339),
		Status:      "synced",
	})

	return nil
}

func (s *SyncEngine) pushPage(ctx context.Context, absPath, notionID string, ps *PageState) error {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}
	body := string(data)
	blocks := MarkdownToBlocks(body)

	// update title from filename
	title := strings.TrimSuffix(filepath.Base(absPath), ".md")
	if title != ps.Title {
		if err := s.client.UpdatePageTitle(ctx, notionID, title); err != nil {
			return fmt.Errorf("updating title: %w", err)
		}
	}

	if err := s.client.ReplacePageContent(ctx, notionID, blocks); err != nil {
		return fmt.Errorf("replacing content: %w", err)
	}

	// post recovery comment
	s.postRecoveryComment(ctx, notionID, ps.Path, ContentHashBytes(data))

	// get updated timestamp from Notion
	page, err := s.client.GetPage(ctx, notionID)
	if err != nil {
		return err
	}

	info, _ := os.Stat(absPath)
	ino, _ := FileInode(absPath)

	ps.Title = title
	ps.NotionTime = page.LastEditedTime.UTC().Format(time.RFC3339)
	ps.LocalMtime = info.ModTime().Unix()
	ps.ContentHash = ContentHashBytes(data)
	ps.Inode = ino
	ps.SyncedAt = time.Now().UTC().Format(time.RFC3339)
	ps.Status = "synced"

	return nil
}

func (s *SyncEngine) createPage(ctx context.Context, absPath, relPath, parentID, title string) error {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return err
	}
	blocks := MarkdownToBlocks(string(data))

	page, err := s.client.CreatePage(ctx, parentID, title, blocks)
	if err != nil {
		return err
	}

	// post recovery comment
	s.postRecoveryComment(ctx, page.ID, relPath, ContentHashBytes(data))

	info, _ := os.Stat(absPath)
	ino, _ := FileInode(absPath)

	s.state.Set(page.ID, &PageState{
		Path:        relPath,
		Title:       title,
		NotionTime:  page.LastEditedTime.UTC().Format(time.RFC3339),
		LocalMtime:  info.ModTime().Unix(),
		ContentHash: ContentHashBytes(data),
		Inode:       ino,
		SyncedAt:    time.Now().UTC().Format(time.RFC3339),
		Status:      "synced",
	})

	return nil
}

func (s *SyncEngine) ensureChildPage(ctx context.Context, parentID, title string) (string, error) {
	blocks, err := s.client.GetBlockChildren(ctx, parentID)
	if err != nil {
		return "", err
	}
	for _, b := range blocks {
		if b.Type == "child_page" && b.ChildPage != nil && b.ChildPage.Title == title {
			return b.ID, nil
		}
	}

	log.Printf("creating child page: %s", title)
	page, err := s.client.CreatePage(ctx, parentID, title, nil)
	if err != nil {
		return "", err
	}
	return page.ID, nil
}

type recoveryMeta struct {
	SyncPath string `json:"sync_path"`
	Hash     string `json:"sync_hash"`
}

func (s *SyncEngine) postRecoveryComment(ctx context.Context, pageID, relPath, hash string) {
	meta := recoveryMeta{SyncPath: relPath, Hash: hash}
	data, _ := json.Marshal(meta)
	encoded := base64.StdEncoding.EncodeToString(data)
	text := "nmd:" + encoded
	if err := s.client.CreateComment(ctx, pageID, text); err != nil {
		log.Printf("warning: cannot post recovery comment on %s: %v", pageID, err)
	}
}

func isInDir(relPath, dir, syncRoot string) bool {
	dirRel, err := filepath.Rel(syncRoot, dir)
	if err != nil {
		return false
	}
	if dirRel == "." {
		// root dir: only match files directly in root (not in subdirs)
		return !strings.Contains(relPath, string(filepath.Separator))
	}
	return strings.HasPrefix(relPath, dirRel+string(filepath.Separator))
}
