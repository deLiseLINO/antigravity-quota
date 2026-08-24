package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

func TestDataMsgStartsTabWindowAnimationsForActiveAccount(t *testing.T) {
	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com"}
	m := InitialModel([]*config.TokenFile{account}, false)
	m.LoadingMap = map[string]bool{"acc-1": true}

	updated, _ := m.Update(DataMsg{
		AccountKey: "acc-1",
		Data: testQuotaWithModels(0.7,
			api.ModelQuota{Name: "claude-sonnet-4", Quota: 0.2},
			api.ModelQuota{Name: "gemini-2.5-pro", Quota: 0.5},
		),
	})
	got := updated.(Model)

	// one bucket + two models
	if len(got.tabWindowAnimations) != 3 {
		t.Fatalf("expected 3 tab window animations, got %d", len(got.tabWindowAnimations))
	}
	if !got.animationTicking {
		t.Fatalf("expected tab window ticker to be active")
	}
}

func TestTabWindowAnimationAdvancesAndCompletes(t *testing.T) {
	account := &config.TokenFile{Key: "acc-1", Email: "user@example.com"}
	m := InitialModel([]*config.TokenFile{account}, false)
	m.LoadingMap = map[string]bool{"acc-1": true}

	updated, _ := m.Update(DataMsg{
		AccountKey: "acc-1",
		Data:       testQuota(0.8),
	})
	got := updated.(Model)

	bucket := got.UsageData["acc-1"].Summary.Groups[0].Buckets[0]
	key := bucketAnimationKey("acc-1", bucket)
	anim, ok := got.tabWindowAnimations[key]
	if !ok {
		t.Fatalf("expected tab window animation for weekly bucket")
	}

	halfNow := anim.StartedAt.Add(anim.Duration / 2)
	midUpdated, _ := got.Update(AnimationFrameMsg{Now: halfNow})
	mid := midUpdated.(Model)
	midAnim, ok := mid.tabWindowAnimations[key]
	if !ok {
		t.Fatalf("expected tab animation to still exist at half duration")
	}
	if midAnim.Current <= 0 || midAnim.Current >= 0.8 {
		t.Fatalf("expected intermediate tab animation value between 0 and 0.8, got %.3f", midAnim.Current)
	}

	endNow := anim.StartedAt.Add(anim.Duration + time.Millisecond)
	finalUpdated, _ := mid.Update(AnimationFrameMsg{Now: endNow})
	final := finalUpdated.(Model)
	if _, ok := final.tabWindowAnimations[key]; ok {
		t.Fatalf("expected tab animation to finish and be removed")
	}
	if final.animationTicking {
		t.Fatalf("expected tab animation ticker to stop after completion")
	}
}

func TestTabWindowAnimationStartsOnActiveAccountSwitch(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "acc-1", Email: "a@example.com"},
		{Key: "acc-2", Email: "b@example.com"},
	}
	m := InitialModel(accounts, false)
	m.UsageData = map[string]api.AccountQuota{
		"acc-1": testQuota(0.55),
		"acc-2": testQuota(0.1),
	}
	m.Loading = false

	navUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	nav := navUpdated.(Model)
	if len(nav.tabWindowAnimations) == 0 {
		t.Fatalf("expected tab animations to start on active account switch")
	}
	bucket := nav.UsageData["acc-2"].Summary.Groups[0].Buckets[0]
	key := bucketAnimationKey("acc-2", bucket)
	anim, ok := nav.tabWindowAnimations[key]
	if !ok {
		t.Fatalf("expected animation for switched active account bucket")
	}
	if anim.Duration != tabSwitchAnimationDuration {
		t.Fatalf("expected switch animation duration %v, got %v", tabSwitchAnimationDuration, anim.Duration)
	}
	if anim.From != 0 {
		t.Fatalf("expected switch animation to start from zero, got %.3f", anim.From)
	}
}

func TestTabWindowAnimationDoesNotStartOnSwitchWithoutData(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "acc-1", Email: "a@example.com"},
		{Key: "acc-2", Email: "b@example.com"},
	}
	m := InitialModel(accounts, false)
	m.UsageData = map[string]api.AccountQuota{
		"acc-1": testQuota(0.55),
	}
	m.Loading = false

	navUpdated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRight})
	nav := navUpdated.(Model)
	if len(nav.tabWindowAnimations) != 0 {
		t.Fatalf("did not expect switch animation when target account has no data, got %d animations", len(nav.tabWindowAnimations))
	}
}
