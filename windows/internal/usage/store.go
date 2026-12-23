package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const (
	DefaultSyncAddr  = "127.0.0.1:47321"
	PollInterval     = 5 * time.Minute
	MenuOpenInterval = 2 * time.Minute
)

var AlertThresholds = []float64{80, 95}

type AlertRecord struct {
	Reset float64 `json:"reset"`
	Level float64 `json:"level"`
}

type Config struct {
	DisplayMode DisplayMode            `json:"display_mode"`
	Enabled     map[Provider]bool      `json:"enabled"`
	Alerts      bool                   `json:"alerts"`
	AlertState  map[string]AlertRecord `json:"alert_state"`
}

func defaultConfig() Config {
	return Config{
		DisplayMode: DisplayUsed,
		Enabled: map[Provider]bool{
			ProviderClaude:      true,
			ProviderAntigravity: true,
			ProviderCodex:       true,
			ProviderGeminiWeb:   false,
		},
		Alerts:     true,
		AlertState: make(map[string]AlertRecord),
	}
}

type AlertWindow struct {
	Key         string
	TitlePrefix string
	Percent     float64
	ResetDate   *time.Time
}

type Snapshot struct {
	Config          Config                    `json:"config"`
	ClaudeUsage     *ClaudeUsageResponse      `json:"claude_usage"`
	ClaudeError     *FetchError               `json:"claude_error"`
	ClaudeUpdated   *time.Time                `json:"claude_updated"`
	ClaudeLocal     *LocalSummary             `json:"claude_local"`
	AgUsage         *AntigravityUsageResponse `json:"ag_usage"`
	AgError         *FetchError               `json:"ag_error"`
	AgUpdated       *time.Time                `json:"ag_updated"`
	AgLocal         *LocalSummary             `json:"ag_local"`
	CodexUsage      *CodexUsageResponse       `json:"codex_usage"`
	CodexError      *FetchError               `json:"codex_error"`
	CodexUpdated    *time.Time                `json:"codex_updated"`
	CodexLocal      *LocalSummary             `json:"codex_local"`
	GeminiSummary   *LocalSummary             `json:"gemini_summary"`
	GeminiUpdated   *time.Time                `json:"gemini_updated"`
	TotalToday      float64                   `json:"total_today_cost"`
	WeekHasUnpriced bool                      `json:"week_has_unpriced"`
	TotalWeek       float64                   `json:"total_week_cost"`
	Fetching        bool                      `json:"fetching"`
	Platform        string                    `json:"platform"`
	SyncAddr        string                    `json:"sync_addr"`
}

type Store struct {
	mu sync.RWMutex

	configPath string
	config     Config
	client     *http.Client

	// Claude
	claudeUsage   *ClaudeUsageResponse
	claudeError   *FetchError
	claudeUpdated *time.Time
	claudeFetch   bool
	claudeBackoff time.Time
	claudeCred    *ClaudeCredential

	// Antigravity
	agUsage   *AntigravityUsageResponse
	agError   *FetchError
	agUpdated *time.Time
	agFetch   bool

	// Codex
	codexUsage   *CodexUsageResponse
	codexError   *FetchError
	codexUpdated *time.Time
	codexFetch   bool
	codexBackoff time.Time
	codexCred    *CodexCredential

	// Local stats
	claudeStats *ClaudeLocalStats
	agStats     *AntigravityLocalStats
	codexStats  *CodexLocalStats
	geminiStore *GeminiWebStore

	claudeLocal   *LocalSummary
	agLocal       *LocalSummary
	codexLocal    *LocalSummary
	geminiSummary *LocalSummary
	geminiUpdated *time.Time
	lastLocalScan time.Time
	scanning      bool

	// Callbacks
	OnChange func()
	OnNotify func(title, body string)

	httpServer *http.Server
	syncAddr   string
}

func configFilePath() string {
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "Gauge", "config.json")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gauge", "config.json")
}

func GeminiWebJSONLPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gauge", "gemini-web.jsonl")
}

