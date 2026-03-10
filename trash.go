package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const trashTimeFormat = "20060102T150405"

type TrashEntry struct {
	Name      string
	Original  string
	TrashedAt time.Time
	Size      int64
}

func TrashFile(notionDir, syncRoot, relPath string) error {
	src := filepath.Join(syncRoot, relPath)
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil // already gone
	}

	trashDir := filepath.Join(notionDir, "trash")
	if err := os.MkdirAll(trashDir, 0755); err != nil {
		return fmt.Errorf("creating trash dir: %w", err)
	}

	base := filepath.Base(relPath)
	stamp := time.Now().Format(trashTimeFormat)
	dst := filepath.Join(trashDir, stamp+"-"+base)

	log.Printf("trashing: %s -> .notion/trash/%s", relPath, filepath.Base(dst))
	return os.Rename(src, dst)
}

func ListTrash(notionDir string) ([]TrashEntry, error) {
	trashDir := filepath.Join(notionDir, "trash")
	entries, err := os.ReadDir(trashDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var result []TrashEntry
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		te := parseTrashName(e.Name())
		info, _ := e.Info()
		if info != nil {
			te.Size = info.Size()
		}
		result = append(result, te)
	}
	return result, nil
}

func PruneTrash(notionDir string, maxDays int) (int, error) {
	if maxDays <= 0 {
		return 0, nil
	}

	trashDir := filepath.Join(notionDir, "trash")
	entries, err := os.ReadDir(trashDir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	cutoff := time.Now().AddDate(0, 0, -maxDays)
	removed := 0

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		te := parseTrashName(e.Name())
		if !te.TrashedAt.IsZero() && te.TrashedAt.Before(cutoff) {
			path := filepath.Join(trashDir, e.Name())
			if err := os.Remove(path); err != nil {
				log.Printf("warning: cannot prune %s: %v", e.Name(), err)
				continue
			}
			removed++
		}
	}
	return removed, nil
}

func RestoreFile(notionDir, trashName, syncRoot, destPath string) error {
	src := filepath.Join(notionDir, "trash", trashName)
	dst := filepath.Join(syncRoot, destPath)

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	return os.Rename(src, dst)
}

func parseTrashName(name string) TrashEntry {
	te := TrashEntry{Name: name, Original: name}
	// format: 20260310T090800-original-name.md
	if len(name) > len(trashTimeFormat)+1 {
		prefix := name[:len(trashTimeFormat)]
		t, err := time.Parse(trashTimeFormat, prefix)
		if err == nil && len(name) > len(trashTimeFormat) && name[len(trashTimeFormat)] == '-' {
			te.TrashedAt = t
			te.Original = strings.TrimPrefix(name[len(trashTimeFormat):], "-")
		}
	}
	return te
}
