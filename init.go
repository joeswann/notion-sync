package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/charmbracelet/huh"
)

func cmdInit(ctx context.Context, args []string) {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		log.Fatalf("resolving path: %v", err)
	}

	notionDir := filepath.Join(abs, ".notion")
	if _, err := os.Stat(filepath.Join(notionDir, "config.yaml")); err == nil {
		log.Fatalf(".notion/config.yaml already exists in %s", abs)
	}

	// get token
	token, err := LoadToken()
	if err != nil {
		var tokenInput string
		form := huh.NewForm(
			huh.NewGroup(
				huh.NewInput().
					Title("Notion API token").
					Description("Create one at https://www.notion.so/my-integrations").
					Value(&tokenInput),
			),
		)
		if err := form.Run(); err != nil {
			log.Fatalf("cancelled: %v", err)
		}
		if tokenInput == "" {
			log.Fatal("token is required")
		}
		token = tokenInput

		// offer to save globally
		var saveGlobal bool
		huh.NewConfirm().
			Title("Save token to ~/.config/notion-sync/config.yaml?").
			Value(&saveGlobal).
			Run()

		if saveGlobal {
			home, _ := os.UserHomeDir()
			configDir := filepath.Join(home, ".config", "notion-sync")
			os.MkdirAll(configDir, 0755)
			content := fmt.Sprintf("token: %q\n", token)
			os.WriteFile(filepath.Join(configDir, "config.yaml"), []byte(content), 0600)
			fmt.Println("saved global config")
		}
	}

	client := NewNotionClient(token)

	// list teamspaces
	fmt.Println("fetching teamspaces...")
	teams, err := listTeamspaces(ctx, client)
	if err != nil {
		log.Fatalf("listing teamspaces: %v", err)
	}

	if len(teams) == 0 {
		log.Fatal("no teamspaces found. Ensure your integration has access.")
	}

	// pick teamspace (or skip if only one)
	var selectedTeam teamInfo
	if len(teams) == 1 {
		selectedTeam = teams[0]
		fmt.Printf("using teamspace: %s\n", selectedTeam.Name)
	} else {
		var opts []huh.Option[int]
		for i, t := range teams {
			opts = append(opts, huh.NewOption(t.Name, i))
		}
		var idx int
		huh.NewSelect[int]().
			Title("Select teamspace").
			Options(opts...).
			Value(&idx).
			Run()
		selectedTeam = teams[idx]
	}

	// ask for page ID
	var pageID string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Notion page ID to sync").
				Description("The root page whose children become files. Paste the UUID from the page URL.").
				Value(&pageID),
		),
	)
	if err := form.Run(); err != nil || pageID == "" {
		log.Fatal("page ID is required")
	}

	// verify page exists
	fmt.Println("verifying page...")
	page, err := client.GetPage(ctx, pageID)
	if err != nil {
		log.Fatalf("cannot access page %s: %v", pageID, err)
	}
	fmt.Printf("found page: %s\n", page.TitleText())

	// ask about child directories
	var hasChildren bool
	huh.NewConfirm().
		Title("Configure child directory mappings?").
		Description("Map local subdirectories to Notion child pages (e.g. 'obsidian' -> 'Obsidian' page)").
		Value(&hasChildren).
		Run()

	children := map[string]Child{}
	for hasChildren {
		var localDir, notionTitle string
		form := huh.NewForm(
			huh.NewGroup(
				huh.NewInput().
					Title("Local subdirectory name").
					Value(&localDir),
				huh.NewInput().
					Title("Notion child page title").
					Value(&notionTitle),
			),
		)
		if err := form.Run(); err != nil || localDir == "" {
			break
		}
		if notionTitle == "" {
			notionTitle = localDir
		}
		children[localDir] = Child{Title: notionTitle, Direction: "both"}

		var addMore bool
		huh.NewConfirm().
			Title("Add another child mapping?").
			Value(&addMore).
			Run()
		if !addMore {
			break
		}
	}

	// create .notion directory
	os.MkdirAll(notionDir, 0755)
	os.MkdirAll(filepath.Join(notionDir, "trash"), 0755)

	// write config.yaml
	configContent := fmt.Sprintf(`page_id: %q
direction: both
conflict: newer_wins
interval: 300
trash_days: 30
`, pageID)

	if len(children) > 0 {
		configContent += "\nchildren:\n"
		for dir, child := range children {
			configContent += fmt.Sprintf("  %s:\n    title: %q\n    direction: %s\n", dir, child.Title, child.Direction)
		}
	}

	configContent += `
exclude:
  - ".notion"
  - ".DS_Store"
  - "*.tmp"
`

	configPath := filepath.Join(notionDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		log.Fatalf("writing config: %v", err)
	}

	// write .gitignore
	gitignore := `state.yaml
state.yaml.bak
state.lock
trash/
`
	if err := os.WriteFile(filepath.Join(notionDir, ".gitignore"), []byte(gitignore), 0644); err != nil {
		log.Fatalf("writing .gitignore: %v", err)
	}

	fmt.Printf("\ncreated %s\n", configPath)
	fmt.Println("run 'nmd sync' to perform initial sync")

	_ = selectedTeam // teamspace selection available for future use
}

type teamInfo struct {
	ID   string
	Name string
}

func listTeamspaces(ctx context.Context, client *NotionClient) ([]teamInfo, error) {
	// The Notion API doesn't have a direct "list teamspaces" endpoint accessible
	// via integrations. We use search to find accessible content.
	// For now, prompt the user to provide the page ID directly.
	// The teamspace picker is a placeholder for when the API supports it.

	// Return a placeholder since internal integrations can't list teamspaces
	return []teamInfo{{ID: "default", Name: "Default workspace"}}, nil
}