func NewStore() *Store {
	home, _ := os.UserHomeDir()
	s := &Store{
		configPath: configFilePath(),
		config:     defaultConfig(),
		client:     &http.Client{Timeout: 15 * time.Second},
		claudeStats: NewClaudeLocalStats(
			filepath.Join(home, ".claude", "projects"),
		),
		agStats: NewAntigravityLocalStats([]string{
			filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
			filepath.Join(home, ".gemini", "antigravity", "brain"),
		}),
		codexStats: NewCodexLocalStats([]string{
			filepath.Join(home, ".codex", "sessions"),
			filepath.Join(home, ".codex", "archived_sessions"),
		}),
		geminiStore: NewGeminiWebStore(GeminiWebJSONLPath()),
		syncAddr:    DefaultSyncAddr,
	}
	s.loadConfig()
	sum := s.geminiStore.Summary(time.Now())
	s.geminiSummary = &sum
	return s
}

func (s *Store) loadConfig() {
	data, err := os.ReadFile(s.configPath)
	if err != nil {
		return
	}
	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		return
	}
	if loaded.DisplayMode != "" {
		s.config.DisplayMode = loaded.DisplayMode
	}
	if loaded.Enabled != nil {
		for _, p := range AllProviders {
			if v, ok := loaded.Enabled[p]; ok {
				s.config.Enabled[p] = v
			}
		}
	}
	s.config.Alerts = loaded.Alerts
	if loaded.AlertState != nil {
		s.config.AlertState = loaded.AlertState
	}
}

func (s *Store) saveConfigLocked() {
	_ = os.MkdirAll(filepath.Dir(s.configPath), 0o700)
	b, err := json.MarshalIndent(s.config, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.configPath, b, 0o600)
}

func (s *Store) notifyChange() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cfgCopy := Config{
		DisplayMode: s.config.DisplayMode,
		Enabled:     make(map[Provider]bool, len(s.config.Enabled)),
		Alerts:      s.config.Alerts,
	}
	for k, v := range s.config.Enabled {
		cfgCopy.Enabled[k] = v
	}

	var totalToday, totalWeek float64
	var weekHasUnpriced bool
	if s.config.Enabled[ProviderClaude] && s.claudeLocal != nil {
		totalToday += s.claudeLocal.Today.Cost
		totalWeek += s.claudeLocal.Week.Cost
		weekHasUnpriced = weekHasUnpriced || s.claudeLocal.Week.HasUnpriced
	}
	if s.config.Enabled[ProviderAntigravity] && s.agLocal != nil {
		totalToday += s.agLocal.Today.Cost
		totalWeek += s.agLocal.Week.Cost
		weekHasUnpriced = weekHasUnpriced || s.agLocal.Week.HasUnpriced
	}
	if s.config.Enabled[ProviderCodex] && s.codexLocal != nil {
		totalToday += s.codexLocal.Today.Cost
		totalWeek += s.codexLocal.Week.Cost
		weekHasUnpriced = weekHasUnpriced || s.codexLocal.Week.HasUnpriced
	}
	if s.config.Enabled[ProviderGeminiWeb] && s.geminiSummary != nil {
		totalToday += s.geminiSummary.Today.Cost
		totalWeek += s.geminiSummary.Week.Cost
		weekHasUnpriced = weekHasUnpriced || s.geminiSummary.Week.HasUnpriced
	}

	return Snapshot{
		Config:          cfgCopy,
		ClaudeUsage:     s.claudeUsage,
		ClaudeError:     s.claudeError,
		ClaudeUpdated:   s.claudeUpdated,
		ClaudeLocal:     s.claudeLocal,
		AgUsage:         s.agUsage,
		AgError:         s.agError,
		AgUpdated:       s.agUpdated,
		AgLocal:         s.agLocal,
		CodexUsage:      s.codexUsage,
		CodexError:      s.codexError,
		CodexUpdated:    s.codexUpdated,
		CodexLocal:      s.codexLocal,
		GeminiSummary:   s.geminiSummary,
		GeminiUpdated:   s.geminiUpdated,
		TotalToday:      totalToday,
		TotalWeek:       totalWeek,
		WeekHasUnpriced: weekHasUnpriced,
		Fetching:        s.claudeFetch || s.agFetch || s.codexFetch,
		Platform:        runtime.GOOS,
		SyncAddr:        s.syncAddr,
	}
}

func (s *Store) EnabledProviders() []Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Provider
	for _, p := range AllProviders {
		if s.config.Enabled[p] {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return []Provider{ProviderClaude}
	}
	return out
}

