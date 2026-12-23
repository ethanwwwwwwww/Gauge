//go:build windows

package winui

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"gauge-win/internal/usage"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW        = user32.NewProc("RegisterClassExW")
	procCreateWindowExW         = user32.NewProc("CreateWindowExW")
	procDefWindowProcW          = user32.NewProc("DefWindowProcW")
	procDestroyWindow           = user32.NewProc("DestroyWindow")
	procGetMessageW             = user32.NewProc("GetMessageW")
	procTranslateMessage        = user32.NewProc("TranslateMessage")
	procDispatchMessageW        = user32.NewProc("DispatchMessageW")
	procPostQuitMessage         = user32.NewProc("PostQuitMessage")
	procPostMessageW            = user32.NewProc("PostMessageW")
	procCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	procDestroyMenu             = user32.NewProc("DestroyMenu")
	procAppendMenuW             = user32.NewProc("AppendMenuW")
	procTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	procSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	procGetCursorPos            = user32.NewProc("GetCursorPos")
	procRegisterWindowMessageW  = user32.NewProc("RegisterWindowMessageW")
	procGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW        = shell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW           = shell32.NewProc("ShellExecuteW")
)

const (
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmApp         = 0x8000
	wmTrayIcon    = wmApp + 1
	wmUpdateTray  = wmApp + 2
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfDisabled  = 0x00000002
	mfChecked   = 0x00000008
	mfPopup     = 0x00000010
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmReturnCmd   = 0x0100

	swShowNormal = 1
)

// Menu command IDs
const (
	cmdOpenDashboard = 1001
	cmdRefreshNow    = 1002
	cmdToggleAlerts  = 1003
	cmdToggleStartup = 1004
	cmdOpenClaudeWeb = 1005
	cmdOpenCodexWeb  = 1006
	cmdOpenGeminiWeb = 1007
	cmdQuit          = 1099

	cmdModeUsed      = 1101
	cmdModeRemaining = 1102
	cmdModeCountdown = 1103
	cmdModeBar       = 1104

	cmdProvClaude      = 1201
	cmdProvAntigravity = 1202
	cmdProvCodex       = 1203
	cmdProvGeminiWeb   = 1204
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	X, Y int32
}

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type TrayApp struct {
	store             *usage.Store
	hwnd              uintptr
	wmTaskbarCreated  uint32
	iconNormal        uintptr
	iconWarn          uintptr
	iconCrit          uintptr
	currentIcon       uintptr
	mu                sync.Mutex
	pendingTitle      string
	pendingBody       string
}

var activeTray *TrayApp

func NewTrayApp(store *usage.Store) *TrayApp {
	return &TrayApp{store: store}
}

func (t *TrayApp) Run() error {
	activeTray = t

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("GaugeTrayClass")
	winTitle, _ := syscall.UTF16PtrFromString("Gauge")
	tbMsg, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	rMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbMsg)))
	t.wmTaskbarCreated = uint32(rMsg)

	t.iconNormal = createStatusIcon(0x3B, 0x82, 0xF6) // Blue
	t.iconWarn = createStatusIcon(0xF5, 0x9E, 0x0B)   // Orange
	t.iconCrit = createStatusIcon(0xEF, 0x44, 0x44)   // Red
	t.currentIcon = t.iconNormal

	defer func() {
		destroyIcon(t.iconNormal)
		destroyIcon(t.iconWarn)
		destroyIcon(t.iconCrit)
	}()

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return err
	}
	t.hwnd = hwnd

	t.addTrayIcon()
	defer t.removeTrayIcon()

	t.store.OnChange = func() {
		t.RequestUpdate()
	}
	t.store.OnNotify = func(title, body string) {
		t.ShowBalloon(title, body)
	}

	// Start initial refresh & 30s background poll ticker
	t.store.RefreshAll(0)
	go t.store.ScanLocal(0)
	stopTicker := make(chan struct{})
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				t.store.RefreshAll(usage.PollInterval)
				go t.store.ScanLocal(usage.PollInterval)
				t.RequestUpdate()
			case <-stopTicker:
				return
			}
		}
	}()
	defer close(stopTicker)

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func (t *TrayApp) RequestUpdate() {
	if t.hwnd != 0 {
		procPostMessageW.Call(t.hwnd, wmUpdateTray, 0, 0)
	}
}

