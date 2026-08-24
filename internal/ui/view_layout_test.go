package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

func TestRenderGroupsViewSingleBucketHasGroupHeader(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))

	out := ansi.Strip(model.renderGroupsView())
	hasGroupHeader := false
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "Gemini Models" {
			hasGroupHeader = true
			break
		}
	}
	if !hasGroupHeader {
		t.Fatalf("expected standalone group header for single bucket output:\n%s", out)
	}
	if !strings.Contains(out, "Weekly") {
		t.Fatalf("expected bucket label in output, got:\n%s", out)
	}
}

func TestRenderGroupsViewMultipleGroupsKeepHeaders(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.Summary = testQuotaFull().Summary

	out := ansi.Strip(model.renderGroupsView())
	hasGemini := false
	hasClaude := false
	for _, line := range strings.Split(out, "\n") {
		switch strings.TrimSpace(line) {
		case "Gemini Models":
			hasGemini = true
		case "Claude Models":
			hasClaude = true
		}
	}
	if !hasGemini {
		t.Fatalf("expected Gemini Models group header, got:\n%s", out)
	}
	if !hasClaude {
		t.Fatalf("expected Claude Models group header, got:\n%s", out)
	}
	if !strings.Contains(out, "5 hour") || !strings.Contains(out, "Weekly") {
		t.Fatalf("expected both bucket labels in output, got:\n%s", out)
	}
}

func TestViewCentersContentInLargeViewport(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.Width = 180
	model.Height = 40

	out := ansi.Strip(model.View())
	titleLine := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "Antigravity Quota") {
			titleLine = line
			break
		}
	}
	if titleLine == "" {
		t.Fatalf("title line not found in rendered output")
	}
	if !strings.HasPrefix(titleLine, "  ") {
		t.Fatalf("expected centered line with left padding, got: %q", titleLine)
	}
}

func TestViewHeaderHintKeepsVisibleGapFromTitle(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.Width = 180
	model.Height = 40
	model.UpdateAvailableHint = "Update available • press u"

	out := ansi.Strip(model.View())
	for _, line := range strings.Split(out, "\n") {
		titlePos := strings.Index(line, "Antigravity Quota")
		hintPos := strings.Index(line, "Update available")
		if titlePos >= 0 && hintPos >= 0 {
			titleEnd := titlePos + len("Antigravity Quota")
			if hintPos-titleEnd < headerUpdateHintGap {
				t.Fatalf("header hint gap = %d, want >= %d in line %q", hintPos-titleEnd, headerUpdateHintGap, line)
			}
			return
		}
	}
	t.Fatalf("expected title and hint on the same line in rendered output:\n%s", out)
}

func TestViewTabModeAddsBlankLineBeforeTabs(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.Width = 180
	model.Height = 40
	model.CompactMode = false

	out := ansi.Strip(model.View())
	lines := strings.Split(out, "\n")

	titleIdx := -1
	tabsIdx := -1
	for i, line := range lines {
		if titleIdx == -1 && strings.Contains(line, "Antigravity Quota") {
			titleIdx = i
		}
		if tabsIdx == -1 && strings.Contains(line, "user@example.test") {
			tabsIdx = i
		}
	}

	if titleIdx == -1 || tabsIdx == -1 {
		t.Fatalf("expected both title and tabs in output:\n%s", out)
	}
	if tabsIdx-titleIdx < 2 {
		t.Fatalf("expected at least one blank line between header and tabs, got titleIdx=%d tabsIdx=%d\n%s", titleIdx, tabsIdx, out)
	}
}

func TestViewUsesCompactFooterOnMainScreen(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))

	out := ansi.Strip(model.View())
	if !strings.Contains(out, "←→ Move") || !strings.Contains(out, "Enter Menu") || !strings.Contains(out, "? Help") {
		t.Fatalf("expected compact footer with primary actions:\n%s", out)
	}
	if strings.Contains(out, "r Refresh") || strings.Contains(out, "R All") {
		t.Fatalf("did not expect refresh hints in footer:\n%s", out)
	}
	if strings.Contains(out, "o Apply") {
		t.Fatalf("did not expect apply shortcut in footer:\n%s", out)
	}
}

