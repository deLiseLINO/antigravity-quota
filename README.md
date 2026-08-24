# AGQ (Antigravity Quota Monitor)

A TUI for monitoring Antigravity account quotas written in Go using [Bubble Tea](https://github.com/charmbracelet/bubbletea).

![Demo](demo.gif)

## Features

- Multiple Antigravity accounts simultaneously
- Two view modes: compact for many accounts, tabs for focused viewing
- Grouped quota view (quota-summary buckets) and flat all-models list
- OAuth authentication via browser, including in-TUI add-account flow
- Configurable auto-refresh: the active account refreshes on a short interval, the rest on a longer background interval
- Update checker with in-TUI upgrade prompt (`brew` / `go install`)

## Installation

```bash
go install github.com/deLiseLINO/antigravity-quota/cmd/agq@latest
```

Build from source:

```bash
git clone https://github.com/deLiseLINO/antigravity-quota.git
cd antigravity-quota
go install ./cmd/agq
```

## Usage

Run the app:

```bash
agq
```

On first launch press `n` to add an account — browser will open for Google OAuth authentication.

## Controls

- `↑` `↓` `←` `→` — both work for navigation; the UI highlights `↑/↓` in compact view and `←/→` in tabs view
- `Enter` — open actions menu for account and app-level actions
- `r` — refresh active account
- `R` — refresh all accounts
- `v` / `c` — switch view mode (also available via actions menu)
- `tab` / `m` — toggle Groups / All models in tabs view
- `s` — open settings (auto-refresh intervals, update check)
- `?` — open grouped keyboard help
- `q` / `Ctrl+C` — quit

Additional shortcuts:

- `h` `j` `k` `l` — Vim-style navigation
- `i` — toggle additional info
- `n` — add account (OAuth)
- `x` — delete active account
- `u` — open update prompt when an update is available
- `Esc` — close modal/info/error/notice (or quit if nothing is open)
