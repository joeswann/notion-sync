package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	log.SetFlags(log.Ltime | log.Lshortfile)

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "init":
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer cancel()
		cmdInit(ctx, args)

	case "sync":
		dir := resolveDir(args)
		syncRoot, notionDir := findSyncRoot(dir)
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer cancel()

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
		engine := NewSyncEngine(client, cfg, syncRoot, notionDir, state)

		if err := engine.Sync(ctx); err != nil {
			log.Fatalf("sync: %v", err)
		}

	case "watch":
		dir := resolveDir(args)
		syncRoot, notionDir := findSyncRoot(dir)
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer cancel()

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
		engine := NewSyncEngine(client, cfg, syncRoot, notionDir, state)

		interval := time.Duration(cfg.Interval) * time.Second
		w := NewWatcher(ctx, engine, interval)
		if err := w.Run(); err != nil {
			log.Fatalf("watcher: %v", err)
		}

	case "status":
		dir := resolveDir(args)
		_, notionDir := findSyncRoot(dir)
		cmdStatus(notionDir)

	case "repair":
		autoYes := false
		filtered := args[:0]
		for _, a := range args {
			if a == "-y" || a == "--yes" {
				autoYes = true
			} else {
				filtered = append(filtered, a)
			}
		}
		dir := resolveDir(filtered)
		syncRoot, notionDir := findSyncRoot(dir)
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer cancel()
		cmdRepair(ctx, syncRoot, notionDir, autoYes)

	case "prune":
		dir := resolveDir(args)
		_, notionDir := findSyncRoot(dir)
		cmdPrune(notionDir)

	case "trash":
		dir := resolveDir(args)
		_, notionDir := findSyncRoot(dir)
		cmdTrashList(notionDir)

	case "service":
		if len(args) == 0 {
			cmdServiceStatus()
			return
		}
		sub := args[0]
		rest := args[1:]
		switch sub {
		case "install":
			cmdServiceInstall(rest)
		case "uninstall":
			cmdServiceUninstall()
		case "start":
			cmdServiceStart()
		case "stop":
			cmdServiceStop()
		case "restart":
			cmdServiceRestart()
		case "status":
			cmdServiceStatus()
		case "logs":
			cmdServiceLogs()
		default:
			fmt.Fprintf(os.Stderr, "unknown service command: %s\n", sub)
			printUsage()
			os.Exit(1)
		}

	case "help", "-h", "--help":
		printUsage()

	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func resolveDir(args []string) string {
	if len(args) > 0 {
		abs, err := filepath.Abs(args[0])
		if err != nil {
			log.Fatalf("resolving path: %v", err)
		}
		return abs
	}
	dir, err := os.Getwd()
	if err != nil {
		log.Fatalf("getting cwd: %v", err)
	}
	return dir
}

func findSyncRoot(dir string) (syncRoot, notionDir string) {
	var err error
	notionDir, syncRoot, err = FindNotionDir(dir)
	if err != nil {
		log.Fatalf("no .notion directory found in %s or any parent", dir)
	}
	return
}

func cmdStatus(notionDir string) {
	state := NewStateManager(notionDir)
	if err := state.Load(); err != nil {
		log.Fatalf("loading state: %v", err)
	}

	pages := state.AllPages()
	if len(pages) == 0 {
		fmt.Println("no synced pages")
		return
	}

	fmt.Printf("%d synced pages:\n\n", len(pages))
	for id, ps := range pages {
		fmt.Printf("  %-40s %s  [%s]  synced %s\n", ps.Path, id[:8], ps.Status, ps.SyncedAt)
	}
}

func cmdPrune(notionDir string) {
	cfg, err := LoadConfig(notionDir)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	days := cfg.TrashDays
	if days <= 0 {
		days = 30
	}

	pruned, err := PruneTrash(notionDir, days)
	if err != nil {
		log.Fatalf("pruning trash: %v", err)
	}
	fmt.Printf("pruned %d items older than %d days\n", pruned, days)
}

func cmdTrashList(notionDir string) {
	items, err := ListTrash(notionDir)
	if err != nil {
		log.Fatalf("listing trash: %v", err)
	}
	if len(items) == 0 {
		fmt.Println("trash is empty")
		return
	}
	fmt.Printf("%d items in trash:\n\n", len(items))
	for _, item := range items {
		if item.TrashedAt.IsZero() {
			fmt.Printf("  %s\n", item.Name)
		} else {
			fmt.Printf("  %s  (was: %s, trashed: %s)\n", item.Name, item.Original, item.TrashedAt.Format("2006-01-02 15:04"))
		}
	}
}

func printUsage() {
	fmt.Println(`nmd - two-way Notion <-> markdown file sync

Commands:
  init [dir]     Interactive setup (creates .notion/ config)
  sync [dir]     One-shot sync
  watch [dir]    Daemon mode (file watch + poll)
  status [dir]   Show sync state summary
  repair [dir]   Rebuild state from files + Notion
  prune [dir]    Clean old items from trash
  trash [dir]    List trashed files

Service management (launchd):
  service install [dir]   Install as launchd agent
  service uninstall       Remove launchd agent
  service start           Start the service
  service stop            Stop the service
  service restart         Restart the service
  service status          Show service status
  service logs            Tail service logs

If [dir] is omitted, uses the current directory.
The tool searches upward for a .notion/ directory.

Config (~/.config/notion-sync/config.yaml):
  token: "ntn_..."

Or set NOTION_TOKEN environment variable.`)
}