func TestViewUsesCompactModeSpecificFooter(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.CompactMode = true

	out := ansi.Strip(model.View())
	if !strings.Contains(out, "↑↓ Move") || strings.Contains(out, "←→ Move") {
		t.Fatalf("expected compact-mode footer navigation hint:\n%s", out)
	}
	if !strings.Contains(out, "Enter Menu") {
		t.Fatalf("expected compact-mode footer actions:\n%s", out)
	}
	if strings.Contains(out, "r Refresh") || strings.Contains(out, "R All") {
		t.Fatalf("did not expect refresh hints in compact footer:\n%s", out)
	}
}

func TestViewKeepsFooterWhenHelpOverlayIsOpen(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.HelpVisible = true

	out := ansi.Strip(model.View())
	if !strings.Contains(out, "Enter Menu") || !strings.Contains(out, "? Help") {
		t.Fatalf("expected footer to remain visible behind help overlay:\n%s", out)
	}
	if !strings.Contains(out, "Keyboard help") {
		t.Fatalf("expected help overlay content:\n%s", out)
	}
}

func TestViewKeepsFooterWhenActionMenuIsOpen(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.ActionMenuVisible = true

	out := ansi.Strip(model.View())
	if !strings.Contains(out, "Enter Menu") || !strings.Contains(out, "? Help") {
		t.Fatalf("expected footer to remain visible behind action menu:\n%s", out)
	}
	if !strings.Contains(out, "Account actions") {
		t.Fatalf("expected action menu overlay content:\n%s", out)
	}
}

func TestViewKeepsFooterWhenDeleteModalIsOpen(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.DeleteConfirm = true

	out := ansi.Strip(model.View())
	if !strings.Contains(out, "Enter Menu") || !strings.Contains(out, "? Help") {
		t.Fatalf("expected footer to remain visible behind delete modal:\n%s", out)
	}
	if !strings.Contains(out, "Delete account") {
		t.Fatalf("expected delete modal content:\n%s", out)
	}
}

func TestViewKeepsFooterWhenNoticeIsOpen(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.3, time.Now().Add(2*time.Hour)))
	model.Notice = "saved"

	out := ansi.Strip(model.View())
	if !strings.Contains(out, "Enter Menu") || !strings.Contains(out, "? Help") {
		t.Fatalf("expected footer to remain visible behind notice modal:\n%s", out)
	}
	if !strings.Contains(out, "saved") {
		t.Fatalf("expected notice modal content:\n%s", out)
	}
}

func TestRenderCompactView_MixedRowsStayAligned(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "first@example.test"},
		{Key: "a2", Email: "second@example.test"},
		{Key: "a3", Email: "third@example.test"},
	}
	model := testCompactModel(150, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(0.3, time.Now().Add(2*time.Hour)),
	})
	model.ActiveAccountIx = 0
	model.LoadingMap = map[string]bool{"a2": true}

	out := ansi.Strip(model.View())
	if !strings.Contains(out, "Loading...") {
		t.Fatalf("expected loading status in compact view:\n%s", out)
	}
	if !strings.Contains(out, "Queued...") {
		t.Fatalf("expected queued status in compact view:\n%s", out)
	}
	if !strings.Contains(out, "30%") {
		t.Fatalf("expected percentage metadata in compact view:\n%s", out)
	}
}