func (t *TrayApp) ShowBalloon(title, body string) {
	t.mu.Lock()
	t.pendingTitle = title
	t.pendingBody = body
	t.mu.Unlock()
	t.RequestUpdate()
}

func copyUTF16(dst []uint16, s string) {
	u := syscall.StringToUTF16(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

func (t *TrayApp) pickIcon() uintptr {
	pct := t.store.MaxSeverityPercent()
	if pct >= 90 {
		return t.iconCrit
	}
	if pct >= 70 {
		return t.iconWarn
	}
	return t.iconNormal
}

func (t *TrayApp) buildTooltip() string {
	snap := t.store.Snapshot()
	var lines []string
	for _, p := range t.store.EnabledProviders() {
		switch p {
		case usage.ProviderClaude:
			if snap.ClaudeUsage != nil {
				s := 0.0
				if snap.ClaudeUsage.FiveHour != nil && snap.ClaudeUsage.FiveHour.Utilization != nil {
					s = *snap.ClaudeUsage.FiveHour.Utilization
				}
				line := fmt.Sprintf("Claude: 5h %d%%", int(math.Round(s)))
				if w := snap.ClaudeUsage.MaxWeeklyPercent(); w != nil {
					line += fmt.Sprintf(" · 周 %d%%", int(math.Round(*w)))
				}
				lines = append(lines, line)
			} else if snap.ClaudeError != nil {
				lines = append(lines, "Claude: "+snap.ClaudeError.Message)
			} else {
				lines = append(lines, "Claude: 加载中…")
			}
		case usage.ProviderAntigravity:
			if snap.AgUsage != nil {
				s := 0.0
				if b := snap.AgUsage.MaxFiveHourBucket(); b != nil {
					s = b.UsedPercent()
				}
				line := fmt.Sprintf("Antigravity: 5h %d%%", int(math.Round(s)))
				if w := snap.AgUsage.MaxWeeklyPercent(); w != nil {
					line += fmt.Sprintf(" · 周 %d%%", int(math.Round(*w)))
				}
				lines = append(lines, line)
			} else if snap.AgError != nil {
				lines = append(lines, "Antigravity: "+snap.AgError.Message)
			} else {
				lines = append(lines, "Antigravity: 加载中…")
			}
		case usage.ProviderCodex:
			if snap.CodexUsage != nil {
				if w := snap.CodexUsage.StatusWindow(); w != nil && w.UsedPercent != nil {
					line := fmt.Sprintf("Codex: %d%%", int(math.Round(*w.UsedPercent)))
					if ww := snap.CodexUsage.WeeklyWarningPercent(); ww != nil {
						line += fmt.Sprintf(" · 周 %d%%", int(math.Round(*ww)))
					}
					lines = append(lines, line)
				}
			} else if snap.CodexError != nil {
				lines = append(lines, "Codex: "+snap.CodexError.Message)
			} else {
				lines = append(lines, "Codex: 加载中…")
			}
		case usage.ProviderGeminiWeb:
			if snap.GeminiSummary != nil && snap.GeminiSummary.Today.Count > 0 {
				lines = append(lines, fmt.Sprintf("Gemini 网页: 今日 %d 次 · %s",
					snap.GeminiSummary.Today.Count,
					usage.FormatTokens(snap.GeminiSummary.Today.Total())))
			} else {
				lines = append(lines, "Gemini 网页: 今日 0 次")
			}
		}
	}
	if len(lines) == 0 {
		return "Gauge"
	}
	tip := strings.Join(lines, "\n")
	if len([]rune(tip)) > 120 {
		runes := []rune(tip)
		tip = string(runes[:119]) + "…"
	}
	return tip
}

func (t *TrayApp) addTrayIcon() {
	nid := notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             t.hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayIcon,
		hIcon:            t.pickIcon(),
	}
	copyUTF16(nid.szTip[:], t.buildTooltip())
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (t *TrayApp) updateTrayIcon() {
	t.mu.Lock()
	title := t.pendingTitle
	body := t.pendingBody
	t.pendingTitle = ""
	t.pendingBody = ""
	t.mu.Unlock()

	nid := notifyIconDataW{
		cbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:   t.hwnd,
		uID:    1,
		uFlags: nifIcon | nifTip,
		hIcon:  t.pickIcon(),
	}
	copyUTF16(nid.szTip[:], t.buildTooltip())
	if title != "" {
		nid.uFlags |= nifInfo
		nid.dwInfoFlags = niifInfo
		copyUTF16(nid.szInfoTitle[:], title)
		copyUTF16(nid.szInfo[:], body)
	}
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (t *TrayApp) removeTrayIcon() {
	nid := notifyIconDataW{
		cbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:   t.hwnd,
		uID:    1,
	}
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func appendMenuItem(menu uintptr, flags uintptr, id uintptr, text string) {
	if flags == mfSeparator {
		procAppendMenuW.Call(menu, mfSeparator, 0, 0)
		return
	}
	p, _ := syscall.UTF16PtrFromString(text)
	procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(p)))
}

func (t *TrayApp) showContextMenu() {
	// Refresh if stale
	t.store.RefreshAll(usage.MenuOpenInterval)
	go t.store.ScanLocal(10 * time.Second)

	snap := t.store.Snapshot()
	menu, _, _ := procCreatePopupMenu.Call()
	defer procDestroyMenu.Call(menu)

	appendMenuItem(menu, mfString, cmdOpenDashboard, "打开详情面板 (浏览器)")
	appendMenuItem(menu, mfSeparator, 0, "")

	for _, p := range t.store.EnabledProviders() {
		switch p {
		case usage.ProviderClaude:
			if snap.ClaudeUsage != nil {
				fh := 0.0
				var resetDate *time.Time
				if snap.ClaudeUsage.FiveHour != nil {
					if snap.ClaudeUsage.FiveHour.Utilization != nil {
						fh = *snap.ClaudeUsage.FiveHour.Utilization
					}
					resetDate = usage.ParseISO8601(snap.ClaudeUsage.FiveHour.ResetsAt)
				}
				seg := usage.FormatStatusSegment(snap.Config.DisplayMode, "✳ Claude", fh, resetDate)
				if rt := usage.ResetShortText(resetDate); rt != "" && snap.Config.DisplayMode != usage.DisplayCountdown {
					seg += " · " + rt
				}
				appendMenuItem(menu, mfString|mfGrayed, 0, seg)
				if w := snap.ClaudeUsage.MaxWeeklyPercent(); w != nil {
					appendMenuItem(menu, mfString|mfGrayed, 0, fmt.Sprintf("    每周额度: %s %d%%", usage.ProgressBar(*w, 6), int(math.Round(*w))))
				}
			} else if snap.ClaudeError != nil {
				appendMenuItem(menu, mfString|mfGrayed, 0, "✳ Claude: "+snap.ClaudeError.Message)
			} else {
				appendMenuItem(menu, mfString|mfGrayed, 0, "✳ Claude: 加载中…")
			}
			if snap.ClaudeLocal != nil && snap.ClaudeLocal.Week.Total() > 0 {
				appendMenuItem(menu, mfString|mfGrayed, 0, fmt.Sprintf("    今日 %s (%s) · 7天 %s",
					usage.FormatCost(snap.ClaudeLocal.Today.Cost, snap.ClaudeLocal.Today.HasUnpriced),
					usage.FormatTokens(snap.ClaudeLocal.Today.Total()),
					usage.FormatCost(snap.ClaudeLocal.Week.Cost, snap.ClaudeLocal.Week.HasUnpriced)))
			}

		case usage.ProviderAntigravity:
			if snap.AgUsage != nil {
				b := snap.AgUsage.MaxFiveHourBucket()
				pct := 0.0
				var resetDate *time.Time
				if b != nil {
					pct = b.UsedPercent()
					resetDate = usage.ParseISO8601(b.ResetTime)
				}
				seg := usage.FormatStatusSegment(snap.Config.DisplayMode, "✦ Antigravity", pct, resetDate)
				if w := snap.AgUsage.MaxWeeklyPercent(); w != nil {
					seg += fmt.Sprintf(" · 周 %d%%", int(math.Round(*w)))
				}
				appendMenuItem(menu, mfString|mfGrayed, 0, seg)
			} else if snap.AgError != nil {
				appendMenuItem(menu, mfString|mfGrayed, 0, "✦ Antigravity: "+snap.AgError.Message)
			} else {
				appendMenuItem(menu, mfString|mfGrayed, 0, "✦ Antigravity: 加载中…")
			}
			if snap.AgLocal != nil && snap.AgLocal.Week.Total() > 0 {
				appendMenuItem(menu, mfString|mfGrayed, 0, fmt.Sprintf("    今日 %s (%s) · 7天 %s",
					usage.FormatCost(snap.AgLocal.Today.Cost, snap.AgLocal.Today.HasUnpriced),
					usage.FormatTokens(snap.AgLocal.Today.Total()),
					usage.FormatCost(snap.AgLocal.Week.Cost, snap.AgLocal.Week.HasUnpriced)))
			}

		case usage.ProviderCodex:
			if snap.CodexUsage != nil {
				w := snap.CodexUsage.StatusWindow()
				pct := 0.0
				var resetDate *time.Time
				if w != nil {
					if w.UsedPercent != nil {
						pct = *w.UsedPercent
					}
					resetDate = w.ResetDate()
				}
				seg := usage.FormatStatusSegment(snap.Config.DisplayMode, "◎ Codex", pct, resetDate)
				if ww := snap.CodexUsage.WeeklyWarningPercent(); ww != nil {
					seg += fmt.Sprintf(" · 周 %d%%", int(math.Round(*ww)))
				}
				appendMenuItem(menu, mfString|mfGrayed, 0, seg)
			} else if snap.CodexError != nil {
				appendMenuItem(menu, mfString|mfGrayed, 0, "◎ Codex: "+snap.CodexError.Message)
			} else {
				appendMenuItem(menu, mfString|mfGrayed, 0, "◎ Codex: 加载中…")
			}
			if snap.CodexLocal != nil && snap.CodexLocal.Week.Total() > 0 {
				appendMenuItem(menu, mfString|mfGrayed, 0, fmt.Sprintf("    今日 %s (%s) · 7天 %s",
					usage.FormatCost(snap.CodexLocal.Today.Cost, snap.CodexLocal.Today.HasUnpriced),
					usage.FormatTokens(snap.CodexLocal.Today.Total()),
					usage.FormatCost(snap.CodexLocal.Week.Cost, snap.CodexLocal.Week.HasUnpriced)))
			}

		case usage.ProviderGeminiWeb:
			gs := snap.GeminiSummary
			if gs != nil && (gs.Today.Count > 0 || gs.Week.Count > 0) {
				appendMenuItem(menu, mfString|mfGrayed, 0, fmt.Sprintf("✧ Gemini 网页: 今日 %d 次 · %s (%s)",
					gs.Today.Count,
					usage.FormatTokens(gs.Today.Total()),
					usage.FormatCost(gs.Today.Cost, gs.Today.HasUnpriced)))
				appendMenuItem(menu, mfString|mfGrayed, 0, fmt.Sprintf("    近 7 天: %d 次 · %s (%s)",
					gs.Week.Count,
					usage.FormatTokens(gs.Week.Total()),
					usage.FormatCost(gs.Week.Cost, gs.Week.HasUnpriced)))
			} else {
				appendMenuItem(menu, mfString|mfGrayed, 0, "✧ Gemini 网页: 等待浏览器插件同步…")
			}
		}
	}

	appendMenuItem(menu, mfSeparator, 0, "")
	appendMenuItem(menu, mfString|mfGrayed, 0, fmt.Sprintf("近 7 天合计 API 折算: %s", usage.FormatCost(snap.TotalWeek, false)))
	appendMenuItem(menu, mfSeparator, 0, "")

	appendMenuItem(menu, mfString, cmdRefreshNow, "立即刷新")

	// Submenu: Display Mode
	modeMenu, _, _ := procCreatePopupMenu.Call()
	modes := []struct {
		id   uintptr
		mode usage.DisplayMode
	}{
		{cmdModeUsed, usage.DisplayUsed},
		{cmdModeRemaining, usage.DisplayRemaining},
		{cmdModeCountdown, usage.DisplayCountdown},
		{cmdModeBar, usage.DisplayBar},
	}
	for _, m := range modes {
		fl := uintptr(mfString)
		if snap.Config.DisplayMode == m.mode {
			fl |= mfChecked
		}
		appendMenuItem(modeMenu, fl, m.id, m.mode.Label())
	}
	appendMenuItem(menu, mfPopup, modeMenu, "显示模式")

	// Submenu: Enabled Services
	provMenu, _, _ := procCreatePopupMenu.Call()
	provs := []struct {
		id uintptr
		p  usage.Provider
	}{
		{cmdProvClaude, usage.ProviderClaude},
		{cmdProvAntigravity, usage.ProviderAntigravity},
		{cmdProvCodex, usage.ProviderCodex},
		{cmdProvGeminiWeb, usage.ProviderGeminiWeb},
	}
	for _, pr := range provs {
		fl := uintptr(mfString)
		if snap.Config.Enabled[pr.p] {
			fl |= mfChecked
		}
		appendMenuItem(provMenu, fl, pr.id, pr.p.Symbol()+" "+pr.p.Name())
	}
	appendMenuItem(menu, mfPopup, provMenu, "启用的服务")

	// Toggles
	alertFlags := uintptr(mfString)
	if snap.Config.Alerts {
		alertFlags |= mfChecked
	}
	appendMenuItem(menu, alertFlags, cmdToggleAlerts, "用量提醒 (80% / 95% / 重置)")

	startFlags := uintptr(mfString)
	if IsAutostartEnabled() {
		startFlags |= mfChecked
	}
	appendMenuItem(menu, startFlags, cmdToggleStartup, "开机自启动")

	appendMenuItem(menu, mfSeparator, 0, "")
	appendMenuItem(menu, mfString, cmdOpenClaudeWeb, "打开 Claude 用量页")
	appendMenuItem(menu, mfString, cmdOpenCodexWeb, "打开 Codex 用量页")
	appendMenuItem(menu, mfString, cmdOpenGeminiWeb, "打开 Gemini 网页版")
	appendMenuItem(menu, mfSeparator, 0, "")
	appendMenuItem(menu, mfString, cmdQuit, "退出")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(t.hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightButton|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		t.hwnd,
		0,
	)
	if cmd != 0 {
		t.handleCommand(cmd)
	}
}

func openURL(u string) {
	verb, _ := syscall.UTF16PtrFromString("open")
	target, _ := syscall.UTF16PtrFromString(u)
	procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, swShowNormal)
}

func (t *TrayApp) handleCommand(cmd uintptr) {
	switch cmd {
	case cmdOpenDashboard:
		openURL("http://" + usage.DefaultSyncAddr + "/")
	case cmdRefreshNow:
		t.store.ManualRefresh()
	case cmdToggleAlerts:
		snap := t.store.Snapshot()
		t.store.SetAlerts(!snap.Config.Alerts)
	case cmdToggleStartup:
		_ = SetAutostartEnabled(!IsAutostartEnabled())
	case cmdOpenClaudeWeb:
		openURL("https://claude.ai/settings/usage")
	case cmdOpenCodexWeb:
		openURL("https://chatgpt.com/codex/settings/usage")
	case cmdOpenGeminiWeb:
		openURL("https://gemini.google.com/")
	case cmdModeUsed:
		t.store.SetDisplayMode(usage.DisplayUsed)
	case cmdModeRemaining:
		t.store.SetDisplayMode(usage.DisplayRemaining)
	case cmdModeCountdown:
		t.store.SetDisplayMode(usage.DisplayCountdown)
	case cmdModeBar:
		t.store.SetDisplayMode(usage.DisplayBar)
	case cmdProvClaude:
		t.store.ToggleProvider(usage.ProviderClaude)
	case cmdProvAntigravity:
		t.store.ToggleProvider(usage.ProviderAntigravity)
	case cmdProvCodex:
		t.store.ToggleProvider(usage.ProviderCodex)
	case cmdProvGeminiWeb:
		t.store.ToggleProvider(usage.ProviderGeminiWeb)
	case cmdQuit:
		t.store.StopHTTPServer()
		procDestroyWindow.Call(t.hwnd)
	}
}

func trayWndProc(hwnd uintptr, umsg uint32, wParam, lParam uintptr) uintptr {
	t := activeTray
	if t != nil && t.wmTaskbarCreated != 0 && umsg == t.wmTaskbarCreated {
		t.addTrayIcon()
		return 0
	}
	switch umsg {
	case wmTrayIcon:
		switch lParam {
		case wmLButtonUp, wmRButtonUp:
			if t != nil {
				t.showContextMenu()
			}
		case wmLButtonDbl:
			openURL("http://" + usage.DefaultSyncAddr + "/")
		}
		return 0
	case wmUpdateTray:
		if t != nil {
			t.updateTrayIcon()
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(umsg), wParam, lParam)
	return ret
}