func (s *Store) SetDisplayMode(mode DisplayMode) {
	s.mu.Lock()
	s.config.DisplayMode = mode
	s.saveConfigLocked()
	s.mu.Unlock()
	s.notifyChange()
}

func (s *Store) SetAlerts(enabled bool) {
	s.mu.Lock()
	s.config.Alerts = enabled
	s.saveConfigLocked()
	s.mu.Unlock()
	if enabled {
		s.CheckAlerts()
	}
	s.notifyChange()
}

func (s *Store) ToggleProvider(p Provider) {
	s.mu.Lock()
	cur := s.config.Enabled[p]
	if cur {
		enabledCount := 0
		for _, pr := range AllProviders {
			if s.config.Enabled[pr] {
				enabledCount++
			}
		}
		if enabledCount <= 1 {
			s.mu.Unlock()
			return
		}
	}
	s.config.Enabled[p] = !cur
	s.saveConfigLocked()
	enabledNow := s.config.Enabled[p]
	s.mu.Unlock()

	if enabledNow {
		switch p {
		case ProviderClaude:
			go s.RefreshClaude(0)
		case ProviderAntigravity:
			go s.RefreshAntigravity(0)
		case ProviderCodex:
			go s.RefreshCodex(0)
		}
		go s.ScanLocal(0)
	}
	s.notifyChange()
}

func (s *Store) RefreshAll(minInterval time.Duration) {
	s.mu.RLock()
	enClaude := s.config.Enabled[ProviderClaude]
	enAg := s.config.Enabled[ProviderAntigravity]
	enCodex := s.config.Enabled[ProviderCodex]
	s.mu.RUnlock()

	if enClaude {
		go s.RefreshClaude(minInterval)
	}
	if enAg {
		go s.RefreshAntigravity(minInterval)
	}
	if enCodex {
		go s.RefreshCodex(minInterval)
	}
}

func (s *Store) ManualRefresh() {
	s.RefreshAll(0)
	go s.ScanLocal(0)
}

func (s *Store) RefreshClaude(minInterval time.Duration) {
	s.mu.Lock()
	if s.claudeFetch || time.Now().Before(s.claudeBackoff) {
		s.mu.Unlock()
		return
	}
	if s.claudeUpdated != nil && time.Since(*s.claudeUpdated) < minInterval {
		s.mu.Unlock()
		return
	}
	s.claudeFetch = true
	fromCache := true
	if s.claudeCred != nil && s.claudeCred.ExpiresAt != nil && time.Now().After(*s.claudeCred.ExpiresAt) {
		s.claudeCred = nil
	}
	if s.claudeCred == nil {
		s.claudeCred = ReadClaudeCredential()
		fromCache = false
	}
	cred := s.claudeCred
	s.mu.Unlock()

	if cred == nil {
		s.mu.Lock()
		s.claudeFetch = false
		s.claudeError = &FetchError{Kind: "no_credentials", Message: "未找到 Claude Code 登录凭证"}
		s.mu.Unlock()
		s.notifyChange()
		return
	}

	res, fetchErr, status := FetchClaudeUsage(context.Background(), s.client, cred.Token)
	if status == http.StatusUnauthorized && fromCache {
		s.mu.Lock()
		s.claudeFetch = false
		s.claudeCred = nil
		s.mu.Unlock()
		s.RefreshClaude(0)
		return
	}

	s.mu.Lock()
	s.claudeFetch = false
	if fetchErr != nil {
		s.claudeError = fetchErr
		if fetchErr.Kind == "rate_limited" {
			s.claudeBackoff = fetchErr.Until
		}
	} else {
		now := time.Now()
		s.claudeUsage = res
		s.claudeError = nil
		s.claudeUpdated = &now
		s.claudeBackoff = time.Time{}
	}
	s.mu.Unlock()

	if fetchErr == nil {
		s.CheckAlerts()
	}
	s.notifyChange()
}

func (s *Store) RefreshAntigravity(minInterval time.Duration) {
	s.mu.Lock()
	if s.agFetch {
		s.mu.Unlock()
		return
	}
	if s.agUpdated != nil && time.Since(*s.agUpdated) < minInterval {
		s.mu.Unlock()
		return
	}
	s.agFetch = true
	s.mu.Unlock()

	res, fetchErr := RunAgyUsage(context.Background())

	s.mu.Lock()
	s.agFetch = false
	if fetchErr != nil {
		s.agError = fetchErr
	} else {
		now := time.Now()
		s.agUsage = res
		s.agError = nil
		s.agUpdated = &now
	}
	s.mu.Unlock()

	if fetchErr == nil {
		s.CheckAlerts()
	}
	s.notifyChange()
}

