package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed ui.html
var uiHTML string

type regConfig struct {
	DelayMs int      `json:"delayMs"`
	Proxies []string `json:"proxies"`
}

type createdRecord struct {
	At       int64  `json:"at"`
	Username string `json:"username"`
	Password string `json:"password"`
	Proxy    string `json:"proxy"`
	Status   string `json:"status"` // ok | err
	Message  string `json:"message"`
}

type logItem struct {
	At      int64  `json:"at"`
	Account string `json:"account"`
	Message string `json:"message"`
	Level   string `json:"level"` // info | ok | warn | err
}

type regApp struct {
	mu          sync.Mutex
	cfgPath     string
	outTxtPath  string
	cfg         regConfig
	proxyCursor int
	running     bool
	cancel      context.CancelFunc
	done        int
	total       int
	okCount     int
	failCount   int
	records     []createdRecord
	logs        []logItem
}

func newRegApp(workDir string) *regApp {
	app := &regApp{
		cfgPath:    filepath.Join(workDir, "reg_config.json"),
		outTxtPath: filepath.Join(workDir, "accounts_created.txt"),
		cfg: regConfig{
			DelayMs: 2000,
		},
	}
	app.loadConfig()
	return app
}

func (a *regApp) loadConfig() {
	raw, err := os.ReadFile(a.cfgPath)
	if err != nil || len(raw) == 0 {
		return
	}
	var c regConfig
	if json.Unmarshal(raw, &c) == nil {
		if c.DelayMs >= 300 && c.DelayMs <= 30000 {
			a.cfg.DelayMs = c.DelayMs
		}
		a.cfg.Proxies = cleanLines(c.Proxies)
	}
}

func (a *regApp) saveConfig() {
	a.mu.Lock()
	b, err := json.MarshalIndent(a.cfg, "", "  ")
	a.mu.Unlock()
	if err != nil {
		return
	}
	tmp := a.cfgPath + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		_ = os.Rename(tmp, a.cfgPath)
	}
}

func (a *regApp) addLog(acc, msg, level string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logs = append([]logItem{{
		At:      time.Now().UnixMilli(),
		Account: acc,
		Message: msg,
		Level:   level,
	}}, a.logs...)
	if len(a.logs) > 300 {
		a.logs = a.logs[:300]
	}
}

func (a *regApp) nextProxy() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.cfg.Proxies) == 0 {
		return ""
	}
	p := a.cfg.Proxies[a.proxyCursor%len(a.cfg.Proxies)]
	a.proxyCursor++
	return p
}

