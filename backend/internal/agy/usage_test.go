package agy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/config"
)

func TestParseUsageJSON(t *testing.T) {
	sample := `{
		"status": "SUCCESS",
		"response": "ignored when json groups exist",
		"command": {
			"name": "usage",
			"data": {
				"description": "Quota summary",
				"groups": [
					{
						"name": "Gemini Models",
						"description": "Models within this group: Gemini Neon, Gemini Carbon, Orchestrator (Neon)",
						"buckets": [
							{
								"id": "gemini-weekly",
								"name": "Weekly Limit Remaining",
								"window": "weekly",
								"remaining_fraction": 0.7547,
								"reset_time": "2026-12-26T05:52:49Z"
							},
							{
								"id": "gemini-5h",
								"name": "Five Hour Limit Remaining",
								"window": "5h",
								"remaining_fraction": 0.1239,
								"reset_time": "2026-12-25T06:55:28Z"
							}
						]
					},
					{
						"name": "Claude and GPT models",
						"description": "Models within this group: Claude Opus 5.5, Claude Sonnet 5.5",
						"buckets": [
							{
								"id": "3p-weekly",
								"name": "Weekly Limit Remaining",
								"window": "weekly",
								"remaining_fraction": 1
							}
						]
					}
				]
			}
		}
	}`

	groups, err := parseUsageOutput([]byte(sample))
	if err != nil {
		t.Fatalf("parseUsageOutput: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	if groups[0].Name != "Gemini Models" || len(groups[0].Models) != 3 {
		t.Fatalf("unexpected group 0: %+v", groups[0])
	}
	if groups[0].Buckets[0].RemainingPercent != 75 || groups[0].Buckets[1].RemainingPercent != 12 {
		t.Fatalf("unexpected gemini buckets: %+v", groups[0].Buckets)
	}
	if groups[1].Buckets[0].RemainingPercent != 100 || groups[1].Buckets[0].ResetTime != "" {
		t.Fatalf("unexpected 3p bucket: %+v", groups[1].Buckets[0])
	}
}

func TestParseUsageTextFallback(t *testing.T) {
	raw := "Gemini Models\tWeekly Limit Remaining\t75%\t2026-12-26T05:52:49Z\r\n" +
		"\x1b[32mGemini Models\tFive Hour Limit Remaining\t12%\t2026-12-25T06:55:28Z\x1b[0m\n" +
		"Claude and GPT models\tWeekly Limit Remaining\t100%\t\n"

	groups, err := parseUsageOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseUsageOutput text fallback: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	if len(groups[0].Buckets) != 2 || groups[0].Buckets[1].Window != "5h" || groups[0].Buckets[1].RemainingPercent != 12 {
		t.Fatalf("unexpected fallback gemini group: %+v", groups[0])
	}
	if groups[1].Buckets[0].RemainingPercent != 100 {
		t.Fatalf("unexpected fallback claude group: %+v", groups[1])
	}
}

func TestUsageAndModelsCaching(t *testing.T) {
	tmp := t.TempDir()
	usageCounter := filepath.Join(tmp, "usage.count")
	modelsCounter := filepath.Join(tmp, "models.count")
	fakeBin := filepath.Join(tmp, "agy")

	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"usage\" ]; then\n" +
		"  echo x >> '" + usageCounter + "'\n" +
		"  printf '%s\\n' '{\"status\":\"SUCCESS\",\"command\":{\"name\":\"usage\",\"data\":{\"groups\":[{\"name\":\"Gemini Models\",\"description\":\"Models within this group: Gemini Neon\",\"buckets\":[{\"id\":\"gemini-5h\",\"name\":\"Five Hour Limit Remaining\",\"window\":\"5h\",\"remaining_fraction\":0.42}]}]}}}'\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"models\" ]; then\n" +
		"  echo x >> '" + modelsCounter + "'\n" +
		"  printf '\\033[36mgemini-neon-high  Gemini Neon (High)\\033[0m\\r\\n'\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 1\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}

	cfgStore, err := config.NewStore(config.Paths{
		DataDir:      tmp,
		HomeDir:      filepath.Join(tmp, "home"),
		BinDir:       filepath.Join(tmp, "bin"),
		ConfigFile:   filepath.Join(tmp, "config.json"),
		SessionsFile: filepath.Join(tmp, "sessions.json"),
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := cfgStore.Update(func(c *config.Config) {
		c.AgyBinaryPath = fakeBin
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	mgr := NewManager(cfgStore)

	// Usage caching
	r1 := mgr.GetUsage(context.Background(), false)
	r2 := mgr.GetUsage(context.Background(), false)
	if !r1.Available || !r2.Available || r1.Groups[0].Buckets[0].RemainingPercent != 42 {
		t.Fatalf("unexpected usage reports: r1=%+v r2=%+v", r1, r2)
	}
	countUsage := func() int {
		b, _ := os.ReadFile(usageCounter)
		return strings.Count(string(b), "x")
	}
	if got := countUsage(); got != 1 {
		t.Fatalf("expected cached usage to invoke CLI once, got %d", got)
	}
	r3 := mgr.GetUsage(context.Background(), true)
	if !r3.Available || countUsage() != 2 {
		t.Fatalf("expected force refresh usage to invoke CLI twice, got %d", countUsage())
	}

	// Models caching + ANSI/CR cleanup
	m1, err := mgr.ListModelsWithRefresh(context.Background(), false)
	if err != nil {
		t.Fatalf("ListModelsWithRefresh 1: %v", err)
	}
	m2, err := mgr.ListModelsWithRefresh(context.Background(), false)
	if err != nil {
		t.Fatalf("ListModelsWithRefresh 2: %v", err)
	}
	if len(m1) != 1 || m1[0].ID != "gemini-neon-high" || m1[0].Label != "Gemini Neon (High)" {
		t.Fatalf("unexpected cleaned models: %+v", m1)
	}
	if len(m2) != 1 {
		t.Fatalf("unexpected cached models: %+v", m2)
	}
	countModels := func() int {
		b, _ := os.ReadFile(modelsCounter)
		return strings.Count(string(b), "x")
	}
	if got := countModels(); got != 1 {
		t.Fatalf("expected cached models to invoke CLI once, got %d", got)
	}
	if _, err := mgr.ListModelsWithRefresh(context.Background(), true); err != nil {
		t.Fatalf("ListModelsWithRefresh force: %v", err)
	}
	if got := countModels(); got != 2 {
		t.Fatalf("expected force refresh models to invoke CLI twice, got %d", got)
	}
}

func TestFormatUsageTextAndNormalizeEffort(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", true},
		{"default", "", true},
		{"CLEAR", "", true},
		{" High ", "high", true},
		{"xhigh", "xhigh", true},
		{"invalid", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeEffort(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("NormalizeEffort(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	txt := FormatUsageText(UsageReport{
		Available: true,
		Groups: []QuotaGroup{
			{
				Name: "Gemini Models",
				Buckets: []QuotaBucket{
					{Window: "5h", RemainingPercent: 18},
					{Window: "weekly", RemainingPercent: 75},
				},
			},
		},
	})
	if !strings.Contains(txt, "Gemini Models") || !strings.Contains(txt, "5小时剩余 18%") || !strings.Contains(txt, "本周剩余 75%") {
		t.Fatalf("unexpected FormatUsageText output:\n%s", txt)
	}

	errTxt := FormatUsageText(UsageReport{Available: false, Error: "网络超时"})
	if !strings.Contains(errTxt, "网络超时") {
		t.Fatalf("expected error detail in FormatUsageText, got %q", errTxt)
	}
}
