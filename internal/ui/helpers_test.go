package ui

import (
	"time"

	"github.com/deLiseLINO/antigravity-quota/internal/api"
	"github.com/deLiseLINO/antigravity-quota/internal/config"
)

var t0 = time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)

func testQuota(weeklyFraction float64) api.AccountQuota {
	return api.AccountQuota{
		Summary: api.QuotaSummaryData{
			Groups: []api.QuotaGroup{
				{
					DisplayName: "Gemini Models",
					Buckets: []api.QuotaBucket{
						{
							BucketID:          "gemini-weekly",
							DisplayName:       "Weekly usage limit",
							Window:            "week",
							RemainingFraction: weeklyFraction,
							ResetTime:         time.Now().Add(2 * time.Hour),
						},
					},
				},
			},
		},
	}
}

func testQuotaWithModels(weeklyFraction float64, models ...api.ModelQuota) api.AccountQuota {
	data := testQuota(weeklyFraction)
	data.Models = api.AllModelsData{All: models}
	return data
}

func layoutWeeklyBucket(fraction float64, reset time.Time) api.QuotaBucket {
	return api.QuotaBucket{
		BucketID:          "gemini-weekly",
		DisplayName:       "Weekly usage limit",
		Window:            "week",
		RemainingFraction: fraction,
		ResetTime:         reset,
	}
}

func testLayoutModelWithBucket(bucket api.QuotaBucket) Model {
	account := &config.TokenFile{Key: "account-1", Email: "user@example.test"}
	m := InitialModel([]*config.TokenFile{account}, false)
	m.Loading = false
	m.Summary = api.QuotaSummaryData{
		Groups: []api.QuotaGroup{
			{DisplayName: "Gemini Models", Buckets: []api.QuotaBucket{bucket}},
		},
	}
	m.UsageData["account-1"] = api.AccountQuota{Summary: m.Summary}
	return m
}

func testCompactModel(width int, accounts []*config.TokenFile, usage map[string]api.AccountQuota) Model {
	m := InitialModel(accounts, true)
	m.Loading = false
	m.Width = width
	if usage != nil {
		m.UsageData = usage
	}
	return m
}

func compactWeeklyQuota(fraction float64, reset time.Time) api.AccountQuota {
	return api.AccountQuota{
		Summary: api.QuotaSummaryData{
			Groups: []api.QuotaGroup{
				{DisplayName: "Gemini Models", Buckets: []api.QuotaBucket{layoutWeeklyBucket(fraction, reset)}},
			},
		},
	}
}

func testQuotaFull() api.AccountQuota {
	return api.AccountQuota{
		Summary: api.QuotaSummaryData{
			Groups: []api.QuotaGroup{
				{
					DisplayName: "Gemini Models",
					Buckets: []api.QuotaBucket{
						{
							BucketID:          "gemini-5h",
							DisplayName:       "5 hour usage limit",
							Window:            "5h",
							RemainingFraction: 0.72,
							ResetTime:         time.Now().Add(5 * time.Hour),
						},
						{
							BucketID:          "gemini-weekly",
							DisplayName:       "Weekly usage limit",
							Window:            "week",
							RemainingFraction: 0.58,
							ResetTime:         time.Now().Add(4 * 24 * time.Hour),
						},
					},
				},
				{
					DisplayName: "Claude Models",
					Buckets: []api.QuotaBucket{
						{
							BucketID:          "claude-weekly",
							DisplayName:       "Weekly usage limit",
							Window:            "week",
							RemainingFraction: 0.34,
							ResetTime:         time.Now().Add(2 * 24 * time.Hour),
						},
					},
				},
			},
		},
		Models: api.AllModelsData{
			All: []api.ModelQuota{
				{Name: "claude-sonnet-4-5", Quota: 0.66, ResetTime: time.Now().Add(2 * 24 * time.Hour)},
				{Name: "gemini-3-pro", Quota: 0.83, ResetTime: time.Now().Add(5 * time.Hour)},
			},
		},
	}
}
