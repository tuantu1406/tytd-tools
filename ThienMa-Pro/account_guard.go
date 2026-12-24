package tytd_go

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/request"
)

//go:embed account_guard.html
var accountGuardHTML string

type agAccountStatus struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Username      string   `json:"username"`
	Server        int      `json:"server"`
	Role          string   `json:"role"` // clone | tv
	GroupID       string   `json:"groupId"`
	GroupName     string   `json:"groupName"`
	Online        bool     `json:"online"`
	CheckStatus   string   `json:"checkStatus"` // "" | ok | wrong_pass | error
	CheckMsg      string   `json:"checkMsg"`
	CheckedAt     int64    `json:"checkedAt"`
	Binds         []string `json:"binds"`
	LastChangeAt  int64    `json:"lastChangeAt"`
	LastChangeMsg string   `json:"lastChangeMsg"`
}

type agLogEntry struct {
	At      int64  `json:"at"`
	Account string `json:"account"`
	Message string `json:"message"`
	Level   string `json:"level"` // info | ok | warn | err
}

type agChangedRecord struct {
	At          int64  `json:"at"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Username    string `json:"username"`
	Server      int    `json:"server"`
	NewPassword string `json:"newPassword"`
}

type agAlertItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Server   int    `json:"server"`
	At       int64  `json:"at"`
	Message  string `json:"message"`
}

type agPersistedConfig struct {
	AutoWatch      bool   `json:"autoWatch"`
	IntervalSec    int    `json:"intervalSec"`
	CheckBinds     bool   `json:"checkBinds"`
	DesktopAlert   bool   `json:"desktopAlert"`
	NtfyTopic      string `json:"ntfyTopic,omitempty"`
	TelegramToken  string `json:"telegramToken,omitempty"`
	TelegramChatID string `json:"telegramChatId,omitempty"`
	DiscordWebhook string `json:"discordWebhook,omitempty"`
	PanicEnabled   bool     `json:"panicEnabled,omitempty"`
	PanicThreshold int      `json:"panicThreshold,omitempty"`
	BackupPassword string   `json:"backupPassword,omitempty"`
	SkipKnownWrong *bool    `json:"skipKnownWrong,omitempty"`
	CanaryMode     *bool    `json:"canaryMode,omitempty"`
	DelayMs        int      `json:"delayMs,omitempty"`
	Proxies        []string `json:"proxies,omitempty"`
}

type agHub struct {
	mu                 sync.Mutex
	autoWatch          bool
	watchRunning       bool
	intervalSec        int
	checkBinds         bool
	desktopAlert       bool
	ntfyTopic          string
	telegramToken      string
	telegramChatID     string
	discordWebhook     string
	panicEnabled       bool
	panicThreshold     int
	backupPassword     string
	skipKnownWrong     bool
	canaryMode         bool
	delayMs            int
	proxies            []string
	proxyCursor        int
	canaryCursor       int
	watchCycle         int
	cooldownUntil      time.Time
	baselineScanned    bool
	panicNewWrongCount int
	panicTriggeredAt   int64
	watchCancel        context.CancelFunc
	lastScanAt   int64
	scanning     bool
	changing     bool
	done         int
	total        int
	statuses     map[string]*agAccountStatus
	alertedWrong map[string]bool // deduplicates desktop popup per wrong_pass account until fixed or reset
	activeAlerts []agAlertItem   // unacknowledged password-change alerts shown in banner
	logs         []agLogEntry
	changed      []agChangedRecord
}

func (t *TeleBot) agLoadState(h *agHub) {
	if t.agStatePath == "" {
		return
	}
	raw, err := os.ReadFile(t.agStatePath)
	if err != nil || len(raw) == 0 {
		return
	}
	var cfg agPersistedConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.autoWatch = cfg.AutoWatch
	if cfg.IntervalSec >= 60 && cfg.IntervalSec <= 3600 {
		h.intervalSec = cfg.IntervalSec
	}
	h.checkBinds = cfg.CheckBinds
	h.desktopAlert = cfg.DesktopAlert
	h.ntfyTopic = strings.TrimSpace(cfg.NtfyTopic)
	h.telegramToken = strings.TrimSpace(cfg.TelegramToken)
	h.telegramChatID = strings.TrimSpace(cfg.TelegramChatID)
	h.discordWebhook = strings.TrimSpace(cfg.DiscordWebhook)
	h.panicEnabled = cfg.PanicEnabled
	if cfg.PanicThreshold >= 2 && cfg.PanicThreshold <= 50 {
		h.panicThreshold = cfg.PanicThreshold
	}
	h.backupPassword = strings.TrimSpace(cfg.BackupPassword)
	if cfg.SkipKnownWrong != nil {
		h.skipKnownWrong = *cfg.SkipKnownWrong
	}
	if cfg.CanaryMode != nil {
		h.canaryMode = *cfg.CanaryMode
	}
	if cfg.DelayMs >= 200 && cfg.DelayMs <= 15000 {
		h.delayMs = cfg.DelayMs
	}
	if len(cfg.Proxies) > 0 {
		h.proxies = agCleanProxies(cfg.Proxies)
	}
}

func agCleanProxies(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range in {
		for _, line := range strings.Split(raw, "\n") {
			s := strings.TrimSpace(line)
			if s == "" || strings.HasPrefix(s, "#") || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (h *agHub) nextProxy() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.proxies) == 0 {
		return ""
	}
	p := h.proxies[h.proxyCursor%len(h.proxies)]
	h.proxyCursor++
	return p
}

func agJitterSleep(baseMs int) {
	if baseMs <= 0 {
		return
	}
	extra := 0
	if half := baseMs / 2; half > 0 {
		if v, err := rand.Int(rand.Reader, big.NewInt(int64(half+1))); err == nil {
			extra = int(v.Int64())
		}
	}
	time.Sleep(time.Duration(baseMs+extra) * time.Millisecond)
}

func (t *TeleBot) agSaveState(h *agHub) {
	if t.agStatePath == "" {
		return
	}
	h.mu.Lock()
	skw := h.skipKnownWrong
	cm := h.canaryMode
	cfg := agPersistedConfig{
		AutoWatch:      h.autoWatch,
		IntervalSec:    h.intervalSec,
		CheckBinds:     h.checkBinds,
		DesktopAlert:   h.desktopAlert,
		NtfyTopic:      h.ntfyTopic,
		TelegramToken:  h.telegramToken,
		TelegramChatID: h.telegramChatID,
		DiscordWebhook: h.discordWebhook,
		PanicEnabled:   h.panicEnabled,
		PanicThreshold: h.panicThreshold,
		BackupPassword: h.backupPassword,
		SkipKnownWrong: &skw,
		CanaryMode:     &cm,
		DelayMs:        h.delayMs,
		Proxies:        append([]string(nil), h.proxies...),
	}
	h.mu.Unlock()
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	tmp := t.agStatePath + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		_ = os.Rename(tmp, t.agStatePath)
	}
}

func (t *TeleBot) agHub(owner int64) *agHub {
	if v, ok := t.agHubs.Load(owner); ok {
		return v.(*agHub)
	}
	h := &agHub{
		autoWatch:      true, // default ON: always scan even when accounts are offline
		intervalSec:    300,  // default every 5 minutes
		desktopAlert:   true, // beep + popup immediately on Windows when any password changes
		panicThreshold: 5,    // default: 5 newly compromised accounts -> auto-lockdown to backup password
		skipKnownWrong: true, // default ON: never hammer Funtap with already-known -900209 accounts
		canaryMode:     true, // default ON: scan Thành viên + 10 rotating Clones each cycle; full drip scan every 4 cycles
		delayMs:        1500, // default 1.5s + jitter drip pacing to avoid WAF burst rate-limits
		statuses:       map[string]*agAccountStatus{},
		alertedWrong:   map[string]bool{},
	}
	t.agLoadState(h)
	actual, _ := t.agHubs.LoadOrStore(owner, h)
	return actual.(*agHub)
}

func (h *agHub) addLog(account, msg, level string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append([]agLogEntry{{
		At:      time.Now().UnixMilli(),
		Account: account,
		Message: msg,
		Level:   level,
	}}, h.logs...)
	if len(h.logs) > 250 {
		h.logs = h.logs[:250]
	}
}

func (t *TeleBot) agAutoResume(ctx context.Context) {
	owner := t.localRootID()
	h := t.agHub(owner)
	h.mu.Lock()
	want := h.autoWatch
	h.mu.Unlock()
	if !want {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(8 * time.Second):
	}
	h.mu.Lock()
	stillWant := h.autoWatch && !h.watchRunning
	h.mu.Unlock()
	if stillWant {
		t.agStartWatchdog(owner)
	}
	<-ctx.Done()
	t.agStopWatchdog(owner)
}

func (t *TeleBot) agStartWatchdog(owner int64) {
	h := t.agHub(owner)
	h.mu.Lock()
	h.autoWatch = true
	if h.watchRunning {
		h.mu.Unlock()
		t.agSaveState(h)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.watchRunning = true
	h.watchCancel = cancel
	sec := h.intervalSec
	if sec < 60 {
		sec = 300
		h.intervalSec = sec
	}
	h.mu.Unlock()
	t.agSaveState(h)
	h.addLog("Hệ thống", fmt.Sprintf("Bật canh bảo mật tự động mỗi %ds (quét cả khi offline, chỉ gọi gPassport · không đá game)", sec), "ok")

	go func() {
		defer func() {
			h.mu.Lock()
			h.watchRunning = false
			h.watchCancel = nil
			h.mu.Unlock()
		}()
		for {
			h.mu.Lock()
			cb := h.checkBinds
			d := h.intervalSec
			canary := h.canaryMode
			baseDone := h.baselineScanned
			cycle := h.watchCycle
			h.watchCycle++
			cool := h.cooldownUntil
			h.mu.Unlock()
			if d < 60 {
				d = 300
			}
			if !cool.IsZero() && time.Now().Before(cool) {
				rem := time.Until(cool).Round(time.Second)
				h.addLog("Chống chặn IP", fmt.Sprintf("Đang trong thời gian nghỉ phanh chống chặn IP (còn %v)", rem), "warn")
			} else if canary && baseDone && cycle%4 != 0 {
				// Canary scan: all Thành viên + 10 rotating Clones (~10-15 reqs).
				// If ANY canary account flips to wrong_pass, immediately run a full scan!
				newHits := t.agRunScanInternal(owner, nil, cb, true, true)
				if newHits > 0 {
					h.addLog("Quét mồi", fmt.Sprintf("Phát hiện %d acc mồi bị đổi MK → lập tức quét toàn bộ tài khoản!", newHits), "err")
					t.agRunScanInternal(owner, nil, cb, true, false)
				}
			} else {
				t.agRunScanInternal(owner, nil, cb, true, false)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(d) * time.Second):
			}
		}
	}()
}

func (t *TeleBot) agStopWatchdog(owner int64) {
	h := t.agHub(owner)
	h.mu.Lock()
	cancel := h.watchCancel
	h.autoWatch = false
	h.watchRunning = false
	h.watchCancel = nil
	h.mu.Unlock()
	t.agSaveState(h)
	if cancel != nil {
		cancel()
		h.addLog("Hệ thống", "Đã tắt canh bảo mật tự động", "warn")
	}
}

// agTriggerDesktopAlert plays an audible alarm and shows a top-most Windows alert
// dialog when newly changed/wrong-password accounts are detected (0 AI quota).
func agTriggerDesktopAlert(items []agAlertItem) {
	if len(items) == 0 || runtime.GOOS != "windows" {
		return
	}
	vn := time.FixedZone("UTC+7", 7*3600)
	var lines []string
	lines = append(lines, fmt.Sprintf("PHAT HIEN %d TAI KHOAN BI DOI / SAI MAT KHAU (%s):", len(items), time.Now().In(vn).Format("15:04:05 02/01/2006")))
	for i, it := range items {
		if i >= 15 {
			lines = append(lines, fmt.Sprintf("... va %d tai khoan khac (xem tai http://127.0.0.1:8097/bao-mat)", len(items)-15))
			break
		}
		lines = append(lines, fmt.Sprintf("- %s (%s · SV %d)", it.Name, it.Username, it.Server))
	}
	lines = append(lines, "", "Mo http://127.0.0.1:8097/bao-mat de kiem tra va doi mat khau ngay!")
	msg := strings.ReplaceAll(strings.Join(lines, "`n"), "'", "''")
	ps := fmt.Sprintf(`Add-Type -AssemblyName System.Windows.Forms; [Console]::Beep(1100,250); [Console]::Beep(1400,250); [Console]::Beep(1100,350); [System.Windows.Forms.MessageBox]::Show('%s', 'CANH BAO BAO MAT - THIENMA PRO', [System.Windows.Forms.MessageBoxButtons]::OK, [System.Windows.Forms.MessageBoxIcon]::Warning, [System.Windows.Forms.MessageBoxDefaultButton]::Button1, [System.Windows.Forms.MessageBoxOptions]::DefaultDesktopOnly) | Out-Null`, msg)
	go func() {
		_ = exec.Command("powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps).Run()
	}()
}

func agFormatAlertText(items []agAlertItem) string {
	vn := time.FixedZone("UTC+7", 7*3600)
	var lines []string
	lines = append(lines, fmt.Sprintf("🚨 CẢNH BÁO BẢO MẬT (%s)", time.Now().In(vn).Format("15:04:05 02/01/2006")))
	lines = append(lines, fmt.Sprintf("Phát hiện %d tài khoản bị đổi / sai mật khẩu:", len(items)))
	for i, it := range items {
		if i >= 20 {
			lines = append(lines, fmt.Sprintf("... và %d tài khoản khác", len(items)-20))
			break
		}
		lines = append(lines, fmt.Sprintf("• %s (%s · SV %d)", it.Name, it.Username, it.Server))
	}
	lines = append(lines, "Mở http://127.0.0.1:8097/bao-mat để kiểm tra và đổi mật khẩu ngay!")
	return strings.Join(lines, "\n")
}

// agSendPhoneAlert dispatches an urgent push notification to any configured mobile channel
// (ntfy.sh, Telegram Bot, and/or Discord Webhook).
func agSendPhoneAlert(ntfyTopic, tgToken, tgChatID, discordURL, title, text string) (sent []string, errs []string) {
	cli := &http.Client{Timeout: 15 * time.Second}

	if topic := strings.TrimSpace(ntfyTopic); topic != "" {
		endpoint := topic
		if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
			endpoint = "https://ntfy.sh/" + url.PathEscape(topic)
		}
		req, err := http.NewRequest("POST", endpoint, strings.NewReader(text))
		if err != nil {
			errs = append(errs, "ntfy: "+err.Error())
		} else {
			req.Header.Set("Title", title)
			req.Header.Set("Priority", "urgent")
			req.Header.Set("Tags", "rotating_light,warning")
			resp, err := cli.Do(req)
			if err != nil {
				errs = append(errs, "ntfy: "+err.Error())
			} else {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
				resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					sent = append(sent, "ntfy")
				} else {
					errs = append(errs, fmt.Sprintf("ntfy HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
				}
			}
		}
	}

	if tok, cid := strings.TrimSpace(tgToken), strings.TrimSpace(tgChatID); tok != "" && cid != "" {
		form := url.Values{
			"chat_id": {cid},
			"text":    {text},
		}
		tgURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", tok)
		resp, err := cli.PostForm(tgURL, form)
		if err != nil {
			errs = append(errs, "Telegram: "+err.Error())
		} else {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				sent = append(sent, "Telegram")
			} else {
				errs = append(errs, fmt.Sprintf("Telegram HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
			}
		}
	}

	if hook := strings.TrimSpace(discordURL); hook != "" {
		payload, _ := json.Marshal(map[string]string{"content": text})
		resp, err := cli.Post(hook, "application/json", bytes.NewReader(payload))
		if err != nil {
			errs = append(errs, "Discord: "+err.Error())
		} else {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				sent = append(sent, "Discord")
			} else {
				errs = append(errs, fmt.Sprintf("Discord HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
			}
		}
	}
	return sent, errs
}

func agGenStrongPassword(n int) string {
	if n < 10 {
		n = 12
	}
	const (
		lower = "abcdefghjkmnpqrstuvwxyz"
		upper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
		digit = "23456789"
		all   = lower + upper + digit
	)
	pick := func(set string) byte {
		v, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return set[0]
		}
		return set[v.Int64()]
	}
	buf := make([]byte, n)
	buf[0] = pick(upper)
	buf[1] = pick(lower)
	buf[2] = pick(digit)
	for i := 3; i < n; i++ {
		buf[i] = pick(all)
	}
	for i := len(buf) - 1; i > 0; i-- {
		v, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err == nil {
			j := int(v.Int64())
			buf[i], buf[j] = buf[j], buf[i]
		}
	}
	return string(buf)
}

func (t *TeleBot) agGroupNames() map[string]string {
	names := map[string]string{"local": "Cá nhân"}
	if t.ydb != nil && t.ydb.GetDB() != nil {
		if c, err := model.GetConfig(t.ydb.GetDB(), "pd.groups"); err == nil && c != nil && c.Value != "" {
			_ = json.Unmarshal([]byte(c.Value), &names)
		}
	}
	if names["local"] == "" {
		names["local"] = "Cá nhân"
	}
	return names
}

func (t *TeleBot) agLoadUsers(owner int64) ([]model.User, map[string]bool) {
	var raw []model.User
	if t.ydb != nil && t.ydb.GetDB() != nil {
		_ = t.ydb.GetDB().Where("leader_id = ?", fmt.Sprint(owner)).Order("id asc").Find(&raw).Error
	}
	groupNames := t.agGroupNames()
	users := make([]model.User, 0, len(raw))
	online := map[string]bool{}
	for _, u := range raw {
		// Match /phucdia visibility: ignore orphaned rows whose group no longer exists.
		if groupNames[pdGroup(u)] == "" {
			continue
		}
		users = append(users, u)
		if id, err := strconv.ParseInt(u.ID, 10, 64); err == nil {
			if x, ok := t.session.Load(id); ok {
				if p := tmPlayer(x); p != nil && p.Running {
					online[u.ID] = true
				}
			}
		}
	}
	return users, online
}

// agPruneStaleLocked drops cached statuses, alert deduplication keys, and active
// alert banner entries for any account ID no longer present in the live DB list.
func agPruneStaleLocked(h *agHub, users []model.User) {
	alive := make(map[string]bool, len(users))
	for _, u := range users {
		alive[u.ID] = true
	}
	for id := range h.statuses {
		if !alive[id] {
			delete(h.statuses, id)
		}
	}
	for id := range h.alertedWrong {
		if !alive[id] {
			delete(h.alertedWrong, id)
		}
	}
	if len(h.activeAlerts) > 0 {
		kept := h.activeAlerts[:0]
		for _, a := range h.activeAlerts {
			if alive[a.ID] {
				kept = append(kept, a)
			}
		}
		h.activeAlerts = kept
	}
}

// agForgetUser immediately purges a deleted account from Account Guard memory
// (called when an account is deleted in /phucdia).
func (t *TeleBot) agForgetUser(owner int64, userID string) {
	if userID == "" {
		return
	}
	v, ok := t.agHubs.Load(owner)
	if !ok {
		return
	}
	h := v.(*agHub)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.statuses, userID)
	delete(h.alertedWrong, userID)
	if len(h.activeAlerts) > 0 {
		kept := h.activeAlerts[:0]
		for _, a := range h.activeAlerts {
			if a.ID != userID {
				kept = append(kept, a)
			}
		}
		h.activeAlerts = kept
	}
}

func agDisplayName(u model.User) string {
	if s := strings.TrimSpace(u.IngameName); s != "" {
		return s
	}
	if s := strings.TrimSpace(u.PDName); s != "" {
		return s
	}
	if s := strings.TrimSpace(u.Username); s != "" {
		return s
	}
	return "TK " + u.ID
}

func (t *TeleBot) agRunScan(owner int64, filterIDs []string, checkBinds bool) {
	t.agRunScanInternal(owner, filterIDs, checkBinds, false, false)
}

// agRunScanInternal performs a drip-paced, proxy-rotating, auto-braking gPassport scan.
// Returns the number of newly detected wrong_pass accounts.
func (t *TeleBot) agRunScanInternal(owner int64, filterIDs []string, checkBinds, isAutoWatch, canaryOnly bool) int {
	h := t.agHub(owner)
	h.mu.Lock()
	if h.scanning || h.changing {
		h.mu.Unlock()
		return 0
	}
	h.scanning = true
	h.done = 0
	h.total = 0
	skipWrong := isAutoWatch && h.skipKnownWrong
	delayMs := h.delayMs
	if delayMs < 200 {
		delayMs = 1500
	}
	proxyCount := len(h.proxies)
	desktopAlert := h.desktopAlert
	ntfyTopic := h.ntfyTopic
	tgToken := h.telegramToken
	tgChatID := h.telegramChatID
	discordWebhook := h.discordWebhook
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		h.scanning = false
		h.lastScanAt = time.Now().UnixMilli()
		h.mu.Unlock()
	}()

	users, _ := t.agLoadUsers(owner)
	want := map[string]bool{}
	for _, id := range filterIDs {
		want[id] = true
	}
	var allEligible []model.User
	skippedKnown := 0
	h.mu.Lock()
	agPruneStaleLocked(h, users)
	for _, u := range users {
		if len(want) > 0 && !want[u.ID] {
			continue
		}
		if strings.TrimSpace(u.Username) == "" {
			continue
		}
		if skipWrong {
			if st := h.statuses[u.ID]; st != nil && st.CheckStatus == "wrong_pass" {
				skippedKnown++
				continue
			}
		}
		allEligible = append(allEligible, u)
	}
	var targets []model.User
	if canaryOnly && len(want) == 0 && len(allEligible) > 15 {
		var tvs, clones []model.User
		for _, u := range allEligible {
			if !u.PDClone {
				tvs = append(tvs, u)
			} else {
				clones = append(clones, u)
			}
		}
		targets = append(targets, tvs...)
		const sampleSize = 10
		if len(clones) <= sampleSize {
			targets = append(targets, clones...)
		} else {
			start := h.canaryCursor % len(clones)
			for i := 0; i < sampleSize; i++ {
				targets = append(targets, clones[(start+i)%len(clones)])
			}
			h.canaryCursor = (start + sampleSize) % len(clones)
		}
	} else {
		targets = allEligible
	}
	h.total = len(targets)
	h.mu.Unlock()
	if len(targets) == 0 {
		return 0
	}

	modeDesc := fmt.Sprintf("nhỏ giọt %dms · %d proxy", delayMs, proxyCount)
	if canaryOnly {
		modeDesc = "quét mồi · " + modeDesc
	}
	if skippedKnown > 0 {
		modeDesc += fmt.Sprintf(" · bỏ qua %d acc đã sai MK", skippedKnown)
	}
	if checkBinds {
		modeDesc += " · kèm liên kết"
	}
	h.addLog("Hệ thống", fmt.Sprintf("Bắt đầu quét %d tài khoản (%s)", len(targets), modeDesc), "info")

	// Sequential drip (1 worker) when on a single IP to avoid WAF burst detection;
	// scale up to min(4, proxyCount) only when multiple proxies are configured.
	workers := 1
	if proxyCount > 1 {
		workers = proxyCount
		if workers > 4 {
			workers = 4
		}
	}

	var okCnt, wrongCnt, errCnt, consecRateLimit int
	var braked bool
	var newlyWrong []agAlertItem
	var cntMu sync.Mutex

	jobs := make(chan model.User)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for acc := range jobs {
				cntMu.Lock()
				stopNow := braked
				cntMu.Unlock()
				if stopNow {
					continue
				}
				// Re-check DB existence right before scanning so accounts deleted mid-scan
				// on /phucdia are never queried or alerted.
				if t.ydb != nil && t.ydb.GetDB() != nil && !model.UserExists(t.ydb.GetDB(), acc.ID) {
					h.mu.Lock()
					delete(h.statuses, acc.ID)
					delete(h.alertedWrong, acc.ID)
					h.done++
					h.mu.Unlock()
					continue
				}
				name := agDisplayName(acc)
				proxy := h.nextProxy()
				token, status, detail, rateLimited, _ := request.CheckGPassportLoginWithProxy(acc.Username, acc.Password, proxy)
				var binds []string
				if status == "ok" && checkBinds && token != "" {
					if bi, berr := request.GetGPassportBindInfoWithProxy(token, proxy); berr == nil && bi != nil {
						binds = bi.Bindings
					}
				}
				if t.ydb != nil && t.ydb.GetDB() != nil && !model.UserExists(t.ydb.GetDB(), acc.ID) {
					h.mu.Lock()
					delete(h.statuses, acc.ID)
					delete(h.alertedWrong, acc.ID)
					h.done++
					h.mu.Unlock()
					continue
				}
				nowMs := time.Now().UnixMilli()
				var isNewAlert bool
				h.mu.Lock()
				st := h.statuses[acc.ID]
				if st == nil {
					st = &agAccountStatus{ID: acc.ID}
					h.statuses[acc.ID] = st
				}
				st.CheckStatus = status
				st.CheckMsg = detail
				st.CheckedAt = nowMs
				if checkBinds || status != "ok" {
					st.Binds = binds
				}
				if status == "wrong_pass" {
					if !h.alertedWrong[acc.ID] {
						h.alertedWrong[acc.ID] = true
						isNewAlert = true
						h.activeAlerts = append([]agAlertItem{{
							ID:       acc.ID,
							Name:     name,
							Username: acc.Username,
							Server:   acc.ServerID,
							At:       nowMs,
							Message:  detail,
						}}, h.activeAlerts...)
						if len(h.activeAlerts) > 100 {
							h.activeAlerts = h.activeAlerts[:100]
						}
					}
				} else if status == "ok" {
					delete(h.alertedWrong, acc.ID)
				}
				h.done++
				h.mu.Unlock()

				cntMu.Lock()
				if rateLimited {
					consecRateLimit++
					if consecRateLimit >= 3 && !braked {
						braked = true
						h.mu.Lock()
						h.cooldownUntil = time.Now().Add(8 * time.Minute)
						h.mu.Unlock()
						h.addLog("Chống chặn IP", "⏸ Phát hiện giới hạn tốc độ / lỗi mạng 3 lần liên tiếp → TỰ PHANH dừng vòng quét, nghỉ 8 phút để bảo vệ IP!", "err")
					}
				} else {
					consecRateLimit = 0
				}
				switch status {
				case "ok":
					okCnt++
				case "wrong_pass":
					wrongCnt++
					if isNewAlert {
						newlyWrong = append(newlyWrong, agAlertItem{
							ID:       acc.ID,
							Name:     name,
							Username: acc.Username,
							Server:   acc.ServerID,
							At:       nowMs,
							Message:  detail,
						})
					}
				default:
					errCnt++
				}
				cntMu.Unlock()

				if status == "wrong_pass" {
					h.addLog(name, fmt.Sprintf("🚨 CẢNH BÁO: %s (%s)", detail, acc.Username), "err")
				} else if len(binds) > 0 {
					h.addLog(name, fmt.Sprintf("Có liên kết: %s", strings.Join(binds, ", ")), "warn")
				}
				agJitterSleep(delayMs)
			}
		}()
	}
	for _, u := range targets {
		cntMu.Lock()
		stopNow := braked
		cntMu.Unlock()
		if stopNow {
			break
		}
		jobs <- u
	}
	close(jobs)
	wg.Wait()

	if len(newlyWrong) > 0 {
		var names []string
		for _, it := range newlyWrong {
			names = append(names, fmt.Sprintf("%s (%s)", it.Name, it.Username))
		}
		h.addLog("CẢNH BÁO", fmt.Sprintf("🚨 PHÁT HIỆN %d TÀI KHOẢN BỊ ĐỔI/SAI MẬT KHẨU: %s", len(newlyWrong), strings.Join(names, ", ")), "err")
		if desktopAlert {
			agTriggerDesktopAlert(newlyWrong)
		}
		if ntfyTopic != "" || (tgToken != "" && tgChatID != "") || discordWebhook != "" {
			alertText := agFormatAlertText(newlyWrong)
			go func() {
				sent, errs := agSendPhoneAlert(ntfyTopic, tgToken, tgChatID, discordWebhook, "CANH BAO DOI MAT KHAU - THIENMA PRO", alertText)
				if len(sent) > 0 {
					h.addLog("Điện thoại", "Đã gửi cảnh báo về điện thoại qua: "+strings.Join(sent, ", "), "ok")
				}
				if len(errs) > 0 {
					h.addLog("Điện thoại", "Lỗi gửi cảnh báo: "+strings.Join(errs, " | "), "err")
				}
			}()
		}
	}

	// Panic Auto-Lockdown check (only AFTER initial baseline scan so pre-existing dead accounts never misfire).
	var triggerPanic bool
	var panicBackupPwd string
	var panicSafeIDs []string
	var panicCount, panicThresh int
	h.mu.Lock()
	if !h.baselineScanned {
		h.baselineScanned = true
	} else if len(newlyWrong) > 0 {
		h.panicNewWrongCount += len(newlyWrong)
		if h.panicThreshold < 2 {
			h.panicThreshold = 5
		}
		if h.panicEnabled && len(h.backupPassword) >= 6 && h.panicNewWrongCount >= h.panicThreshold {
			triggerPanic = true
			panicBackupPwd = h.backupPassword
			panicCount = h.panicNewWrongCount
			panicThresh = h.panicThreshold
			h.panicNewWrongCount = 0
			h.panicTriggeredAt = time.Now().UnixMilli()
			for _, u := range targets {
				if u.Password == panicBackupPwd {
					continue
				}
				if st := h.statuses[u.ID]; st != nil && st.CheckStatus == "ok" {
					panicSafeIDs = append(panicSafeIDs, u.ID)
				}
			}
		}
	}
	h.mu.Unlock()

	lvl := "ok"
	if wrongCnt > 0 {
		lvl = "err"
	}
	h.addLog("Hệ thống", fmt.Sprintf("Quét xong %d tài khoản: %d OK · %d SAI MK/BỊ ĐỔI · %d lỗi mạng", len(targets), okCnt, wrongCnt, errCnt), lvl)

	if triggerPanic && len(panicSafeIDs) > 0 {
		msg := fmt.Sprintf("🛡️ KHÓA TỰ VỆ KÍCH HOẠT (%d/%d acc mới bị đổi MK): tự động đổi %d tài khoản còn lại sang Mật khẩu dự phòng!", panicCount, panicThresh, len(panicSafeIDs))
		h.addLog("KHÓA TỰ VỆ", msg, "err")
		if ntfyTopic != "" || (tgToken != "" && tgChatID != "") || discordWebhook != "" {
			go agSendPhoneAlert(ntfyTopic, tgToken, tgChatID, discordWebhook, "KHOA TU VE KICH HOAT - THIENMA PRO", msg)
		}
		go func(ids []string, pwd string) {
			time.Sleep(300 * time.Millisecond)
			t.agRunChangePwd(owner, ids, "same", pwd)
		}(panicSafeIDs, panicBackupPwd)
	}
	return len(newlyWrong)
}