func TestRenderCompactView_NarrowWidthRendersWithoutBreakage(t *testing.T) {
	model := testCompactModel(72, []*config.TokenFile{{Key: "a1", Email: "user@example.test"}}, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(0.3, time.Now().Add(2*time.Hour)),
	})
	model.LoadingMap = map[string]bool{"a1": true}

	out := ansi.Strip(model.renderCompactView())
	if !strings.Contains(out, "Loading...") {
		t.Fatalf("expected loading state in narrow mode output:\n%s", out)
	}
	if !strings.Contains(out, "user@example.test") {
		t.Fatalf("expected account label in narrow mode output:\n%s", out)
	}
}

func TestRenderCompactView_NarrowWidthDoesNotOverflowLineWidth(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "clawsharedbot.hastily044@site.test"},
		{Key: "a2", Email: "delise.nl.test@gmail.com"},
	}
	model := testCompactModel(92, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)),
		"a2": compactWeeklyQuota(0.79, time.Now().Add(6*24*time.Hour+23*time.Hour)),
	})

	out := ansi.Strip(model.renderCompactView())
	limit := model.preferredContentWidth()
	for i, line := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(line); w > limit {
			t.Fatalf("line %d width=%d exceeds limit=%d: %q", i, w, limit, line)
		}
	}
}

func TestRenderCompactView_VeryNarrowWidthDoesNotSplitPercentLines(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "clawsharedbot.hastily044@site.test"},
		{Key: "a2", Email: "delise.nl.test@gmail.com"},
	}
	model := testCompactModel(60, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)),
		"a2": compactWeeklyQuota(0.78, time.Now().Add(6*24*time.Hour+23*time.Hour)),
	})

	out := ansi.Strip(model.renderCompactView())
	if strings.Contains(out, "\n.0%") {
		t.Fatalf("expected percent text to stay on same line without split, got:\n%s", out)
	}
}

func TestView_CompactNarrowDoesNotWrapPercentFragmentsToOwnLines(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "clawsharedbot.hastily044@site.test"},
		{Key: "a2", Email: "delise.nl.test@gmail.com"},
		{Key: "a3", Email: "delise.usa10@gmail.com"},
		{Key: "a4", Email: "delise.usa30@gmail.com"},
	}
	usage := make(map[string]api.AccountQuota, len(accounts))
	for _, acc := range accounts {
		usage[acc.Key] = compactWeeklyQuota(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour))
	}
	model := testCompactModel(60, accounts, usage)
	model.Height = 36

	out := ansi.Strip(model.View())
	for _, line := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(line); w > model.Width {
			t.Fatalf("expected compact view line width <= %d, got %d in %q", model.Width, w, line)
		}
	}
	if strings.Contains(out, "\n.0%") || strings.Contains(out, "\n  .0%") {
		t.Fatalf("expected no wrapped percent fragments, got:\n%s", out)
	}
}

func TestRenderCompactView_LoadingAndQueuedShareRowGeometry(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "first@example.test"},
		{Key: "a2", Email: "second@example.test"},
		{Key: "a3", Email: "third@example.test"},
	}
	model := testCompactModel(140, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(0.3, time.Now().Add(2*time.Hour)),
	})
	model.LoadingMap = map[string]bool{"a2": true}

	out := ansi.Strip(model.renderCompactView())
	lines := make([]string, 0, 3)
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) != 3 {
		t.Fatalf("expected 3 non-empty lines, got %d", len(lines))
	}

	loadingWidth := ansi.StringWidth(strings.TrimRight(lines[1], " "))
	queuedWidth := ansi.StringWidth(strings.TrimRight(lines[2], " "))
	diff := loadingWidth - queuedWidth
	if diff < 0 {
		diff = -diff
	}
	if diff > 1 {
		t.Fatalf("expected loading and queued rows to have near-equal width, got %d vs %d", loadingWidth, queuedWidth)
	}
}

func TestView_DoesNotOverflowViewportWidthOnNarrowScreen(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Width = 120
	model.Height = 30

	out := model.View()
	for _, line := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(line); w > model.Width {
			t.Fatalf("line width = %d, want <= %d\n%s", w, model.Width, ansi.Strip(line))
		}
	}
}

