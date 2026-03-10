package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
)

type StateFile struct {
	Version int                   `yaml:"version"`
	Pages   map[string]*PageState `yaml:"pages"`
}

type PageState struct {
	Path        string `yaml:"path"`
	Title       string `yaml:"title"`
	NotionTime  string `yaml:"notion_time"`
	LocalMtime  int64  `yaml:"local_mtime"`
	ContentHash string `yaml:"content_hash"`
	Inode       uint64 `yaml:"inode"`
	SyncedAt    string `yaml:"synced_at"`
	Status      string `yaml:"status"`
}

type StateManager struct {
	path     string
	lockPath string
	state    *StateFile
	lock     *flock.Flock
}

func NewStateManager(notionDir string) *StateManager {
	return &StateManager{
		path:     filepath.Join(notionDir, "state.yaml"),
		lockPath: filepath.Join(notionDir, "state.lock"),
		state:    &StateFile{Version: 1, Pages: map[string]*PageState{}},
	}
}

func (sm *StateManager) Lock() error {
	sm.lock = flock.New(sm.lockPath)
	return sm.lock.Lock()
}

func (sm *StateManager) Unlock() error {
	if sm.lock == nil {
		return nil
	}
	return sm.lock.Unlock()
}

func (sm *StateManager) Load() error {
	data, err := os.ReadFile(sm.path)
	if os.IsNotExist(err) {
		sm.state = &StateFile{Version: 1, Pages: map[string]*PageState{}}
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading state: %w", err)
	}
	var sf StateFile
	if err := yaml.Unmarshal(data, &sf); err != nil {
		return fmt.Errorf("parsing state: %w", err)
	}
	if sf.Pages == nil {
		sf.Pages = map[string]*PageState{}
	}
	if sf.Version == 0 {
		sf.Version = 1
	}
	sm.state = &sf
	return nil
}

// Save writes state atomically: temp file + fsync + rename, keeping a .bak copy.
func (sm *StateManager) Save() error {
	data, err := yaml.Marshal(sm.state)
	if err != nil {
		return fmt.Errorf("marshaling state: %w", err)
	}

	dir := filepath.Dir(sm.path)

	// backup existing state
	if _, err := os.Stat(sm.path); err == nil {
		bakPath := sm.path + ".bak"
		if err := copyFile(sm.path, bakPath); err != nil {
			return fmt.Errorf("creating backup: %w", err)
		}
	}

	// write to temp file in same directory (ensures same filesystem for atomic rename)
	tmp, err := os.CreateTemp(dir, "state-*.yaml")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpPath := tmp.Name()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("writing temp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("syncing temp: %w", err)
	}
	tmp.Close()

	// atomic rename
	if err := os.Rename(tmpPath, sm.path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("renaming temp to state: %w", err)
	}

	return nil
}

func (sm *StateManager) Get(notionID string) *PageState {
	return sm.state.Pages[notionID]
}

func (sm *StateManager) Set(notionID string, ps *PageState) {
	sm.state.Pages[notionID] = ps
}

func (sm *StateManager) Delete(notionID string) {
	delete(sm.state.Pages, notionID)
}

func (sm *StateManager) FindByPath(relPath string) (string, *PageState) {
	for id, ps := range sm.state.Pages {
		if ps.Path == relPath {
			return id, ps
		}
	}
	return "", nil
}

func (sm *StateManager) FindByHash(hash string) (string, *PageState) {
	for id, ps := range sm.state.Pages {
		if ps.ContentHash == hash {
			return id, ps
		}
	}
	return "", nil
}

func (sm *StateManager) FindByInode(ino uint64) (string, *PageState) {
	if ino == 0 {
		return "", nil
	}
	for id, ps := range sm.state.Pages {
		if ps.Inode == ino {
			return id, ps
		}
	}
	return "", nil
}

func (sm *StateManager) AllPages() map[string]*PageState {
	return sm.state.Pages
}

func (sm *StateManager) IsEmpty() bool {
	return len(sm.state.Pages) == 0
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}