func (s *Store) RefreshCodex(minInterval time.Duration) {
	s.mu.Lock()
	if s.codexFetch || time.Now().Before(s.codexBackoff) {
		s.mu.Unlock()
		return
	}
	if s.codexUpdated != nil && time.Since(*s.codexUpdated) < minInterval {
		s.mu.Unlock()
		return
	}
	s.codexFetch = true
	fromCache := true
	if s.codexCred == nil {
		s.codexCred = ReadCodexCredential()
		fromCache = false
	}
	cred := s.codexCred
	s.mu.Unlock()

	if cred == nil {
		s.mu.Lock()
		s.codexFetch = false
		s.codexError = &FetchError{Kind: "no_credentials", Message: "未找到 Codex 登录凭证"}
		s.mu.Unlock()
		s.notifyChange()
		return
	}

	res, fetchErr, status := FetchCodexUsage(context.Background(), s.client, cred)
	if status == http.StatusUnauthorized && fromCache {
		s.mu.Lock()
		s.codexFetch = false
		s.codexCred = nil
		s.mu.Unlock()
		s.RefreshCodex(0)
		return
	}

	s.mu.Lock()
	s.codexFetch = false
	if fetchErr != nil {
		s.codexError = fetchErr
		if fetchErr.Kind == "rate_limited" {
			s.codexBackoff = fetchErr.Until
		}
	} else {
		now := time.Now()
		s.codexUsage = res
		s.codexError = nil
		s.codexUpdated = &now
		s.codexBackoff = time.Time{}
	}
	s.mu.Unlock()

	if fetchErr == nil {
		s.CheckAlerts()
	}
	s.notifyChange()
}

func (s *Store) ScanLocal(minInterval time.Duration) {
	s.mu.Lock()
	if s.scanning || time.Since(s.lastLocalScan) < minInterval {
		s.mu.Unlock()
		return
	}
	s.scanning = true
	enClaude := s.config.Enabled[ProviderClaude]
	enAg := s.config.Enabled[ProviderAntigravity]
	enCodex := s.config.Enabled[ProviderCodex]
	enGemini := s.config.Enabled[ProviderGeminiWeb]
	s.mu.Unlock()

	now := time.Now()
	var cs, ags, cxs, gms *LocalSummary
	if enClaude {
		v := s.claudeStats.Scan(now)
		cs = &v
	}
	if enAg {
		v := s.agStats.Scan(now)
		ags = &v
	}
	if enCodex {
		v := s.codexStats.Scan(now)
		cxs = &v
	}
	if enGemini {
		v := s.geminiStore.Summary(now)
		gms = &v
	}

	s.mu.Lock()
	s.scanning = false
	s.lastLocalScan = time.Now()
	if cs != nil {
		s.claudeLocal = cs
	}
	if ags != nil {
		s.agLocal = ags
	}
	if cxs != nil {
		s.codexLocal = cxs
	}
	if gms != nil {
		s.geminiSummary = gms
	}
	s.mu.Unlock()
	s.notifyChange()
}

// --- Alerts ---