func TestRenderAccountTabs_DoesNotOverflowOnNarrowScreen(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "11.gas910@8alias.com"},
		{Key: "a2", Email: "clawsharedbot.hastily044@site.test"},
		{Key: "a3", Email: "delise.nl.test@gmail.com"},
		{Key: "a4", Email: "delise.usa10@gmail.com"},
	}
	model := testCompactModel(96, accounts, nil)
	model.CompactMode = false
	model.ActiveAccountIx = 1

	tabs := model.renderAccountTabs()
	if w := ansi.StringWidth(tabs); w > model.Width-8 {
		t.Fatalf("tabs width = %d, want <= %d\n%s", w, model.Width-8, ansi.Strip(tabs))
	}
}

func TestRenderAccountTabs_ShowsNoMoreThanThreeAccounts(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "acc1@example.test"},
		{Key: "a2", Email: "acc2@example.test"},
		{Key: "a3", Email: "acc3@example.test"},
		{Key: "a4", Email: "acc4@example.test"},
		{Key: "a5", Email: "acc5@example.test"},
	}
	model := testCompactModel(220, accounts, nil)
	model.CompactMode = false
	model.ActiveAccountIx = 2

	tabs := ansi.Strip(model.renderAccountTabs())
	visible := 0
	for _, account := range accounts {
		if strings.Contains(tabs, account.Email) {
			visible++
		}
	}
	if visible > 3 {
		t.Fatalf("visible accounts = %d, want <= 3; tabs=%q", visible, tabs)
	}
}

func TestView_DoesNotOverflowAcrossTypicalViewportRange(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "11.gas910@8alias.com"},
		{Key: "a2", Email: "clawsharedbot.hastily044@site.test"},
		{Key: "a3", Email: "delise.nl.test@gmail.com"},
		{Key: "a4", Email: "delise.usa10@gmail.com"},
	}
	model := testCompactModel(0, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)),
	})
	model.CompactMode = false
	model.Height = 28
	model.Summary = model.UsageData["a1"].Summary

	for width := 88; width <= 240; width++ {
		model.Width = width
		out := model.View()
		for _, line := range strings.Split(out, "\n") {
			if got := ansi.StringWidth(line); got > model.Width {
				t.Fatalf("width=%d line width=%d exceeds viewport\n%s", width, got, ansi.Strip(line))
			}
		}
	}
}

func TestView_MediumViewportKeepsHorizontalInset(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Width = 120
	model.Height = 28

	out := ansi.Strip(model.View())
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "Antigravity Quota") {
			if !strings.HasPrefix(line, "  ") {
				t.Fatalf("expected at least two leading spaces before title on medium viewport, got %q", line)
			}
			return
		}
	}
	t.Fatalf("title line not found in output:\n%s", out)
}

func TestView_FillsViewportCanvasWhenSizeIsKnown(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Width = 120
	model.Height = 24

	out := model.View()
	lines := strings.Split(out, "\n")
	if len(lines) != model.Height {
		t.Fatalf("line count = %d, want %d", len(lines), model.Height)
	}

	for i, line := range lines {
		if got := ansi.StringWidth(line); got != model.Width {
			t.Fatalf("line %d width = %d, want %d\n%s", i, got, model.Width, ansi.Strip(line))
		}
	}
}

func TestView_WideViewportStaysVisiblyCentered(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Width = 220
	model.Height = 30

	out := ansi.Strip(model.View())
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "Antigravity Quota") {
			if !strings.HasPrefix(line, "                    ") { // at least ~20 spaces
				t.Fatalf("expected title to remain visually centered on wide viewport, got %q", line)
			}
			return
		}
	}
	t.Fatalf("title line not found in output:\n%s", out)
}

