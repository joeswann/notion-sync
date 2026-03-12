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

	// migrate: ensure all synced files have H1 title headers
	s.migrateH1Headers()

	// detect renames before reconciliation
	renames := DetectRenames(s.state, s.dir)
	for _, r := range renames {
		ps := s.state.Get(r.NotionID)
		if ps == nil {
			continue
		}
		// read H1 from the renamed file for title; fall back to filename
		newTitle := strings.TrimSuffix(filepath.Base(r.NewPath), ".md")
		if absPath := filepath.Join(s.dir, r.NewPath); true {
			if data, err := os.ReadFile(absPath); err == nil {
				if h1, _ := extractH1(string(data)); h1 != "" {
					newTitle = h1
				}
			}
		}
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

	// fetch root page title for INDEX.md
	rootTitle := ""
	if s.cfg.IndexEnabled() {
		if page, err := s.client.GetPage(ctx, s.cfg.PageID); err == nil {
			rootTitle = richTextToPlain(page.Properties.Title.Title)
		}
	}

	// sync root level
	if err := s.syncDir(ctx, s.dir, s.cfg.PageID, s.cfg.Direction, rootTitle); err != nil {
		return fmt.Errorf("syncing root: %w", err)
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

func (s *SyncEngine) syncDir(ctx context.Context, dir, notionParentID, direction, title string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	// scan local .md files and subdirectories
	type localFile struct {
		relPath string
		absPath string
		mtime   int64
		inode   uint64
	}

	var locals []localFile
	var localDirs []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if s.cfg.IsExcluded(e.Name()) {
			continue
		}
		if e.IsDir() {
			localDirs = append(localDirs, e.Name())
			continue
		}
		if !strings.HasSuffix(e.Name(), ".md") {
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

	// build set of child page titles that map to subdirectories
	// includes both configured children and (in recursive mode) local subdirs
	subdirTitles := map[string]string{} // notion title -> local dir name
	if notionParentID == s.cfg.PageID {
		for subdir, ch := range s.cfg.Children {
			subdirTitles[ch.Title] = subdir
		}
	}
	if s.cfg.Recursive {
		for _, d := range localDirs {
			if _, already := subdirTitles[d]; !already {
				subdirTitles[d] = d
			}
		}
	}

	var childPages []Block
	subdirPageIDs := map[string]string{} // local dir name -> notion page ID
	for _, b := range blocks {
		if b.Type != "child_page" || b.ChildPage == nil {
			continue
		}
		if localDir, ok := subdirTitles[b.ChildPage.Title]; ok {
			subdirPageIDs[localDir] = b.ID
			continue
		}
		childPages = append(childPages, b)
	}

	seenNotionIDs := map[string]bool{}
	seenLocalPaths := map[string]bool{}

	// reconcile Notion pages (file pages only, subdirs already filtered)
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
		// check this page belongs to current dir (not subdirs)
		if !isInDir(ps.Path, dir, s.dir) {
			continue
		}
		log.Printf("notion page deleted, trashing local: %s", ps.Path)
		if err := TrashFile(s.notionDir, s.dir, ps.Path); err != nil {
			log.Printf("warning: trashing %s: %v", ps.Path, err)
		}
		s.state.Delete(notionID)
	}

	if err := s.state.Save(); err != nil {
		return err
	}

	// recurse into subdirectories (configured children + recursive auto-discovery)
	for _, subdir := range s.subdirs(dir, notionParentID) {
		childDir := filepath.Join(dir, subdir.localName)
		parentID, ok := subdirPageIDs[subdir.localName]
		if !ok {
			// create child page in Notion
			var err error
			parentID, err = s.ensureChildPage(ctx, notionParentID, subdir.notionTitle)
			if err != nil {
				log.Printf("error ensuring child page %q: %v", subdir.notionTitle, err)
				continue
			}
		}
		if err := s.syncDir(ctx, childDir, parentID, subdir.direction, subdir.notionTitle); err != nil {
			log.Printf("error syncing %s: %v", subdir.localName, err)
		}
	}

	// write INDEX.md after syncing all files and subdirs
	if title != "" {
		if err := s.writeIndex(dir, title); err != nil {
			log.Printf("warning: writing INDEX.md in %s: %v", dir, err)
		}
	}

	return nil
}

type subdirEntry struct {
	localName   string
	notionTitle string
	direction   string
}

// subdirs returns the list of subdirectories to sync for a given directory.
// Configured children are always included. In recursive mode, local subdirectories
// are auto-discovered too.
func (s *SyncEngine) subdirs(dir string, notionParentID string) []subdirEntry {
	var result []subdirEntry
	seen := map[string]bool{}

	// configured children (only at root level)
	if notionParentID == s.cfg.PageID {
		for subdir, child := range s.cfg.Children {
			d := child.Direction
			if d == "" {
				d = s.cfg.Direction
			}
			result = append(result, subdirEntry{
				localName:   subdir,
				notionTitle: child.Title,
				direction:   d,
			})
			seen[subdir] = true
		}
	}

	// auto-discovered subdirectories in recursive mode
	if s.cfg.Recursive {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return result
		}
		for _, e := range entries {
			if !e.IsDir() || s.cfg.IsExcluded(e.Name()) || seen[e.Name()] {
				continue
			}
			result = append(result, subdirEntry{
				localName:   e.Name(),
				notionTitle: e.Name(),
				direction:   s.cfg.Direction,
			})
		}
	}

	return result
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

// resolveLinkToPage walks blocks and replaces link_to_page page IDs with
// the actual page title, so they render as meaningful [[wikilinks]].
func (s *SyncEngine) resolveLinkToPage(ctx context.Context, blocks []Block) {
	for i, b := range blocks {
		if b.Type == "link_to_page" && b.LinkToPage != nil && b.LinkToPage.PageID != "" {
			// first check state (cheap)
			if ps := s.state.Get(b.LinkToPage.PageID); ps != nil && ps.Title != "" {
				blocks[i].LinkToPage.PageID = ps.Title
				continue
			}
			// fall back to API lookup
			page, err := s.client.GetPage(ctx, b.LinkToPage.PageID)
			if err != nil {
				log.Printf("warning: resolving link_to_page %s: %v", b.LinkToPage.PageID, err)
				continue
			}
			title := page.TitleText()
			if title != "" {
				blocks[i].LinkToPage.PageID = title
			}
		}
		if len(b.Children) > 0 {
			s.resolveLinkToPage(ctx, b.Children)
		}
	}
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

	// download Notion-hosted images to local _attachments/
	blocks = downloadImages(ctx, s.client, blocks, s.dir)

	// resolve link_to_page references to page titles
	s.resolveLinkToPage(ctx, blocks)

	body := "# " + title + "\n\n" + BlocksToMarkdown(blocks)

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
	h1Title, bodyContent := extractH1(string(data))
	blocks := MarkdownToBlocks(bodyContent)

	// upload local images to Notion
	blocks = uploadImages(ctx, s.client, blocks, absPath, s.dir)

	// use H1 as title, fall back to filename
	title := h1Title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(absPath), ".md")
	}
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
	h1Title, bodyContent := extractH1(string(data))
	if h1Title != "" {
		title = h1Title
	}
	blocks := MarkdownToBlocks(bodyContent)

	// upload local images to Notion
	blocks = uploadImages(ctx, s.client, blocks, absPath, s.dir)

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

// migrateH1Headers adds H1 title headers to files that don't have them.
func (s *SyncEngine) migrateH1Headers() {
	migrated := 0
	for _, ps := range s.state.AllPages() {
		absPath := filepath.Join(s.dir, ps.Path)
		data, err := os.ReadFile(absPath)
		if err != nil {
			continue
		}
		h1, _ := extractH1(string(data))
		if h1 != "" {
			continue
		}
		// prepend H1 with the stored title
		newContent := "# " + ps.Title + "\n\n" + string(data)
		if err := os.WriteFile(absPath, []byte(newContent), 0644); err != nil {
			log.Printf("warning: migrating H1 for %s: %v", ps.Path, err)
			continue
		}
		// update state to match new content
		info, _ := os.Stat(absPath)
		ps.LocalMtime = info.ModTime().Unix()
		ps.ContentHash = ContentHashBytes([]byte(newContent))
		migrated++
	}
	if migrated > 0 {
		log.Printf("migrated %d files: added H1 title headers", migrated)
		s.state.Save()
	}
}

// writeIndex generates an INDEX.md for a synced directory with aliases
// (from the Notion page title) and wikilinks to sibling files.
func (s *SyncEngine) writeIndex(dir, title string) error {
	if !s.cfg.IndexEnabled() {
		return nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var files []string
	var dirs []string
	for _, e := range entries {
		name := e.Name()
		if name == "INDEX.md" || s.cfg.IsExcluded(name) {
			continue
		}
		if e.IsDir() {
			dirs = append(dirs, name)
			continue
		}
		if strings.HasSuffix(name, ".md") {
			files = append(files, strings.TrimSuffix(name, ".md"))
		}
	}

	var b strings.Builder
	b.WriteString("---\naliases:\n  - " + title + "\n---\n")

	if len(files) > 0 {
		b.WriteString("\n")
		for _, f := range files {
			b.WriteString("- [[" + f + "]]\n")
		}
	}

	for _, d := range dirs {
		subPath := filepath.Join(dir, d)
		subEntries, err := os.ReadDir(subPath)
		if err != nil {
			continue
		}
		var items []string
		for _, se := range subEntries {
			if se.Name() == "INDEX.md" || s.cfg.IsExcluded(se.Name()) {
				continue
			}
			if se.IsDir() {
				continue
			}
			if strings.HasSuffix(se.Name(), ".md") {
				items = append(items, "- [["+strings.TrimSuffix(se.Name(), ".md")+"]]")
			} else {
				items = append(items, "- "+d+"/"+se.Name())
			}
		}
		if len(items) > 0 {
			b.WriteString("\n### " + d + "/\n\n")
			for _, item := range items {
				b.WriteString(item + "\n")
			}
		}
	}

	indexPath := filepath.Join(dir, "INDEX.md")
	return os.WriteFile(indexPath, []byte(b.String()), 0644)
}

// extractH1 pulls the leading H1 title and remaining body from markdown content.
// Returns the title (without "# " prefix) and the body with H1 stripped.
// If no H1 is found, returns empty title and the original body.
func extractH1(content string) (title, body string) {
	s := strings.TrimLeft(content, "\n")
	if !strings.HasPrefix(s, "# ") {
		return "", content
	}
	idx := strings.Index(s, "\n")
	if idx == -1 {
		return strings.TrimPrefix(s, "# "), ""
	}
	title = strings.TrimPrefix(s[:idx], "# ")
	body = strings.TrimLeft(s[idx+1:], "\n")
	return title, body
}

func isInDir(relPath, dir, syncRoot string) bool {
	dirRel, err := filepath.Rel(syncRoot, dir)
	if err != nil {
		return false
	}
	if dirRel == "." {
		return !strings.Contains(relPath, string(filepath.Separator))
	}
	prefix := dirRel + string(filepath.Separator)
	if !strings.HasPrefix(relPath, prefix) {
		return false
	}
	rest := strings.TrimPrefix(relPath, prefix)
	return !strings.Contains(rest, string(filepath.Separator))
}