func (s *Store) collectAlertWindowsLocked() []AlertWindow {
	var out []AlertWindow
	if s.config.Enabled[ProviderClaude] && s.claudeUsage != nil {
		if fh := s.claudeUsage.FiveHour; fh != nil {
			pct := 0.0
			if fh.Utilization != nil {
				pct = *fh.Utilization
			}
			out = append(out, AlertWindow{
				Key:         "5h",
				TitlePrefix: "Claude 5 小时窗口",
				Percent:     pct,
				ResetDate:   ParseISO8601(fh.ResetsAt),
			})
		}
		var weeklyLimits []ClaudeLimit
		for _, l := range s.claudeUsage.Limits {
			if l.Group == "weekly" {
				weeklyLimits = append(weeklyLimits, l)
			}
		}
		if len(weeklyLimits) == 0 && s.claudeUsage.SevenDay != nil {
			pct := 0.0
			if s.claudeUsage.SevenDay.Utilization != nil {
				pct = *s.claudeUsage.SevenDay.Utilization
			}
			out = append(out, AlertWindow{
				Key:         "weekly",
				TitlePrefix: "Claude 每周额度",
				Percent:     pct,
				ResetDate:   ParseISO8601(s.claudeUsage.SevenDay.ResetsAt),
			})
		}
		for _, l := range weeklyLimits {
			model := "全部模型"
			keySuffix := "all"
			if l.Scope != nil && l.Scope.Model != nil && l.Scope.Model.DisplayName != "" {
				model = l.Scope.Model.DisplayName
				keySuffix = model
			}
			pct := 0.0
			if l.Percent != nil {
				pct = *l.Percent
			}
			out = append(out, AlertWindow{
				Key:         "weekly-" + keySuffix,
				TitlePrefix: fmt.Sprintf("Claude 每周额度(%s)", model),
				Percent:     pct,
				ResetDate:   ParseISO8601(l.ResetsAt),
			})
		}
	}
	if s.config.Enabled[ProviderAntigravity] && s.agUsage != nil {
		for _, g := range s.agUsage.Groups() {
			for _, b := range g.Buckets {
				key := b.ID
				if key == "" {
					key = fmt.Sprintf("%s-%s", g.Name, b.Window)
				}
				out = append(out, AlertWindow{
					Key:         "ag-" + key,
					TitlePrefix: fmt.Sprintf("Antigravity %s %s", g.Name, b.WindowLabel()),
					Percent:     b.UsedPercent(),
					ResetDate:   ParseISO8601(b.ResetTime),
				})
			}
		}
	}
	if s.config.Enabled[ProviderCodex] && s.codexUsage != nil && s.codexUsage.RateLimit != nil {
		if w := s.codexUsage.RateLimit.PrimaryWindow; w != nil {
			pct := 0.0
			if w.UsedPercent != nil {
				pct = *w.UsedPercent
			}
			out = append(out, AlertWindow{
				Key:         "codex-primary",
				TitlePrefix: "Codex " + w.WindowLabel(),
				Percent:     pct,
				ResetDate:   w.ResetDate(),
			})
		}
		if w := s.codexUsage.RateLimit.SecondaryWindow; w != nil {
			pct := 0.0
			if w.UsedPercent != nil {
				pct = *w.UsedPercent
			}
			out = append(out, AlertWindow{
				Key:         "codex-secondary",
				TitlePrefix: "Codex " + w.WindowLabel(),
				Percent:     pct,
				ResetDate:   w.ResetDate(),
			})
		}
	}
	return out
}

func (s *Store) CheckAlerts() {
	s.mu.Lock()
	if !s.config.Alerts {
		s.mu.Unlock()
		return
	}
	windows := s.collectAlertWindowsLocked()
	if len(windows) == 0 {
		s.mu.Unlock()
		return
	}
	if s.config.AlertState == nil {
		s.config.AlertState = make(map[string]AlertRecord)
	}
	type notif struct{ title, body string }
	var toSend []notif

	for _, w := range windows {
		reset := 0.0
		if w.ResetDate != nil {
			reset = float64(w.ResetDate.Unix())
		}
		st, ok := s.config.AlertState[w.Key]
		if !ok {
			st = AlertRecord{Reset: reset, Level: 0}
		}
		if reset > 0 && math.Abs(st.Reset-reset) > 600 {
			if st.Level > 0 {
				toSend = append(toSend, notif{
					title: w.TitlePrefix + "已重置",
					body:  fmt.Sprintf("当前已用 %d%%", int(math.Round(w.Percent))),
				})
			}
			st = AlertRecord{Reset: reset, Level: 0}
		}
		var highest float64
		for _, t := range AlertThresholds {
			if w.Percent >= t {
				highest = t
			}
		}
		if highest > st.Level {
			toSend = append(toSend, notif{
				title: fmt.Sprintf("%s已用 %d%%", w.TitlePrefix, int(math.Round(w.Percent))),
				body:  ResetDescription(w.ResetDate),
			})
			st.Level = highest
		}
		s.config.AlertState[w.Key] = st
	}
	s.saveConfigLocked()
	notifyFn := s.OnNotify
	s.mu.Unlock()

	if notifyFn != nil {
		for _, n := range toSend {
			notifyFn(n.title, n.body)
		}
	}
}

