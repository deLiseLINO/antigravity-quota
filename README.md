# AGQ (Antigravity Quota Monitor)

A TUI for monitoring Antigravity account quotas written in Go using [Bubble Tea](https://github.com/charmbracelet/bubbletea).

![Demo](demo.gif)

## Features

- Multiple Antigravity accounts simultaneously
- Two view modes: compact for many accounts, tabs for focused viewing
- Grouped quota view (quota-summary buckets) and flat all-models list
- OAuth authentication via browser, including in-TUI add-account flow
- Configurable auto-refresh: the active account refreshes on a short interval, the rest on a longer background interval
- Canonical `.cli-proxy-api` accounts can be applied to native Antigravity (AGY) and the Oh My Pi (OMP) account pool
- Native/OMP account badges (`A` / `O`) show where each canonical account is active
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
- `h` `j` `k` `l` — Vim-style navigation
- `Enter` — open actions menu for account and app-level actions
- `r` — refresh active account
- `R` — refresh all accounts
- `i` — show account details
- `n` — add account (OAuth)
- `x` — delete active account
- `o` — choose harness targets and apply the active account (available targets are selected initially)
- `p` — confirm and restore all canonical accounts to the OMP pool
- `v` / `c` — switch view mode (also available via actions menu)
- `tab` / `m` — toggle Groups / All models in tabs view
- `s` — open settings (auto-refresh intervals, update check)
- `u` — open update prompt when an update is available
- `?` — open grouped keyboard help
- `Esc` — close modal/info/error/notice (or quit if nothing is open)
- `q` / `Ctrl+C` — quit

The harness selector keeps unavailable targets visible and dimmed so a saved
preference can be confirmed later when that harness is installed. Applying to
AGY replaces the native Antigravity profile credential. A successful AGY apply
updates the native profile atomically and requires restarting Antigravity to
load the selected account; applying to OMP replaces other `google-antigravity`
rows until the pool is restored with `p`.