func TestView_TitleIsCenteredAcrossViewportWidths(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Height = 30

	for width := 176; width <= 320; width += 8 {
		model.Width = width
		out := ansi.Strip(model.View())
		found := false
		for _, line := range strings.Split(out, "\n") {
			if !strings.Contains(line, "Antigravity Quota") {
				continue
			}
			found = true
			title := strings.TrimSpace(line)
			titleWidth := ansi.StringWidth(title)
			expected := (model.Width - titleWidth) / 2
			actual := len(line) - len(strings.TrimLeft(line, " "))
			if actual < expected-2 || actual > expected+2 {
				t.Fatalf("width=%d title left=%d expected≈%d line=%q", width, actual, expected, line)
			}
			break
		}
		if !found {
			t.Fatalf("title line not found for width=%d", width)
		}
	}
}

func barCenterInLine(line string) int {
	runes := []rune(line)
	startBar := -1
	endBar := -1
	for i, r := range runes {
		if r == '█' || r == '·' {
			if startBar < 0 {
				startBar = i
			}
			endBar = i
		} else if startBar >= 0 {
			break
		}
	}
	if startBar < 0 || endBar < startBar {
		return -1
	}
	return startBar + ((endBar - startBar) / 2)
}

func testBarAlignmentModel(activeIx int) Model {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "11.gas910@8alias.com"},
		{Key: "a2", Email: "clawsharedbot.hastily044@site.test"},
		{Key: "a3", Email: "delise.nl.test@gmail.com"},
	}
	model := testCompactModel(0, accounts, nil)
	model.CompactMode = false
	model.ActiveAccountIx = activeIx
	bucket := layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour))
	model.Summary = api.QuotaSummaryData{
		Groups: []api.QuotaGroup{{DisplayName: "Gemini Models", Buckets: []api.QuotaBucket{bucket}}},
	}
	model.UsageData[accounts[activeIx].Key] = api.AccountQuota{Summary: model.Summary}
	return model
}

func TestView_WindowBarCenterAlignsWithTitleCenter(t *testing.T) {
	model := testBarAlignmentModel(1)
	model.Width = 200
	model.Height = 32

	out := ansi.Strip(model.View())
	titleCenter := -1
	barCenter := -1
	for _, line := range strings.Split(out, "\n") {
		if titleCenter < 0 && strings.Contains(line, "Antigravity Quota") {
			start := strings.Index(line, "Antigravity Quota")
			titleCenter = start + (len("Antigravity Quota") / 2)
		}
		if barCenter < 0 && strings.Contains(line, "Weekly") {
			barCenter = barCenterInLine(line)
		}
	}

	if titleCenter < 0 || barCenter < 0 {
		t.Fatalf("failed to detect title/bar centers in output:\n%s", out)
	}

	delta := titleCenter - barCenter
	if delta < -2 || delta > 2 {
		t.Fatalf("expected title/bar centers aligned, got title=%d bar=%d delta=%d", titleCenter, barCenter, delta)
	}
}

func TestView_WindowBarCenterStaysNearTitleCenterOnNarrowWidths(t *testing.T) {
	model := testBarAlignmentModel(1)
	model.Height = 32

	for _, width := range []int{96, 104, 112, 120} {
		model.Width = width
		out := ansi.Strip(model.View())

		titleCenter := -1
		barCenter := -1
		for _, line := range strings.Split(out, "\n") {
			if titleCenter < 0 && strings.Contains(line, "Antigravity Quota") {
				start := strings.Index(line, "Antigravity Quota")
				titleCenter = start + (len("Antigravity Quota") / 2)
			}
			if barCenter < 0 && strings.Contains(line, "Weekly") {
				barCenter = barCenterInLine(line)
			}
		}

		if titleCenter < 0 || barCenter < 0 {
			t.Fatalf("width=%d failed to detect title/bar centers in output:\n%s", width, out)
		}

		delta := titleCenter - barCenter
		if delta < -4 || delta > 4 {
			t.Fatalf("width=%d expected near-center alignment, got title=%d bar=%d delta=%d", width, titleCenter, barCenter, delta)
		}
	}
}

