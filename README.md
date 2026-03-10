# nmd

Two-way sync between Notion pages and local markdown files. Each child page under a configured Notion parent becomes a `.md` file on disk, and vice versa.

## Features

- **Bidirectional sync** with configurable direction (both/up/down) per directory
- **Conflict resolution**: newer_wins, local_wins, or remote_wins
- **Rename detection** via inode tracking with content hash fallback
- **Nested block support**: indented markdown maps to Notion's nested block structure
- **Trash-based deletion**: deleted files move to `.notion/trash/` with configurable retention
- **State recovery**: recovery metadata stored as Notion page comments, plus a `repair` command to rebuild state
- **File watching**: fsnotify for instant local changes, polling for Notion changes
- **Interactive setup**: guided `init` command using terminal prompts

## Install

```
go install github.com/joeswann/notion-sync@latest
```

Or build from source:

```
make build
make install  # copies to /usr/local/bin
```

The binary is called `nmd`.

## Setup

1. Create a [Notion integration](https://www.notion.so/my-integrations) and get an API token
2. Share your target Notion page with the integration
3. Run `nmd init` in the directory you want to sync

```
export NOTION_TOKEN=ntn_...
# or save globally:
# ~/.config/notion-sync/config.yaml
# token: "ntn_..."

cd ~/docs/records
nmd init
```

The init wizard will ask for your page ID and optionally configure child directory mappings (e.g. `obsidian/` syncs to a "Obsidian" child page in Notion).

## Usage

```
nmd sync [dir]     # one-shot sync
nmd watch [dir]    # daemon mode (file watch + poll)
nmd status [dir]   # show sync state
nmd repair [dir]   # rebuild state from files + Notion
nmd prune [dir]    # clean old trash items
nmd trash [dir]    # list trashed files
```

If `[dir]` is omitted, uses the current directory (searches upward for `.notion/`).

## Config

Created by `nmd init` at `.notion/config.yaml`:

```yaml
page_id: "your-notion-page-uuid"
direction: both        # both | up | down
conflict: newer_wins   # newer_wins | local_wins | remote_wins
interval: 300          # poll interval in seconds
trash_days: 30         # auto-prune trash after N days

children:
  obsidian:
    title: "Obsidian"
    direction: both

exclude:
  - ".notion"
  - ".DS_Store"
  - "*.tmp"
```

## How it works

State is tracked in `.notion/state.yaml` (not in file frontmatter). Each synced file is mapped to a Notion page ID with timestamps, content hashes, and inodes for change detection.

Sync cycle:
1. Detect file renames (inode match, then content hash fallback)
2. Scan local `.md` files (mtime-first, hash only on change)
3. Fetch Notion child pages
4. Reconcile: pull new remote pages, push new local files, resolve conflicts
5. Trash files whose Notion pages were deleted
6. Prune old trash items

Deleted files are never permanently removed immediately. They go to `.notion/trash/` with a timestamp prefix and are cleaned up after `trash_days`.
