package agy

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	usageFetchTimeout = 15 * time.Second
	usageCacheTTL     = 60 * time.Second
)

// QuotaBucket describes a single rate-limit bucket (e.g. 5h or weekly) inside a quota group.
type QuotaBucket struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Window            string  `json:"window"`
	RemainingFraction float64 `json:"remaining_fraction"`
	RemainingPercent  int     `json:"remaining_percent"`
	ResetTime         string  `json:"reset_time,omitempty"`
}

// QuotaGroup describes a model family group returned by `agy usage --json`.
type QuotaGroup struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Models      []string      `json:"models,omitempty"`
	Buckets     []QuotaBucket `json:"buckets"`
}

// UsageReport is the normalized quota snapshot returned to the API and frontend.
type UsageReport struct {
	Available bool         `json:"available"`
	FetchedAt string       `json:"fetched_at,omitempty"`
	Groups    []QuotaGroup `json:"groups,omitempty"`
	Error     string       `json:"error,omitempty"`
}

type usageFetchCall struct {
	done   chan struct{}
	bin    string
	home   string
	gen    uint64
	report UsageReport
}

// GetUsage runs `agy usage --json` (with 60s caching and single-flight deduplication).
func (m *Manager) GetUsage(ctx context.Context, forceRefresh bool) UsageReport {
	bin := m.ResolveBinary()
	if bin == "" {
		return UsageReport{Available: false, Error: "尚未安装 agy CLI"}
	}
	homeDir := m.cfgStore.Paths().HomeDir

	if !forceRefresh {
		m.usageMu.Lock()
		if m.usageCached != nil &&
			m.usageCached.Available &&
			m.usageCachedBin == bin &&
			m.usageCachedHome == homeDir &&
			time.Since(m.usageCachedAt) < usageCacheTTL {
			rep := cloneUsageReport(*m.usageCached)
			m.usageMu.Unlock()
			return rep
		}
		m.usageMu.Unlock()
	}

	m.usageMu.Lock()
	if !forceRefresh &&
		m.usageInFlight != nil &&
		m.usageInFlight.bin == bin &&
		m.usageInFlight.home == homeDir &&
		m.usageInFlight.gen == m.usageGen {
		call := m.usageInFlight
		m.usageMu.Unlock()
		select {
		case <-call.done:
			return cloneUsageReport(call.report)
		case <-ctx.Done():
			return UsageReport{Available: false, Error: "查询额度超时"}
		}
	}

	if forceRefresh {
		m.usageGen++
	}
	call := &usageFetchCall{
		done: make(chan struct{}),
		bin:  bin,
		home: homeDir,
		gen:  m.usageGen,
	}
	m.usageInFlight = call
	m.usageMu.Unlock()

	go func() {
		rep := m.fetchUsage(context.Background(), bin)
		m.usageMu.Lock()
		if m.usageGen == call.gen && rep.Available {
			copied := cloneUsageReport(rep)
			m.usageCached = &copied
			m.usageCachedBin = bin
			m.usageCachedHome = homeDir
			m.usageCachedAt = time.Now()
		}
		if m.usageInFlight == call {
			m.usageInFlight = nil
		}
		call.report = rep
		close(call.done)
		m.usageMu.Unlock()
	}()

	select {
	case <-call.done:
		return cloneUsageReport(call.report)
	case <-ctx.Done():
		return UsageReport{Available: false, Error: "查询额度超时"}
	}
}

func (m *Manager) fetchUsage(ctx context.Context, bin string) UsageReport {
	cmdCtx, cancel := context.WithTimeout(ctx, usageFetchTimeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, bin, "usage", "--json")
	cmd.Env = m.BuildEnv("NO_COLOR=1")
	out, err := cmd.Output()
	if err != nil {
		if cmdCtx.Err() != nil {
			return UsageReport{Available: false, Error: "查询额度超时，请检查网络或代理设置"}
		}
		return UsageReport{Available: false, Error: "暂无法获取额度信息（请确认 agy 已登录且网络正常）"}
	}

	groups, parseErr := parseUsageOutput(out)
	if parseErr != nil || len(groups) == 0 {
		msg := "暂未解析到可用额度数据"
		if parseErr != nil {
			msg = parseErr.Error()
		}
		return UsageReport{Available: false, Error: msg}
	}

	return UsageReport{
		Available: true,
		FetchedAt: time.Now().UTC().Format(time.RFC3339),
		Groups:    groups,
	}
}

