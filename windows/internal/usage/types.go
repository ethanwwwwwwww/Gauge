package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Provider identifies a tracked AI service.
type Provider string

const (
	ProviderClaude      Provider = "claude"
	ProviderAntigravity Provider = "antigravity"
	ProviderCodex       Provider = "codex"
	ProviderGeminiWeb   Provider = "gemini_web"
)

var AllProviders = []Provider{
	ProviderClaude,
	ProviderAntigravity,
	ProviderCodex,
	ProviderGeminiWeb,
}

func (p Provider) Symbol() string {
	switch p {
	case ProviderClaude:
		return "✳"
	case ProviderAntigravity:
		return "✦"
	case ProviderCodex:
		return "◎"
	case ProviderGeminiWeb:
		return "✧"
	default:
		return "•"
	}
}

func (p Provider) Name() string {
	switch p {
	case ProviderClaude:
		return "Claude Code"
	case ProviderAntigravity:
		return "Antigravity"
	case ProviderCodex:
		return "Codex"
	case ProviderGeminiWeb:
		return "Gemini 网页版"
	default:
		return string(p)
	}
}

func (p Provider) ShortName() string {
	switch p {
	case ProviderClaude:
		return "Claude"
	case ProviderAntigravity:
		return "Antigravity"
	case ProviderCodex:
		return "Codex"
	case ProviderGeminiWeb:
		return "Gemini"
	default:
		return string(p)
	}
}

type DisplayMode string

const (
	DisplayUsed      DisplayMode = "used"
	DisplayRemaining DisplayMode = "remaining"
	DisplayCountdown DisplayMode = "countdown"
	DisplayBar       DisplayMode = "bar"
)

var AllDisplayModes = []DisplayMode{
	DisplayUsed,
	DisplayRemaining,
	DisplayCountdown,
	DisplayBar,
}

func (m DisplayMode) Label() string {
	switch m {
	case DisplayUsed:
		return "已用 %"
	case DisplayRemaining:
		return "剩余 %"
	case DisplayCountdown:
		return "倒计时"
	case DisplayBar:
		return "进度条"
	default:
		return string(m)
	}
}

// FetchError describes a provider fetch failure.
type FetchError struct {
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
	Until   time.Time `json:"until,omitempty"`
}

func (e *FetchError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// --- Claude API model ---

type ClaudeWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

type ClaudeScopeModel struct {
	DisplayName string `json:"display_name"`
}

type ClaudeScope struct {
	Model *ClaudeScopeModel `json:"model"`
}

type ClaudeLimit struct {
	Kind     string       `json:"kind"`
	Group    string       `json:"group"`
	Percent  *float64     `json:"percent"`
	Severity string       `json:"severity"`
	ResetsAt string       `json:"resets_at"`
	Scope    *ClaudeScope `json:"scope"`
}

type ClaudeMoney struct {
	AmountMinor *int `json:"amount_minor"`
	Exponent    *int `json:"exponent"`
}

type ClaudeSpend struct {
	Used    *ClaudeMoney `json:"used"`
	Limit   *ClaudeMoney `json:"limit"`
	Enabled *bool        `json:"enabled"`
}

type ClaudeUsageResponse struct {
	FiveHour *ClaudeWindow `json:"five_hour"`
	SevenDay *ClaudeWindow `json:"seven_day"`
	Limits   []ClaudeLimit `json:"limits"`
	Spend    *ClaudeSpend  `json:"spend"`
}

func (u *ClaudeUsageResponse) MaxWeeklyPercent() *float64 {
	if u == nil {
		return nil
	}
	var maxVal float64
	found := false
	for _, l := range u.Limits {
		if l.Group == "weekly" && l.Percent != nil {
			if !found || *l.Percent > maxVal {
				maxVal = *l.Percent
				found = true
			}
		}
	}
	if found {
		return &maxVal
	}
	if u.SevenDay != nil && u.SevenDay.Utilization != nil {
		v := *u.SevenDay.Utilization
		return &v
	}
	return nil
}

// --- Antigravity CLI model (`agy usage --json`) ---

type AgBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

func (b AgBucket) UsedPercent() float64 {
	rem := 1.0
	if b.RemainingFraction != nil {
		rem = *b.RemainingFraction
	}
	if rem < 0 {
		rem = 0
	}
	if rem > 1 {
		rem = 1
	}
	return (1.0 - rem) * 100.0
}

func (b AgBucket) WindowLabel() string {
	switch b.Window {
	case "5h":
		return "5 小时"
	case "weekly":
		return "每周"
	default:
		if b.Name != "" {
			return b.Name
		}
		if b.Window != "" {
			return b.Window
		}
		return "限额"
	}
}

type AgGroup struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Buckets     []AgBucket `json:"buckets"`
}