func cleanLines(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, block := range in {
		for _, line := range strings.Split(block, "\n") {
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

func genRandomString(n int, charset string) string {
	buf := make([]byte, n)
	for i := 0; i < n; i++ {
		v, err := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		if err != nil {
			buf[i] = charset[0]
		} else {
			buf[i] = charset[v.Int64()]
		}
	}
	return string(buf)
}

func genStrongPwd(n int) string {
	if n < 8 {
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
		if v, err := rand.Int(rand.Reader, big.NewInt(int64(i+1))); err == nil {
			j := int(v.Int64())
			buf[i], buf[j] = buf[j], buf[i]
		}
	}
	return string(buf)
}

type regJob struct {
	Username string
	Password string
}

type startReq struct {
	NameMode  string `json:"nameMode"`  // seq | rand | list
	Prefix    string `json:"prefix"`    // for seq / rand
	StartNum  int    `json:"startNum"`  // for seq
	Count     int    `json:"count"`     // for seq / rand
	ListText  string `json:"listText"`  // for list (username or username|password per line)
	PwdMode   string `json:"pwdMode"`   // same | random
	FixedPwd  string `json:"fixedPwd"`  // for same
}

func buildJobs(req startReq) ([]regJob, error) {
	pwdFor := func(explicit string) (string, error) {
		if explicit != "" {
			if err := validatePassword(explicit); err != nil {
				return "", err
			}
			return explicit, nil
		}
		if req.PwdMode == "random" {
			return genStrongPwd(12), nil
		}
		if err := validatePassword(req.FixedPwd); err != nil {
			return "", err
		}
		return req.FixedPwd, nil
	}

	var jobs []regJob
	switch req.NameMode {
	case "list":
		lines := cleanLines([]string{req.ListText})
		if len(lines) == 0 {
			return nil, fmt.Errorf("danh sách tài khoản đang trống")
		}
		for _, line := range lines {
			u, p, hasPipe := strings.Cut(line, "|")
			u = strings.TrimSpace(u)
			p = strings.TrimSpace(p)
			if err := validateUsername(u); err != nil {
				return nil, err
			}
			if !hasPipe {
				p = ""
			}
			pw, err := pwdFor(p)
			if err != nil {
				return nil, err
			}
			jobs = append(jobs, regJob{Username: u, Password: pw})
		}
	case "rand":
		prefix := strings.TrimSpace(req.Prefix)
		if req.Count < 1 || req.Count > 500 {
			return nil, fmt.Errorf("số lượng phải từ 1 đến 500")
		}
		for i := 0; i < req.Count; i++ {
			sufLen := 6
			if len(prefix) < 4 {
				sufLen = 8
			}
			u := prefix + genRandomString(sufLen, "abcdefghjkmnpqrstuvwxyz23456789")
			if err := validateUsername(u); err != nil {
				return nil, err
			}
			pw, err := pwdFor("")
			if err != nil {
				return nil, err
			}
			jobs = append(jobs, regJob{Username: u, Password: pw})
		}
	default: // seq
		prefix := strings.TrimSpace(req.Prefix)
		if prefix == "" {
			return nil, fmt.Errorf("hãy nhập tiền tố tên tài khoản (vd: beeclone)")
		}
		if req.Count < 1 || req.Count > 500 {
			return nil, fmt.Errorf("số lượng phải từ 1 đến 500")
		}
		start := req.StartNum
		if start < 0 {
			start = 1
		}
		for i := 0; i < req.Count; i++ {
			u := fmt.Sprintf("%s%d", prefix, start+i)
			if err := validateUsername(u); err != nil {
				return nil, err
			}
			pw, err := pwdFor("")
			if err != nil {
				return nil, err
			}
			jobs = append(jobs, regJob{Username: u, Password: pw})
		}
	}
	return jobs, nil
}

func (a *regApp) appendToFile(rec createdRecord) {
	vn := time.FixedZone("UTC+7", 7*3600)
	ts := time.UnixMilli(rec.At).In(vn).Format("2006-01-02 15:04:05")
	line := fmt.Sprintf("%s|%s|%s|%s\n", rec.Username, rec.Password, ts, rec.Proxy)
	f, err := os.OpenFile(a.outTxtPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line)
}

func (a *regApp) startBatch(jobs []regJob) error {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return fmt.Errorf("đang chạy 1 lô tạo tài khoản rồi, hãy đợi hoặc bấm Dừng")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.running = true
	a.cancel = cancel
	a.done = 0
	a.total = len(jobs)
	a.okCount = 0
	a.failCount = 0
	delayMs := a.cfg.DelayMs
	proxyCnt := len(a.cfg.Proxies)
	a.mu.Unlock()

	a.addLog("Hệ thống", fmt.Sprintf("Bắt đầu tạo %d tài khoản (giãn cách %dms + jitter · %d proxy)", len(jobs), delayMs, proxyCnt), "info")

	go func() {
		defer func() {
			a.mu.Lock()
			a.running = false
			a.cancel = nil
			a.mu.Unlock()
		}()
		consecRL := 0
		for i, job := range jobs {
			select {
			case <-ctx.Done():
				a.addLog("Hệ thống", "Đã dừng theo yêu cầu người dùng", "warn")
				return
			default:
			}
			proxy := a.nextProxy()
			res := registerGPassport(job.Username, job.Password, proxy)
			nowMs := time.Now().UnixMilli()
			rec := createdRecord{
				At:       nowMs,
				Username: job.Username,
				Password: job.Password,
				Proxy:    proxy,
				Message:  res.Message,
			}
			if res.Success {
				rec.Status = "ok"
				consecRL = 0
				a.appendToFile(rec)
				a.mu.Lock()
				a.okCount++
				a.done++
				a.records = append([]createdRecord{rec}, a.records...)
				a.mu.Unlock()
				a.addLog(job.Username, "Tạo tài khoản thành công (đã lưu accounts_created.txt)", "ok")
			} else {
				rec.Status = "err"
				a.mu.Lock()
				a.failCount++
				a.done++
				a.records = append([]createdRecord{rec}, a.records...)
				a.mu.Unlock()
				a.addLog(job.Username, "Thất bại: "+res.Message, "err")
				if res.RateLimited {
					consecRL++
					if consecRL >= 3 {
						a.addLog("Chống chặn IP", "⏸ Tự phanh dừng lô tạo acc (gặp 3 lỗi giới hạn tốc độ / mạng liên tiếp) để bảo vệ IP!", "err")
						return
					}
				} else {
					consecRL = 0
				}
			}
			if i < len(jobs)-1 {
				extra := 0
				if half := delayMs / 2; half > 0 {
					if v, err := rand.Int(rand.Reader, big.NewInt(int64(half+1))); err == nil {
						extra = int(v.Int64())
					}
				}
				select {
				case <-ctx.Done():
					a.addLog("Hệ thống", "Đã dừng theo yêu cầu người dùng", "warn")
					return
				case <-time.After(time.Duration(delayMs+extra) * time.Millisecond):
				}
			}
		}
		a.mu.Lock()
		okC, failC := a.okCount, a.failCount
		a.mu.Unlock()
		a.addLog("Hệ thống", fmt.Sprintf("Hoàn tất lô tạo tài khoản: %d thành công · %d thất bại", okC, failC), "ok")
	}()
	return nil
}

func (a *regApp) stopBatch() {
	a.mu.Lock()
	cancel := a.cancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *regApp) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(uiHTML))
}

func (a *regApp) handleAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" && r.URL.Query().Get("download") == "txt" {
		a.mu.Lock()
		recs := append([]createdRecord(nil), a.records...)
		a.mu.Unlock()
		var sb strings.Builder
		sb.WriteString("# Tai khoan Funtap da tao thanh cong (username|password)\n")
		for i := len(recs) - 1; i >= 0; i-- {
			if recs[i].Status == "ok" {
				sb.WriteString(recs[i].Username + "|" + recs[i].Password + "\n")
			}
		}
		vn := time.FixedZone("UTC+7", 7*3600)
		fname := "funtap-accounts-" + time.Now().In(vn).Format("20060102-1504") + ".txt"
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+fname+`"`)
		_, _ = w.Write([]byte(sb.String()))
		return
	}

	if r.Method == "GET" {
		a.mu.Lock()
		resp := map[string]any{
			"running":    a.running,
			"done":       a.done,
			"total":      a.total,
			"okCount":    a.okCount,
			"failCount":  a.failCount,
			"delayMs":    a.cfg.DelayMs,
			"proxies":    a.cfg.Proxies,
			"outTxtPath": a.outTxtPath,
			"records":    a.records,
			"logs":       a.logs,
		}
		a.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", 405)
		return
	}

	var req struct {
		Action      string   `json:"action"`
		DelayMs     int      `json:"delayMs"`
		ProxiesText *string  `json:"proxiesText"`
		Start       startReq `json:"start"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 524288)).Decode(&req) != nil {
		http.Error(w, "Yêu cầu không hợp lệ", 400)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch req.Action {
	case "config":
		a.mu.Lock()
		if req.DelayMs >= 300 && req.DelayMs <= 30000 {
			a.cfg.DelayMs = req.DelayMs
		}
		if req.ProxiesText != nil {
			a.cfg.Proxies = cleanLines([]string{*req.ProxiesText})
		}
		a.mu.Unlock()
		a.saveConfig()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	case "start":
		jobs, err := buildJobs(req.Start)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := a.startBatch(jobs); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "count": len(jobs)})
	case "stop":
		a.stopBatch()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	case "clear":
		a.mu.Lock()
		a.records = nil
		a.logs = nil
		a.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	default:
		http.Error(w, "Thao tác không hợp lệ", 400)
	}
}

func openBrowser(u string) {
	if runtime.GOOS == "windows" {
		_ = exec.Command("cmd", "/c", "start", "", u).Start()
	}
}

func main() {
	port := flag.String("port", "8099", "local listen port")
	noBrowser := flag.Bool("no-browser", false, "do not auto-open browser")
	flag.Parse()

	workDir := "."
	if exe, err := os.Executable(); err == nil {
		workDir = filepath.Dir(exe)
	}
	app := newRegApp(workDir)

	mux := http.NewServeMux()
	mux.HandleFunc("/", app.handleIndex)
	mux.HandleFunc("/api", app.handleAPI)

	bind := "127.0.0.1:" + strings.TrimPrefix(strings.TrimSpace(*port), ":")
	urlStr := "http://" + bind
	log.Printf("============================================================")
	log.Printf(" TYTD Reg Tool — Tạo tài khoản Funtap độc lập")
	log.Printf(" Mở trình duyệt tại: %s", urlStr)
	log.Printf(" File lưu tự động : %s", app.outTxtPath)
	log.Printf("============================================================")
	if !*noBrowser {
		go func() {
			time.Sleep(600 * time.Millisecond)
			openBrowser(urlStr)
		}()
	}
	if err := http.ListenAndServe(bind, mux); err != nil {
		log.Fatalf("Lỗi chạy server: %v", err)
	}
}
