package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

type Watcher struct {
	engine   *SyncEngine
	interval time.Duration
	debounce time.Duration
	ctx      context.Context
}

func NewWatcher(ctx context.Context, engine *SyncEngine, interval time.Duration) *Watcher {
	return &Watcher{
		engine:   engine,
		interval: interval,
		debounce: 2 * time.Second,
		ctx:      ctx,
	}
}

func (w *Watcher) Run() error {
	// initial sync
	if err := w.engine.Sync(w.ctx); err != nil {
		log.Printf("initial sync error: %v", err)
	}

	fsWatcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer fsWatcher.Close()

	// watch sync root and all subdirectories
	w.addDirRecursive(fsWatcher, w.engine.dir)

	log.Printf("watching %s (poll interval: %s)", w.engine.dir, w.interval)

	pollTicker := time.NewTicker(w.interval)
	defer pollTicker.Stop()

	var debounceTimer *time.Timer

	for {
		select {
		case <-w.ctx.Done():
			log.Println("shutting down watcher...")
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			return nil

		case event, ok := <-fsWatcher.Events:
			if !ok {
				return nil
			}
			// add new directories to watcher
			if event.Op&fsnotify.Create != 0 {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					if filepath.Base(event.Name) != ".notion" {
						fsWatcher.Add(event.Name)
					}
				}
			}

			if !isRelevantEvent(event) {
				continue
			}

			// debounce: reset timer on each event, sync fires once things settle
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			debounceTimer = time.AfterFunc(w.debounce, func() {
				log.Println("file change detected, syncing...")
				if err := w.engine.Sync(w.ctx); err != nil {
					log.Printf("sync error: %v", err)
				}
			})

		case err, ok := <-fsWatcher.Errors:
			if !ok {
				return nil
			}
			log.Printf("watcher error: %v", err)

		case <-pollTicker.C:
			log.Println("polling notion for changes...")
			if err := w.engine.Sync(w.ctx); err != nil {
				log.Printf("poll sync error: %v", err)
			}
		}
	}
}

func (w *Watcher) addDirRecursive(fsWatcher *fsnotify.Watcher, root string) {
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".notion" {
				return filepath.SkipDir
			}
			fsWatcher.Add(path)
		}
		return nil
	})
}

func isRelevantEvent(event fsnotify.Event) bool {
	if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
		return false
	}
	name := filepath.Base(event.Name)
	if !strings.HasSuffix(name, ".md") {
		return false
	}
	if strings.HasPrefix(name, ".") {
		return false
	}
	return true
}