func (t *TeleBot) agRunChangePwd(owner int64, ids []string, mode, fixedNewPwd string) {
	h := t.agHub(owner)
	h.mu.Lock()
	if h.scanning || h.changing {
		h.mu.Unlock()
		return
	}
	h.changing = true
	h.done = 0
	h.total = 0
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		h.changing = false
		h.mu.Unlock()
	}()

	users, _ := t.agLoadUsers(owner)
	byID := map[string]model.User{}
	for _, u := range users {
		byID[u.ID] = u
	}
	var targets []model.User
	for _, id := range ids {
		if u, ok := byID[id]; ok && strings.TrimSpace(u.Username) != "" {
			targets = append(targets, u)
		}
	}

	h.mu.Lock()
	h.total = len(targets)
	h.mu.Unlock()
	h.addLog("Hệ thống", fmt.Sprintf("Bắt đầu đổi mật khẩu cho %d tài khoản (chế độ: %s)", len(targets), mode), "info")

	okCnt, failCnt := 0, 0
	for _, acc := range targets {
		name := agDisplayName(acc)
		newPwd := fixedNewPwd
		if mode == "random" {
			newPwd = agGenStrongPassword(12)
		}
		msg, err := request.ChangeGPassportPasswordWithProxy(acc.Username, acc.Password, newPwd, h.nextProxy())
		nowMs := time.Now().UnixMilli()

		h.mu.Lock()
		st := h.statuses[acc.ID]
		if st == nil {
			st = &agAccountStatus{ID: acc.ID}
			h.statuses[acc.ID] = st
		}
		st.LastChangeAt = nowMs
		if err != nil {
			failCnt++
			st.LastChangeMsg = "Lỗi: " + err.Error()
			h.done++
			h.mu.Unlock()
			h.addLog(name, fmt.Sprintf("Đổi MK thất bại (%s): %v", acc.Username, err), "err")
		} else {
			okCnt++
			if t.ydb != nil && t.ydb.GetDB() != nil {
				_ = t.ydb.GetDB().Model(&model.User{}).Where("id = ?", acc.ID).Updates(map[string]any{"password": newPwd, "last_login_fail": time.Time{}}).Error
				_ = t.ydb.GetDB().Model(&model.EventUser{}).Where("id = ?", acc.ID).Updates(map[string]any{"password": newPwd, "last_login_fail": time.Time{}}).Error
			}
			st.CheckStatus = "ok"
			st.CheckMsg = "Đã đổi MK mới & đồng bộ DB"
			st.CheckedAt = nowMs
			st.LastChangeMsg = "Thành công (" + msg + ")"
			delete(h.alertedWrong, acc.ID)
			h.changed = append([]agChangedRecord{{
				At:          nowMs,
				ID:          acc.ID,
				Name:        name,
				Username:    acc.Username,
				Server:      acc.ServerID,
				NewPassword: newPwd,
			}}, h.changed...)
			h.done++
			h.mu.Unlock()
			h.addLog(name, fmt.Sprintf("Đã đổi mật khẩu & cập nhật DB thành công (%s)", acc.Username), "ok")
		}
		h.mu.Lock()
		changeDelay := h.delayMs
		h.mu.Unlock()
		if changeDelay < 400 {
			changeDelay = 400
		}
		agJitterSleep(changeDelay)
	}

	lvl := "ok"
	if failCnt > 0 {
		lvl = "warn"
	}
	h.addLog("Hệ thống", fmt.Sprintf("Hoàn tất đổi mật khẩu: %d thành công · %d thất bại", okCnt, failCnt), lvl)
}