type AgCommandData struct {
	Description string    `json:"description"`
	Groups      []AgGroup `json:"groups"`
}

type AgCommand struct {
	Name string         `json:"name"`
	Data *AgCommandData `json:"data"`
}

type AntigravityUsageResponse struct {
	Status  string     `json:"status"`
	Command *AgCommand `json:"command"`
}

func (r *AntigravityUsageResponse) Groups() []AgGroup {
	if r == nil || r.Command == nil || r.Command.Data == nil {
		return nil
	}
	return r.Command.Data.Groups
}

func (r *AntigravityUsageResponse) MaxFiveHourBucket() *AgBucket {
	var best *AgBucket
	for _, g := range r.Groups() {
		for _, b := range g.Buckets {
			if b.Window == "5h" {
				bc := b
				if best == nil || bc.UsedPercent() > best.UsedPercent() {
					best = &bc
				}
			}
		}
	}
	return best
}

func (r *AntigravityUsageResponse) MaxWeeklyPercent() *float64 {
	var maxVal float64
	found := false
	for _, g := range r.Groups() {
		for _, b := range g.Buckets {
			if b.Window == "weekly" {
				p := b.UsedPercent()
				if !found || p > maxVal {
					maxVal = p
					found = true
				}
			}
		}
	}
	if !found {
		return nil
	}
	return &maxVal
}

// --- Codex API model ---

type CodexWindow struct {
	UsedPercent        *float64 `json:"used_percent"`
	LimitWindowSeconds *int     `json:"limit_window_seconds"`
	ResetAfterSeconds  *int     `json:"reset_after_seconds"`
	ResetAt            *float64 `json:"reset_at"`
}

func (w CodexWindow) ResetDate() *time.Time {
	if w.ResetAt != nil {
		sec := int64(*w.ResetAt)
		nsec := int64((*w.ResetAt - float64(sec)) * 1e9)
		t := time.Unix(sec, nsec)
		return &t
	}
	if w.ResetAfterSeconds != nil {
		t := time.Now().Add(time.Duration(*w.ResetAfterSeconds) * time.Second)
		return &t
	}
	return nil
}

func (w CodexWindow) IsWeeklyOrLonger() bool {
	if w.LimitWindowSeconds == nil {
		return false
	}
	return *w.LimitWindowSeconds >= 86400*5
}

func (w CodexWindow) WindowLabel() string {
	if w.LimitWindowSeconds == nil {
		return "限额窗口"
	}
	secs := *w.LimitWindowSeconds
	if secs == 604800 {
		return "每周额度"
	}
	if secs >= 86400 && secs%86400 == 0 {
		return fmt.Sprintf("%d 天窗口", secs/86400)
	}
	if secs >= 3600 && secs%3600 == 0 {
		return fmt.Sprintf("%d 小时窗口", secs/3600)
	}
	if secs >= 3600 {
		return fmt.Sprintf("%.1f 小时窗口", float64(secs)/3600.0)
	}
	m := secs / 60
	if m < 1 {
		m = 1
	}
	return fmt.Sprintf("%d 分钟窗口", m)
}

type CodexRateLimit struct {
	Allowed         *bool        `json:"allowed"`
	LimitReached    *bool        `json:"limit_reached"`
	PrimaryWindow   *CodexWindow `json:"primary_window"`
	SecondaryWindow *CodexWindow `json:"secondary_window"`
}

type CodexAdditionalRateLimit struct {
	LimitName string          `json:"limit_name"`
	RateLimit *CodexRateLimit `json:"rate_limit"`
}

type CodexCredits struct {
	HasCredits          *bool  `json:"has_credits"`
	Unlimited           *bool  `json:"unlimited"`
	OverageLimitReached *bool  `json:"overage_limit_reached"`
	Balance             string `json:"balance"`
}