func TestRenderCompactView_GroupsExhaustedAccountsAtBottom(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "normal-1@example.test"},
		{Key: "a2", Email: "exhausted@example.test"},
		{Key: "a3", Email: "normal-2@example.test"},
	}
	model := testCompactModel(150, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(0.4, time.Now().Add(2*time.Hour)),
		"a2": compactWeeklyQuota(0.0, time.Now().Add(2*time.Hour)),
		"a3": compactWeeklyQuota(0.8, time.Now().Add(2*time.Hour)),
	})

	out := ansi.Strip(model.renderCompactView())
	headerIx := strings.Index(out, "Exhausted accounts")
	if headerIx < 0 {
		t.Fatalf("expected exhausted section header, got:\n%s", out)
	}

	normalIx := strings.Index(out, "normal-1@example.test")
	exhaustedIx := strings.Index(out, "exhausted@example.test")
	if normalIx < 0 || exhaustedIx < 0 {
		t.Fatalf("expected both normal and exhausted labels in output, got:\n%s", out)
	}
	if normalIx > headerIx {
		t.Fatalf("expected normal accounts before exhausted header, got:\n%s", out)
	}
	if exhaustedIx < headerIx {
		t.Fatalf("expected exhausted account below exhausted header, got:\n%s", out)
	}
}

func TestRenderCompactView_StickyExhaustedAccountJoinsExhaustedSection(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "normal@example.test"},
		{Key: "a2", Email: "sticky@example.test"},
	}
	model := testCompactModel(150, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(0.4, time.Now().Add(2*time.Hour)),
		"a2": compactWeeklyQuota(0.25, time.Now().Add(2*time.Hour)),
	})
	model.ExhaustedSticky = map[string]bool{"a2": true}

	out := ansi.Strip(model.renderCompactView())
	headerIx := strings.Index(out, "Exhausted accounts")
	stickyIx := strings.Index(out, "sticky@example.test")
	if headerIx < 0 || stickyIx < 0 {
		t.Fatalf("expected exhausted header and account in output, got:\n%s", out)
	}
	if stickyIx < headerIx {
		t.Fatalf("expected sticky-exhausted account in exhausted section, got:\n%s", out)
	}
}

func TestRenderCompactView_LoadingAccountStaysInMainSection(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "loading@example.test"},
		{Key: "a2", Email: "exhausted@example.test"},
	}
	model := testCompactModel(150, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(0.0, time.Now().Add(2*time.Hour)),
		"a2": compactWeeklyQuota(0.0, time.Now().Add(2*time.Hour)),
	})
	model.LoadingMap = map[string]bool{"a1": true}

	out := ansi.Strip(model.renderCompactView())
	headerIx := strings.Index(out, "Exhausted accounts")
	loadingIx := strings.Index(out, "loading@example.test")
	if headerIx < 0 || loadingIx < 0 {
		t.Fatalf("expected header and loading account in output, got:\n%s", out)
	}
	if loadingIx > headerIx {
		t.Fatalf("expected loading account to stay in main section, got:\n%s", out)
	}
}

func TestRenderCompactView_ActiveAccountHighlightWorksInExhaustedSection(t *testing.T) {
	accounts := []*config.TokenFile{
		{Key: "a1", Email: "normal@example.test"},
		{Key: "a2", Email: "exhausted@example.test"},
	}
	model := testCompactModel(150, accounts, map[string]api.AccountQuota{
		"a1": compactWeeklyQuota(0.4, time.Now().Add(2*time.Hour)),
		"a2": compactWeeklyQuota(0.0, time.Now().Add(2*time.Hour)),
	})
	model.ActiveAccountIx = 1

	out := ansi.Strip(model.renderCompactView())
	if !strings.Contains(out, "> exhausted@example.test") {
		t.Fatalf("expected active marker in exhausted section, got:\n%s", out)
	}
}