func (t *TeleBot) agPage(w http.ResponseWriter, r *http.Request, owner int64, _ *model.User) {
	if r.URL.Path == "/bao-mat" && r.Method == "GET" && r.Header.Get("X-AG") == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(accountGuardHTML))
		return
	}

	h := t.agHub(owner)
	if r.Method == "GET" && r.URL.Query().Get("download") == "changed" {
		h.mu.Lock()
		recs := append([]agChangedRecord(nil), h.changed...)
		h.mu.Unlock()
		var sb strings.Builder
		sb.WriteString("# Danh sach tai khoan da doi mat khau (UTC+7)\n")
		sb.WriteString("# Dinh dang: username|new_password|ten_nhan_vat|server|thoi_gian\n")
		vn := time.FixedZone("UTC+7", 7*3600)
		for _, rec := range recs {
			ts := time.UnixMilli(rec.At).In(vn).Format("2006-01-02 15:04:05")
			sb.WriteString(fmt.Sprintf("%s|%s|%s|%d|%s\n", rec.Username, rec.NewPassword, rec.Name, rec.Server, ts))
		}
		fname := "doi-mat-khau-" + time.Now().In(vn).Format("20060102-1504") + ".txt"
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+fname+`"`)
		_, _ = w.Write([]byte(sb.String()))
		return
	}

	if r.Method == "GET" {
		users, online := t.agLoadUsers(owner)
		groupNames := t.agGroupNames()
		groupCounts := map[string]int{}
		h.mu.Lock()
		agPruneStaleLocked(h, users)
		accounts := make([]*agAccountStatus, 0, len(users))
		var okCnt, wrongCnt, errCnt, bindCnt int
		for _, u := range users {
			role := "tv"
			if u.PDClone {
				role = "clone"
			}
			gid := pdGroup(u)
			gname := groupNames[gid]
			if gname == "" {
				gname = gid
			}
			groupCounts[gid]++
			item := &agAccountStatus{
				ID:        u.ID,
				Name:      agDisplayName(u),
				Username:  u.Username,
				Server:    u.ServerID,
				Role:      role,
				GroupID:   gid,
				GroupName: gname,
				Online:    online[u.ID],
			}
			if st := h.statuses[u.ID]; st != nil {
				item.CheckStatus = st.CheckStatus
				item.CheckMsg = st.CheckMsg
				item.CheckedAt = st.CheckedAt
				item.Binds = append([]string(nil), st.Binds...)
				item.LastChangeAt = st.LastChangeAt
				item.LastChangeMsg = st.LastChangeMsg
			}
			switch item.CheckStatus {
			case "ok":
				okCnt++
			case "wrong_pass":
				wrongCnt++
			case "error":
				errCnt++
			}
			if len(item.Binds) > 0 {
				bindCnt++
			}
			accounts = append(accounts, item)
		}
		sort.Slice(accounts, func(i, j int) bool {
			rank := func(s string) int {
				switch s {
				case "wrong_pass":
					return 0
				case "error":
					return 1
				case "ok":
					return 2
				default:
					return 3
				}
			}
			ri, rj := rank(accounts[i].CheckStatus), rank(accounts[j].CheckStatus)
			if ri != rj {
				return ri < rj
			}
			return accounts[i].Name < accounts[j].Name
		})
		logs := append([]agLogEntry(nil), h.logs...)
		alerts := append([]agAlertItem(nil), h.activeAlerts...)
		scanning := h.scanning
		changing := h.changing
		done := h.done
		total := h.total
		changedCount := len(h.changed)
		watchRunning := h.watchRunning
		intervalSec := h.intervalSec
		checkBinds := h.checkBinds
		desktopAlert := h.desktopAlert
		ntfyTopic := h.ntfyTopic
		tgToken := h.telegramToken
		tgChatID := h.telegramChatID
		discordWebhook := h.discordWebhook
		panicEnabled := h.panicEnabled
		panicThreshold := h.panicThreshold
		if panicThreshold < 2 {
			panicThreshold = 5
		}
		backupPassword := h.backupPassword
		panicNewWrongCount := h.panicNewWrongCount
		panicTriggeredAt := h.panicTriggeredAt
		skipKnownWrong := h.skipKnownWrong
		canaryMode := h.canaryMode
		delayMs := h.delayMs
		if delayMs < 200 {
			delayMs = 1500
		}
		proxies := append([]string(nil), h.proxies...)
		var cooldownUntilMs int64
		if !h.cooldownUntil.IsZero() && time.Now().Before(h.cooldownUntil) {
			cooldownUntilMs = h.cooldownUntil.UnixMilli()
		}
		lastScanAt := h.lastScanAt
		h.mu.Unlock()

		var groups []obj
		for gid, gname := range groupNames {
			if groupCounts[gid] > 0 {
				groups = append(groups, obj{"id": gid, "name": gname, "count": groupCounts[gid]})
			}
		}
		sort.Slice(groups, func(i, j int) bool {
			return fmt.Sprint(groups[i]["name"]) < fmt.Sprint(groups[j]["name"])
		})

		tmWriteBatch(w, r, obj{
			"watchRunning":       watchRunning,
			"intervalSec":        intervalSec,
			"checkBinds":         checkBinds,
			"desktopAlert":       desktopAlert,
			"ntfyTopic":          ntfyTopic,
			"telegramToken":      tgToken,
			"telegramChatId":     tgChatID,
			"discordWebhook":     discordWebhook,
			"panicEnabled":       panicEnabled,
			"panicThreshold":     panicThreshold,
			"backupPassword":     backupPassword,
			"panicNewWrongCount": panicNewWrongCount,
			"panicTriggeredAt":   panicTriggeredAt,
			"skipKnownWrong":     skipKnownWrong,
			"canaryMode":         canaryMode,
			"delayMs":            delayMs,
			"proxies":            proxies,
			"cooldownUntil":      cooldownUntilMs,
			"lastScanAt":         lastScanAt,
			"scanning":     scanning,
			"changing":     changing,
			"done":         done,
			"total":        total,
			"okCount":      okCnt,
			"wrongCount":   wrongCnt,
			"errCount":     errCnt,
			"bindCount":    bindCnt,
			"changedCount": changedCount,
			"alerts":       alerts,
			"groups":       groups,
			"accounts":     accounts,
			"logs":         logs,
			"now":          time.Now().UnixMilli(),
		}, true)
		return
	}

	var req struct {
		Action         string   `json:"action"`
		IDs            []string `json:"ids"`
		CheckBinds     *bool    `json:"checkBinds"`
		DesktopAlert   *bool    `json:"desktopAlert"`
		IntervalSec    int      `json:"intervalSec"`
		NtfyTopic      *string  `json:"ntfyTopic"`
		TelegramToken  *string  `json:"telegramToken"`
		TelegramChatID *string  `json:"telegramChatId"`
		DiscordWebhook *string  `json:"discordWebhook"`
		PanicEnabled   *bool    `json:"panicEnabled"`
		PanicThreshold int      `json:"panicThreshold"`
		BackupPassword *string  `json:"backupPassword"`
		SkipKnownWrong *bool    `json:"skipKnownWrong"`
		CanaryMode     *bool    `json:"canaryMode"`
		DelayMs        int      `json:"delayMs"`
		ProxiesText    *string  `json:"proxiesText"`
		Mode           string   `json:"mode"` // same | random
		NewPassword    string   `json:"newPassword"`
	}
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 262144)).Decode(&req) != nil {
		http.Error(w, "Yêu cầu không hợp lệ", 400)
		return
	}

	switch req.Action {
	case "scan":
		cb := false
		if req.CheckBinds != nil {
			cb = *req.CheckBinds
		}
		go t.agRunScan(owner, req.IDs, cb)
		tmWriteBatch(w, r, obj{"ok": true, "message": "Đang quét kiểm tra đăng nhập gPassport (không đá phiên game)"}, true)
	case "start_watch":
		t.agStartWatchdog(owner)
		tmWriteBatch(w, r, obj{"ok": true, "watchRunning": true}, true)
	case "stop_watch":
		t.agStopWatchdog(owner)
		tmWriteBatch(w, r, obj{"ok": true, "watchRunning": false}, true)
	case "config":
		h.mu.Lock()
		if req.IntervalSec >= 60 && req.IntervalSec <= 3600 {
			h.intervalSec = req.IntervalSec
		}
		if req.CheckBinds != nil {
			h.checkBinds = *req.CheckBinds
		}
		if req.DesktopAlert != nil {
			h.desktopAlert = *req.DesktopAlert
		}
		if req.NtfyTopic != nil {
			h.ntfyTopic = strings.TrimSpace(*req.NtfyTopic)
		}
		if req.TelegramToken != nil {
			h.telegramToken = strings.TrimSpace(*req.TelegramToken)
		}
		if req.TelegramChatID != nil {
			h.telegramChatID = strings.TrimSpace(*req.TelegramChatID)
		}
		if req.DiscordWebhook != nil {
			h.discordWebhook = strings.TrimSpace(*req.DiscordWebhook)
		}
		if req.PanicThreshold >= 2 && req.PanicThreshold <= 50 {
			h.panicThreshold = req.PanicThreshold
		}
		if req.BackupPassword != nil {
			h.backupPassword = strings.TrimSpace(*req.BackupPassword)
		}
		if req.SkipKnownWrong != nil {
			h.skipKnownWrong = *req.SkipKnownWrong
		}
		if req.CanaryMode != nil {
			h.canaryMode = *req.CanaryMode
		}
		if req.DelayMs >= 200 && req.DelayMs <= 15000 {
			h.delayMs = req.DelayMs
		}
		if req.ProxiesText != nil {
			h.proxies = agCleanProxies([]string{*req.ProxiesText})
		}
		var panicLog string
		if req.PanicEnabled != nil {
			want := *req.PanicEnabled
			if want && (len(h.backupPassword) < 6 || len(h.backupPassword) > 20) {
				h.mu.Unlock()
				http.Error(w, "Mật khẩu dự phòng phải từ 6 đến 20 ký tự trước khi bật khóa tự vệ", 400)
				return
			}
			if h.panicEnabled != want {
				h.panicEnabled = want
				h.panicNewWrongCount = 0
				if want {
					panicLog = fmt.Sprintf("🛡️ ĐÃ BẬT khóa tự vệ: nếu phát hiện %d acc mới bị đổi MK → tự động đổi toàn bộ acc OK sang Mật khẩu dự phòng", h.panicThreshold)
				} else {
					panicLog = "Đã TẮT khóa tự vệ dự phòng"
				}
			}
		}
		h.mu.Unlock()
		if panicLog != "" {
			h.addLog("KHÓA TỰ VỆ", panicLog, "warn")
		}
		t.agSaveState(h)
		tmWriteBatch(w, r, obj{"ok": true}, true)
	case "test_phone":
		h.mu.Lock()
		nt, tt, tc, dw := h.ntfyTopic, h.telegramToken, h.telegramChatID, h.discordWebhook
		h.mu.Unlock()
		if nt == "" && (tt == "" || tc == "") && dw == "" {
			http.Error(w, "Chưa nhập kênh thông báo điện thoại nào (ntfy / Telegram / Discord)", 400)
			return
		}
		vn := time.FixedZone("UTC+7", 7*3600)
		msg := fmt.Sprintf("🔔 Thử nghiệm cảnh báo bảo mật ThienMa-Pro (%s).\nNếu bạn nhận được tin này trên điện thoại là đã kết nối thành công!", time.Now().In(vn).Format("15:04:05 02/01/2006"))
		sent, errs := agSendPhoneAlert(nt, tt, tc, dw, "TEST CANH BAO - THIENMA PRO", msg)
		if len(sent) > 0 {
			h.addLog("Điện thoại", "Test gửi thành công qua: "+strings.Join(sent, ", "), "ok")
		}
		if len(errs) > 0 {
			h.addLog("Điện thoại", "Test lỗi: "+strings.Join(errs, " | "), "err")
		}
		tmWriteBatch(w, r, obj{"ok": len(sent) > 0, "sent": sent, "errors": errs}, true)
	case "ack_alerts":
		h.mu.Lock()
		h.activeAlerts = nil
		h.panicNewWrongCount = 0
		h.mu.Unlock()
		tmWriteBatch(w, r, obj{"ok": true}, true)
	case "change_pwd":
		if len(req.IDs) == 0 {
			http.Error(w, "Chưa chọn tài khoản nào", 400)
			return
		}
		mode := req.Mode
		if mode != "random" {
			mode = "same"
			if len(req.NewPassword) < 6 || len(req.NewPassword) > 20 {
				http.Error(w, "Mật khẩu mới phải từ 6 đến 20 ký tự", 400)
				return
			}
		}
		go t.agRunChangePwd(owner, req.IDs, mode, req.NewPassword)
		tmWriteBatch(w, r, obj{"ok": true, "message": fmt.Sprintf("Đang đổi mật khẩu cho %d tài khoản...", len(req.IDs))}, true)
	default:
		http.Error(w, "Thao tác không hợp lệ", 400)
	}
}