func (c *CodexCredits) UnmarshalJSON(data []byte) error {
	var raw struct {
		HasCredits          *bool           `json:"has_credits"`
		Unlimited           *bool           `json:"unlimited"`
		OverageLimitReached *bool           `json:"overage_limit_reached"`
		Balance             json.RawMessage `json:"balance"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.HasCredits = raw.HasCredits
	c.Unlimited = raw.Unlimited
	c.OverageLimitReached = raw.OverageLimitReached
	if len(raw.Balance) > 0 {
		var s string
		if err := json.Unmarshal(raw.Balance, &s); err == nil {
			c.Balance = s
		} else {
			var f float64
			if err := json.Unmarshal(raw.Balance, &f); err == nil {
				c.Balance = fmt.Sprintf("%.2f", f)
			}
		}
	}
	return nil
}

type CodexUsageResponse struct {
	PlanType             string                     `json:"plan_type"`
	RateLimit            *CodexRateLimit            `json:"rate_limit"`
	CodeReviewRateLimit  *CodexRateLimit            `json:"code_review_rate_limit"`
	AdditionalRateLimits []CodexAdditionalRateLimit `json:"additional_rate_limits"`
	Credits              *CodexCredits              `json:"credits"`
}

func (u *CodexUsageResponse) FormattedPlan() string {
	if u == nil || u.PlanType == "" {
		return ""
	}
	cleaned := strings.ReplaceAll(strings.ReplaceAll(u.PlanType, "self_serve_", ""), "_", " ")
	parts := strings.Fields(cleaned)
	for i, w := range parts {
		if strings.ToLower(w) == "prolite" {
			parts[i] = "Pro Lite"
		} else if len(w) > 0 {
			parts[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(parts, " ")
}

func (u *CodexUsageResponse) StatusWindow() *CodexWindow {
	if u == nil || u.RateLimit == nil {
		return nil
	}
	for _, w := range []*CodexWindow{u.RateLimit.PrimaryWindow, u.RateLimit.SecondaryWindow} {
		if w != nil && !w.IsWeeklyOrLonger() {
			return w
		}
	}
	return u.RateLimit.PrimaryWindow
}

func (u *CodexUsageResponse) WeeklyWarningPercent() *float64 {
	if u == nil || u.RateLimit == nil {
		return nil
	}
	main := u.StatusWindow()
	if main == nil || main.IsWeeklyOrLonger() {
		return nil
	}
	var maxVal float64
	found := false
	for _, w := range []*CodexWindow{u.RateLimit.PrimaryWindow, u.RateLimit.SecondaryWindow} {
		if w != nil && w.IsWeeklyOrLonger() && w.UsedPercent != nil {
			if !found || *w.UsedPercent > maxVal {
				maxVal = *w.UsedPercent
				found = true
			}
		}
	}
	if !found {
		return nil
	}
	return &maxVal
}

// --- Gemini Web Event ---

type GeminiWebEvent struct {
	ID           string `json:"id"`
	Timestamp    string `json:"timestamp"`
	Model        string `json:"model"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	RateLimited  bool   `json:"rate_limited,omitempty"`
	Source       string `json:"source,omitempty"`
}

// --- Pricing & Local Stats ---

type UsageRecord struct {
	Date    time.Time
	Model   string
	Input   int
	Output  int
	Write5m int
	Write1h int
	Read    int
}

type TokenTotals struct {
	Input       int     `json:"input"`
	Output      int     `json:"output"`
	CacheWrite  int     `json:"cache_write"`
	CacheRead   int     `json:"cache_read"`
	Count       int     `json:"count"`
	Cost        float64 `json:"cost"`
	HasUnpriced bool    `json:"has_unpriced"`
}

func (t TokenTotals) Total() int {
	return t.Input + t.Output + t.CacheWrite + t.CacheRead
}

func (t *TokenTotals) Add(r UsageRecord) {
	t.Input += r.Input
	t.Output += r.Output
	t.CacheWrite += r.Write5m + r.Write1h
	t.CacheRead += r.Read
	t.Count++
	if c, ok := r.Cost(); ok {
		t.Cost += c
	} else {
		t.HasUnpriced = true
	}
}

type ModelStat struct {
	Model  string      `json:"model"`
	Totals TokenTotals `json:"totals"`
}

type LocalSummary struct {
	Today       TokenTotals `json:"today"`
	Week        TokenTotals `json:"week"`
	WeekByModel []ModelStat `json:"week_by_model"`
	RateLimited int         `json:"rate_limited,omitempty"`
}

func SummarizeRecords(records map[string]UsageRecord, now time.Time) LocalSummary {
	var summary LocalSummary
	byModel := make(map[string]*TokenTotals)
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, r := range records {
		summary.Week.Add(r)
		mt := byModel[r.Model]
		if mt == nil {
			mt = &TokenTotals{}
			byModel[r.Model] = mt
		}
		mt.Add(r)
		if !r.Date.Before(startOfToday) {
			summary.Today.Add(r)
		}
	}
	summary.WeekByModel = make([]ModelStat, 0, len(byModel))
	for m, t := range byModel {
		summary.WeekByModel = append(summary.WeekByModel, ModelStat{Model: m, Totals: *t})
	}
	sort.Slice(summary.WeekByModel, func(i, j int) bool {
		if summary.WeekByModel[i].Totals.Cost != summary.WeekByModel[j].Totals.Cost {
			return summary.WeekByModel[i].Totals.Cost > summary.WeekByModel[j].Totals.Cost
		}
		if summary.WeekByModel[i].Totals.Total() != summary.WeekByModel[j].Totals.Total() {
			return summary.WeekByModel[i].Totals.Total() > summary.WeekByModel[j].Totals.Total()
		}
		return summary.WeekByModel[i].Model < summary.WeekByModel[j].Model
	})
	return summary
}

// --- Formatting Helpers ---

func ParseISO8601(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05-07:00",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return nil
}

func ResetShortText(t *time.Time) string {
	if t == nil {
		return ""
	}
	remain := time.Until(*t)
	if remain <= 0 {
		return "即将重置"
	}
	secs := int(remain.Seconds())
	d := secs / 86400
	h := (secs % 86400) / 3600
	m := (secs % 3600) / 60
	if d > 0 {
		return fmt.Sprintf("剩 %d天%d小时", d, h)
	}
	if h > 0 {
		return fmt.Sprintf("剩 %d小时%d分", h, m)
	}
	return fmt.Sprintf("剩 %d分钟", m)
}

func ResetDescription(t *time.Time) string {
	if t == nil {
		return ""
	}
	remain := time.Until(*t)
	if remain <= 0 {
		return "即将重置"
	}
	local := t.Local()
	var abs string
	if remain > 22*time.Hour {
		weekdays := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
		abs = fmt.Sprintf("%s %02d:%02d", weekdays[local.Weekday()], local.Hour(), local.Minute())
	} else {
		abs = local.Format("15:04")
	}
	return fmt.Sprintf("%s 重置 · %s", abs, ResetShortText(t))
}

func FormatTokens(n int) string {
	d := float64(n)
	switch {
	case d >= 1e9:
		return fmt.Sprintf("%.2fB", d/1e9)
	case d >= 1e6:
		return fmt.Sprintf("%.1fM", d/1e6)
	case d >= 1e3:
		return fmt.Sprintf("%.0fK", d/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func FormatCost(c float64, hasUnpriced bool) string {
	var s string
	if c >= 100 {
		s = fmt.Sprintf("$%.1f", c)
	} else {
		s = fmt.Sprintf("$%.2f", c)
	}
	if hasUnpriced {
		s += "+"
	}
	return s
}

func ProgressBar(percent float64, width int) string {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	filled := int(math.Round(percent / 100.0 * float64(width)))
	if filled > width {
		filled = width
	}
	return strings.Repeat("▰", filled) + strings.Repeat("▱", width-filled)
}

func FormatStatusSegment(mode DisplayMode, symbol string, percent float64, resetDate *time.Time) string {
	pct := int(math.Round(percent))
	switch mode {
	case DisplayRemaining:
		return fmt.Sprintf("%s 余%d%%", symbol, 100-pct)
	case DisplayCountdown:
		if resetDate == nil {
			return fmt.Sprintf("%s %d%%", symbol, pct)
		}
		remain := int(time.Until(*resetDate).Seconds())
		if remain < 0 {
			remain = 0
		}
		if remain >= 86400 {
			return fmt.Sprintf("%s %d%% · %dd%dh", symbol, pct, remain/86400, (remain%86400)/3600)
		}
		return fmt.Sprintf("%s %d%% · %d:%02d", symbol, pct, remain/3600, (remain%3600)/60)
	case DisplayBar:
		return fmt.Sprintf("%s %s", symbol, ProgressBar(percent, 5))
	default:
		return fmt.Sprintf("%s %d%%", symbol, pct)
	}
}