type rawUsageEnvelope struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Command  struct {
		Name string `json:"name"`
		Data struct {
			Description string `json:"description"`
			Groups      []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Buckets     []struct {
					ID                string   `json:"id"`
					Name              string   `json:"name"`
					Description       string   `json:"description"`
					Window            string   `json:"window"`
					RemainingFraction *float64 `json:"remaining_fraction"`
					ResetTime         string   `json:"reset_time"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

func parseUsageOutput(raw []byte) ([]QuotaGroup, error) {
	cleaned := strings.TrimSpace(stripANSI(string(raw)))
	if cleaned == "" {
		return nil, fmt.Errorf("额度输出为空")
	}

	if groups, ok := parseUsageJSON([]byte(cleaned)); ok {
		return groups, nil
	}

	// Fallback if stdout is a JSON wrapper containing only tab-separated text response
	var env rawUsageEnvelope
	if err := json.Unmarshal([]byte(cleaned), &env); err == nil && strings.TrimSpace(env.Response) != "" {
		if groups := parseUsageText(env.Response); len(groups) > 0 {
			return groups, nil
		}
	}

	// Fallback for plain text `agy usage` output
	if groups := parseUsageText(cleaned); len(groups) > 0 {
		return groups, nil
	}

	return nil, fmt.Errorf("无法解析额度输出格式")
}

func parseUsageJSON(raw []byte) ([]QuotaGroup, bool) {
	var env rawUsageEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, false
	}
	if len(env.Command.Data.Groups) == 0 {
		return nil, false
	}

	groups := make([]QuotaGroup, 0, len(env.Command.Data.Groups))
	for _, rg := range env.Command.Data.Groups {
		buckets := make([]QuotaBucket, 0, len(rg.Buckets))
		for _, rb := range rg.Buckets {
			frac := 1.0
			if rb.RemainingFraction != nil {
				frac = *rb.RemainingFraction
			}
			if frac < 0 {
				frac = 0
			} else if frac > 1 {
				frac = 1
			}
			window := strings.TrimSpace(rb.Window)
			if window == "" {
				window = inferBucketWindow(rb.ID, rb.Name)
			}
			buckets = append(buckets, QuotaBucket{
				ID:                strings.TrimSpace(rb.ID),
				Name:              strings.TrimSpace(rb.Name),
				Window:            window,
				RemainingFraction: frac,
				RemainingPercent:  int(math.Round(frac * 100)),
				ResetTime:         strings.TrimSpace(rb.ResetTime),
			})
		}
		if len(buckets) == 0 {
			continue
		}
		groups = append(groups, QuotaGroup{
			Name:        strings.TrimSpace(rg.Name),
			Description: strings.TrimSpace(rg.Description),
			Models:      extractGroupModels(rg.Description),
			Buckets:     buckets,
		})
	}
	if len(groups) == 0 {
		return nil, false
	}
	return groups, true
}

func parseUsageText(text string) []QuotaGroup {
	var groups []QuotaGroup
	groupIdx := make(map[string]int)

	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.ReplaceAll(stripANSI(scanner.Text()), "\r", ""))
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		groupName := strings.TrimSpace(parts[0])
		bucketName := strings.TrimSpace(parts[1])
		pctStr := strings.TrimSuffix(strings.TrimSpace(parts[2]), "%")
		pctFloat, err := strconv.ParseFloat(pctStr, 64)
		if err != nil || groupName == "" || bucketName == "" {
			continue
		}
		if pctFloat < 0 {
			pctFloat = 0
		} else if pctFloat > 100 {
			pctFloat = 100
		}
		resetTime := ""
		if len(parts) >= 4 {
			resetTime = strings.TrimSpace(parts[3])
		}
		window := inferBucketWindow("", bucketName)
		bucket := QuotaBucket{
			ID:                strings.ToLower(strings.ReplaceAll(groupName+"-"+window, " ", "-")),
			Name:              bucketName,
			Window:            window,
			RemainingFraction: pctFloat / 100.0,
			RemainingPercent:  int(math.Round(pctFloat)),
			ResetTime:         resetTime,
		}

		idx, exists := groupIdx[groupName]
		if !exists {
			idx = len(groups)
			groupIdx[groupName] = idx
			groups = append(groups, QuotaGroup{Name: groupName})
		}
		groups[idx].Buckets = append(groups[idx].Buckets, bucket)
	}
	return groups
}

func extractGroupModels(desc string) []string {
	trimmed := strings.TrimSpace(desc)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	marker := "models within this group:"
	rawList := ""
	if idx := strings.Index(lower, marker); idx >= 0 {
		rawList = trimmed[idx+len(marker):]
	} else if idx := strings.LastIndex(trimmed, ":"); idx >= 0 {
		rawList = trimmed[idx+1:]
	} else {
		return nil
	}
	parts := strings.Split(rawList, ",")
	models := make([]string, 0, len(parts))
	for _, p := range parts {
		item := strings.TrimSpace(strings.TrimRight(p, "."))
		if item != "" {
			models = append(models, item)
		}
	}
	if len(models) == 0 {
		return nil
	}
	return models
}

func inferBucketWindow(id, name string) string {
	combined := strings.ToLower(id + " " + name)
	if strings.Contains(combined, "5h") || strings.Contains(combined, "five hour") || strings.Contains(combined, "5 hour") {
		return "5h"
	}
	if strings.Contains(combined, "week") {
		return "weekly"
	}
	return ""
}

func cloneUsageReport(in UsageReport) UsageReport {
	out := in
	if len(in.Groups) > 0 {
		out.Groups = make([]QuotaGroup, len(in.Groups))
		for i, g := range in.Groups {
			cg := g
			if len(g.Models) > 0 {
				cg.Models = append([]string(nil), g.Models...)
			}
			if len(g.Buckets) > 0 {
				cg.Buckets = append([]QuotaBucket(nil), g.Buckets...)
			}
			out.Groups[i] = cg
		}
	}
	return out
}

// NormalizeEffort validates and normalizes user-supplied reasoning effort strings.
func NormalizeEffort(raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "default", "clear", "reset":
		return "", true
	case "low", "medium", "high", "xhigh", "max":
		return v, true
	default:
		return "", false
	}
}

// FormatUsageText formats a UsageReport into concise Chinese text suitable for bot channels.
func FormatUsageText(rep UsageReport) string {
	if !rep.Available || len(rep.Groups) == 0 {
		if strings.TrimSpace(rep.Error) != "" {
			return "暂时无法查询模型额度：" + strings.TrimSpace(rep.Error)
		}
		return "暂时无法查询模型额度，请确认 agy 已登录且网络正常。"
	}
	var sb strings.Builder
	sb.WriteString("模型配额剩余情况：")
	for _, grp := range rep.Groups {
		sb.WriteString("\n\n【")
		sb.WriteString(grp.Name)
		sb.WriteString("】")
		for _, b := range grp.Buckets {
			label := b.Name
			switch b.Window {
			case "5h":
				label = "5小时"
			case "weekly":
				label = "本周"
			default:
				if strings.TrimSpace(label) == "" {
					label = "额度"
				}
			}
			sb.WriteString(fmt.Sprintf("\n- %s剩余 %d%%", label, b.RemainingPercent))
			if reset := formatUsageResetCN(b.ResetTime); reset != "" {
				sb.WriteString("（")
				sb.WriteString(reset)
				sb.WriteString("）")
			}
		}
	}
	return sb.String()
}

func formatUsageResetCN(iso string) string {
	iso = strings.TrimSpace(iso)
	if iso == "" {
		return "满额可用"
	}
	ts, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	diff := time.Until(ts)
	if diff <= 0 {
		return "即将重置"
	}
	totalMins := int((diff + time.Minute - 1) / time.Minute)
	if totalMins < 60 {
		return fmt.Sprintf("%d分钟后重置", totalMins)
	}
	hours := totalMins / 60
	mins := totalMins % 60
	if hours < 24 {
		if mins > 0 {
			return fmt.Sprintf("%d小时%d分后重置", hours, mins)
		}
		return fmt.Sprintf("%d小时后重置", hours)
	}
	days := hours / 24
	remHours := hours % 24
	if remHours > 0 {
		return fmt.Sprintf("%d天%d小时后重置", days, remHours)
	}
	return fmt.Sprintf("%d天后重置", days)
}