// MaxSeverityPercent returns the highest utilization percentage across enabled providers
// so the tray icon can color itself green / orange (>=70%) / red (>=90%).
func (s *Store) MaxSeverityPercent() float64 {
	snap := s.Snapshot()
	maxPct := 0.0
	if snap.Config.Enabled[ProviderClaude] && snap.ClaudeUsage != nil {
		if snap.ClaudeUsage.FiveHour != nil && snap.ClaudeUsage.FiveHour.Utilization != nil {
			if *snap.ClaudeUsage.FiveHour.Utilization > maxPct {
				maxPct = *snap.ClaudeUsage.FiveHour.Utilization
			}
		}
		if w := snap.ClaudeUsage.MaxWeeklyPercent(); w != nil && *w >= 75 && *w > maxPct {
			maxPct = *w
		}
	}
	if snap.Config.Enabled[ProviderAntigravity] && snap.AgUsage != nil {
		if b := snap.AgUsage.MaxFiveHourBucket(); b != nil && b.UsedPercent() > maxPct {
			maxPct = b.UsedPercent()
		}
		if w := snap.AgUsage.MaxWeeklyPercent(); w != nil && *w >= 75 && *w > maxPct {
			maxPct = *w
		}
	}
	if snap.Config.Enabled[ProviderCodex] && snap.CodexUsage != nil {
		if w := snap.CodexUsage.StatusWindow(); w != nil && w.UsedPercent != nil && *w.UsedPercent > maxPct {
			maxPct = *w.UsedPercent
		}
		if w := snap.CodexUsage.WeeklyWarningPercent(); w != nil && *w >= 75 && *w > maxPct {
			maxPct = *w
		}
	}
	return maxPct
}

// --- Local HTTP Server (Gemini Web Sync + Web Dashboard) ---

func (s *Store) StartHTTPServer(addr string) error {
	if addr == "" {
		addr = DefaultSyncAddr
	}
	s.syncAddr = addr

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleDashboard)
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/refresh", s.handleRefresh)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/gemini-web/sync", s.handleGeminiSync)
	mux.HandleFunc("/api/gemini-web/summary", s.handleGeminiSummary)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.httpServer = &http.Server{
		Handler:           withCORS(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = s.httpServer.Serve(ln)
	}()
	return nil
}

func (s *Store) StopHTTPServer() {
	if s.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.httpServer.Shutdown(ctx)
	}
}

func isAllowedHost(host string) bool {
	if host == "" {
		return true
	}
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func isAllowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	for _, prefix := range []string{
		"chrome-extension://",
		"moz-extension://",
		"edge-extension://",
		"http://127.0.0.1:",
		"http://localhost:",
	} {
		if len(origin) >= len(prefix) && origin[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !isAllowedOrigin(origin) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Store) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"app":      "Gauge",
		"platform": runtime.GOOS,
		"version":  "1.1.0",
	})
}

func (s *Store) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Snapshot())
}

func (s *Store) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	s.ManualRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Store) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		DisplayMode    *DisplayMode `json:"display_mode"`
		Alerts         *bool        `json:"alerts"`
		ToggleProvider *Provider    `json:"toggle_provider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if req.DisplayMode != nil {
		s.SetDisplayMode(*req.DisplayMode)
	}
	if req.Alerts != nil {
		s.SetAlerts(*req.Alerts)
	}
	if req.ToggleProvider != nil {
		s.ToggleProvider(*req.ToggleProvider)
	}
	writeJSON(w, http.StatusOK, s.Snapshot())
}

func (s *Store) handleGeminiSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&raw); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	var events []GeminiWebEvent
	var wrapper struct {
		Events []GeminiWebEvent `json:"events"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && len(wrapper.Events) > 0 {
		events = wrapper.Events
	} else {
		_ = json.Unmarshal(raw, &events)
	}

	added, err := s.geminiStore.Ingest(events)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	now := time.Now()
	sum := s.geminiStore.Summary(now)
	s.mu.Lock()
	s.geminiSummary = &sum
	s.geminiUpdated = &now
	s.mu.Unlock()
	s.notifyChange()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"added":   added,
		"summary": sum,
	})
}

func (s *Store) handleGeminiSummary(w http.ResponseWriter, r *http.Request) {
	sum := s.geminiStore.Summary(time.Now())
	writeJSON(w, http.StatusOK, sum)
}
