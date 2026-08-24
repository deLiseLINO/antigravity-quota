package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
)

func TestRenderBucketRow_StaysWithinViewportWidth(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.0, time.Now().Add(48*time.Hour)))
	model.Width = 90

	row := model.renderBucketRow(model.Summary.Groups[0].Buckets[0], "account-1")
	if got := ansi.StringWidth(row); got > model.Width {
		t.Fatalf("row width = %d, want <= %d\n%s", got, model.Width, ansi.Strip(row))
	}
}

func TestRenderSkeletonRow_StaysWithinViewportWidth(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(0.5, time.Now()))
	model.Width = 88

	row := model.renderSkeletonRow()
	if got := ansi.StringWidth(row); got > model.Width {
		t.Fatalf("status row width = %d, want <= %d\n%s", got, model.Width, ansi.Strip(row))
	}
}

func TestRenderBucketRow_PrefersKeepingResetTextComplete(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Width = 120

	row := ansi.Strip(model.renderBucketRow(model.Summary.Groups[0].Buckets[0], "account-1"))
	if !strings.Contains(row, "Resets ") {
		t.Fatalf("expected reset text in row, got: %q", row)
	}
	if strings.HasSuffix(strings.TrimSpace(row), "...") {
		t.Fatalf("expected reset text to stay complete by shrinking bar first, got: %q", row)
	}
}

func TestRenderBucketRow_LeavesRightEdgeSafetyMargin(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))

	for width := 88; width <= 180; width++ {
		model.Width = width
		row := model.renderBucketRow(model.Summary.Groups[0].Buckets[0], "account-1")
		if got := ansi.StringWidth(row); got >= model.Width {
			t.Fatalf("width=%d row width=%d, want < %d\nafter strip: %q", width, got, model.Width, ansi.Strip(row))
		}
	}
}

func TestRenderBucketRow_NarrowWidthKeepsResetSuffixByShrinkingLeftFirst(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Width = 100

	row := ansi.Strip(model.renderBucketRow(model.Summary.Groups[0].Buckets[0], "account-1"))
	if !strings.Contains(row, "(6d") {
		t.Fatalf("expected reset suffix to remain visible by shrinking left segment first, got: %q", row)
	}
}

func TestRenderBucketRow_VeryNarrowKeepsResetTextAndSuffixVisible(t *testing.T) {
	model := testLayoutModelWithBucket(layoutWeeklyBucket(1.0, time.Now().Add(6*24*time.Hour+23*time.Hour)))
	model.Width = 60

	row := ansi.Strip(model.renderBucketRow(model.Summary.Groups[0].Buckets[0], "account-1"))
	if !strings.Contains(row, "…") {
		t.Fatalf("expected truncated reset text on very narrow width, got: %q", row)
	}
	if !strings.Contains(row, "6d") {
		t.Fatalf("expected remaining duration to stay visible, got: %q", row)
	}
}

func TestRenderBucketRow_NarrowWidthTruncatesCustomLabelFromRight(t *testing.T) {
	bucket := api.QuotaBucket{
		BucketID:          "custom-monthly",
		DisplayName:       "Monthly usage limit",
		Window:            "month",
		RemainingFraction: 1.0,
		ResetTime:         time.Now().Add(6*24*time.Hour + 23*time.Hour),
	}
	model := testLayoutModelWithBucket(bucket)
	model.Width = 84

	row := ansi.Strip(model.renderBucketRow(model.Summary.Groups[0].Buckets[0], "account-1"))
	if !strings.Contains(row, "Monthly") || !strings.Contains(row, "…") {
		t.Fatalf("expected right-side truncation for bucket label, got: %q", row)
	}
	if strings.Contains(row, "…y usage limit") {
		t.Fatalf("did not expect left-side truncation for bucket label, got: %q", row)
	}
	if !strings.Contains(row, "6d") {
		t.Fatalf("expected reset suffix to remain visible, got: %q", row)
	}
}
