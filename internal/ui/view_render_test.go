package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

func testViewModel(t *testing.T) Model {
	t.Helper()
	account := &config.TokenFile{Key: "acc-1", Email: "demo@example.test"}
	m := InitialModel([]*config.TokenFile{account}, false)
	m.Width = 120
	m.Height = 40

	updated, _ := m.Update(DataMsg{
		AccountKey: "acc-1",
		Data:       testQuotaFull(),
	})
	got := updated.(Model)
	if got.Loading {
		t.Fatalf("expected loading to clear after data arrives")
	}
	return got
}

func TestViewRendersGroupsModeWithQuotaData(t *testing.T) {
	m := testViewModel(t)

	out := ansi.Strip(m.View())
	for _, want := range []string{
		"Antigravity Quota",
		"Gemini Models",
		"5 hour",
		"72%",
		"Weekly",
		"58%",
		"Claude Models",
		"34%",
		"←→ Move",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in groups view:\n%s", want, out)
		}
	}
}

func TestViewRendersAllModelsMode(t *testing.T) {
	m := testViewModel(t)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	got := updated.(Model)
	if got.Mode != ModeAll {
		t.Fatalf("expected m key to switch to all-models mode")
	}

	out := ansi.Strip(got.View())
	for _, want := range []string{
		"All Models (2)",
		"Claude",
		"Gemini",
		"claude-sonnet-4-5",
		"66%",
		"gemini-3-pro",
		"83%",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in all-models view:\n%s", want, out)
		}
	}
}

func TestViewRendersCompactModeWithPrimaryBucket(t *testing.T) {
	m := testViewModel(t)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	got := updated.(Model)
	if !got.CompactMode {
		t.Fatalf("expected v key to switch to compact mode")
	}

	out := ansi.Strip(got.View())
	for _, want := range []string{
		"demo@example.test",
		"58%",
		"↑↓ Move",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in compact view:\n%s", want, out)
		}
	}
}
