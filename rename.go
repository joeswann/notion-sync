package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

type RenameAction struct {
	NotionID string
	OldPath  string
	NewPath  string
	Method   string // "inode" or "hash"
}

// DetectRenames checks for files that moved on disk.
// It updates state in place and returns the actions taken.
func DetectRenames(sm *StateManager, syncDir string) []RenameAction {
	var actions []RenameAction

	// collect all .md files and their inodes
	type localFile struct {
		relPath string
		inode   uint64
	}
	var locals []localFile

	filepath.WalkDir(syncDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		// skip .notion directory
		if d.IsDir() && d.Name() == ".notion" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, _ := filepath.Rel(syncDir, path)
		ino, _ := FileInode(path)
		locals = append(locals, localFile{relPath: rel, inode: ino})
		return nil
	})

	// build set of current paths for quick lookup
	currentPaths := map[string]bool{}
	for _, lf := range locals {
		currentPaths[lf.relPath] = true
	}

	// check each state entry: does the path still exist?
	for notionID, ps := range sm.AllPages() {
		if currentPaths[ps.Path] {
			continue // file still at expected path
		}

		// file is missing from expected path, try to find it

		// 1. check by inode
		if ps.Inode != 0 {
			for _, lf := range locals {
				if lf.inode == ps.Inode {
					// found by inode: it was renamed
					action := RenameAction{
						NotionID: notionID,
						OldPath:  ps.Path,
						NewPath:  lf.relPath,
						Method:   "inode",
					}
					log.Printf("rename detected (inode): %s -> %s", ps.Path, lf.relPath)
					ps.Path = lf.relPath
					actions = append(actions, action)
					break // matched, move to next state entry
				}
			}
			// check if we already found it
			if currentPaths[ps.Path] || ps.Path != sm.Get(notionID).Path {
				continue
			}
		}

		// 2. check by content hash
		if ps.ContentHash != "" {
			for _, lf := range locals {
				// skip files already tracked by another state entry
				if existingID, _ := sm.FindByPath(lf.relPath); existingID != "" {
					continue
				}
				hash, err := ContentHash(filepath.Join(syncDir, lf.relPath))
				if err != nil {
					continue
				}
				if hash == ps.ContentHash {
					action := RenameAction{
						NotionID: notionID,
						OldPath:  ps.Path,
						NewPath:  lf.relPath,
						Method:   "hash",
					}
					log.Printf("rename detected (hash): %s -> %s", ps.Path, lf.relPath)
					ps.Path = lf.relPath
					ps.Inode, _ = FileInode(filepath.Join(syncDir, lf.relPath))
					actions = append(actions, action)
					break
				}
			}
		}
	}

	return actions
}
