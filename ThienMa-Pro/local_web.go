package tytd_go

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/db"
	"tytd_go/internal/model"
)

const localActiveCookie = "tytd_active_acc"

// webAccountItem describes one selectable account in the personal multi-account
// header switcher.
type webAccountItem struct {
	ID         string
	Label      string
	Username   string
	IngameName string
	ServerID   int
	Running    bool
	IsRoot     bool
}

func (t *TeleBot) localRootID() int64 {
	if t.LocalRootID > 0 {
		return t.LocalRootID
	}
	return 1
}

// ensureLocalOwner guarantees the root local account exists with full leader
// privileges and permanent VIP level 2 (no expiration).
func (t *TeleBot) ensureLocalOwner() (*model.User, error) {
	d := t.ydb.GetDB()
	rootID := strconv.FormatInt(t.localRootID(), 10)
	u, err := model.GetUser(d, rootID)
	if err != nil {
		u = &model.User{
			ID:             rootID,
			VipLevel:       2,
			VipExpireAt:    time.Date(2099, 12, 31, 23, 59, 59, 0, time.UTC),
			MinBottleLevel: 2,
			MinPeachLevel:  4,
			MinLuuLyLevel:  6,
			AutoLogin:      false,
			AutoMouse:      true,
			AutoGather:     true,
			IsLeader:       true,
		}
		if err := model.CreateUser(d, u); err != nil {
			return nil, err
		}
		return u, nil
	}
	dirty := false
	if !u.IsLeader {
		u.IsLeader = true
		dirty = true
	}
	if u.VipLevel < 2 {
		u.VipLevel = 2
		dirty = true
	}
	if u.VipExpireAt.Before(time.Now().AddDate(10, 0, 0)) {
		u.VipExpireAt = time.Date(2099, 12, 31, 23, 59, 59, 0, time.UTC)
		dirty = true
	}
	if dirty {
		_ = model.CreateUser(d, u)
	}
	return u, nil
}

// localActiveAccount resolves the currently selected account from the browser
// cookie (falling back to the root owner account).
func (t *TeleBot) localActiveAccount(r *http.Request) (int64, *model.User) {
	rootID := t.localRootID()
	rootIDStr := strconv.FormatInt(rootID, 10)
	if c, err := r.Cookie(localActiveCookie); err == nil && c.Value != "" {
		wantID := strings.TrimSpace(c.Value)
		if id, err := strconv.ParseInt(wantID, 10, 64); err == nil {
			if u, err := model.GetUser(t.ydb.GetDB(), wantID); err == nil {
				if u.ID == rootIDStr || u.LeaderID == rootIDStr {
					return id, u
				}
			}
		}
	}
	u, err := t.ensureLocalOwner()
	if err != nil {
		return rootID, &model.User{ID: rootIDStr, IsLeader: true, VipLevel: 2}
	}
	return rootID, u
}

// localAccountList returns the root account followed by all managed member
// accounts so the UI header switcher can jump between them in one click.
func (t *TeleBot) localAccountList() []webAccountItem {
	if t.ydb == nil {
		return nil
	}
	d := t.ydb.GetDB()
	rootID := t.localRootID()
	rootIDStr := strconv.FormatInt(rootID, 10)

	var items []webAccountItem
	addItem := func(u model.User, isRoot bool) {
		running := false
		if id, err := strconv.ParseInt(u.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				running = sessionRunning(v)
			}
		}
		label := u.IngameName
		if label == "" {
			label = u.Username
		}
		if label == "" {
			if isRoot {
				label = "Tài khoản chính (chưa cấu hình)"
			} else {
				label = "Acc #" + u.ID
			}
		} else if u.ServerID > 0 {
			label = fmt.Sprintf("%s (sv %d)", label, u.ServerID)
		}
		items = append(items, webAccountItem{
			ID:         u.ID,
			Label:      label,
			Username:   u.Username,
			IngameName: u.IngameName,
			ServerID:   u.ServerID,
			Running:    running,
			IsRoot:     isRoot,
		})
	}

	if root, err := t.ensureLocalOwner(); err == nil && root != nil {
		addItem(*root, true)
	}
	if members, err := model.GetMembersByLeader(d, rootIDStr); err == nil {
		for _, m := range members {
			addItem(m, false)
		}
	}
	return items
}

// webSwitchAccount handles POST/GET /switch_account to switch which account
// the Dashboard, Account, Settings, and Schedules pages control.
func (t *TeleBot) webSwitchAccount(w http.ResponseWriter, r *http.Request) {
	if !t.PersonalMode {
		http.NotFound(w, r)
		return
	}
	wantID := strings.TrimSpace(r.FormValue("id"))
	next := strings.TrimSpace(r.FormValue("next"))
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		next = "/"
	}
	rootIDStr := strconv.FormatInt(t.localRootID(), 10)
	if wantID != "" {
		if u, err := model.GetUser(t.ydb.GetDB(), wantID); err == nil && (u.ID == rootIDStr || u.LeaderID == rootIDStr) {
			http.SetCookie(w, &http.Cookie{
				Name:     localActiveCookie,
				Value:    u.ID,
				Path:     "/",
				MaxAge:   30 * 24 * 3600,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			})
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// RunLocalWeb launches the bot in standalone personal mode: local Web UI only,
// no Telegram Bot dependency, no VIP/ban/auth gates, and unlimited accounts.
func (t *TeleBot) RunLocalWeb(bindAddr, dbPath string) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	t.PersonalMode = true
	t.LocalRootID = t.localRootID()
	t.session = sync.Map{}
	t.notiChan = make(chan NotifyMGS, 1024)
	t.autoStartChan = make(chan uint64, 1024)

	// No profiling listener in local mode.

	if dbPath == "" {
		dbPath = "./data.dat"
	}
	var err error
	t.ydb, err = db.NewDB(dbPath, getDK())
	if err != nil {
		log.Fatalf("[local] lỗi mở database %s: %v", dbPath, err)
	}
	d := t.ydb.GetDB()
	if t.Debug {
		t.ydb.SetDebugMode(true)
	}

	if _, err := t.ensureLocalOwner(); err != nil {
		log.Fatalf("[local] lỗi khởi tạo tài khoản gốc: %v", err)
	}

	// Ensure web UI is enabled and global clan-triggered auto-login stays OFF by default
	// so accounts ONLY log in when the owner explicitly clicks Login/Run (or sets a schedule).
	_ = model.SetConfig(d, model.ConfigKeyWebEnabled, "true")
	_ = model.SetConfig(d, model.ConfigKeyAutoLogin, "false")

	// Drain notifications to logs + browser SSE toasts (no Telegram needed).
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-t.notiChan:
				log.Printf("[notify] (acc %d) %s", msg.ChatID, msg.MSG)
				webSSEHub.broadcast("notify", map[string]string{"text": msg.MSG})
			}
		}
	}()

	// Daily schedules (chuot / login / logout).
	t.startChuotScheduler()

	// Clan-triggered auto-login loop (no VIP / ban / max-player gates).
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case gameUID := <-t.autoStartChan:
				autoLoginConfig, err := model.GetConfig(d, model.ConfigKeyAutoLogin)
				if err != nil || autoLoginConfig == nil || autoLoginConfig.Value != "true" {
					continue
				}
				go func(gUID uint64) {
					u, want := model.UserForAutoLogin(d, gUID)
					if !want {
						return
					}
					realUID, err := strconv.ParseInt(u.ID, 10, 64)
					if err != nil {
						return
					}
					if _, ok := t.session.Load(realUID); ok {
						return
					}
					if !u.LastLoginFail.IsZero() && time.Since(u.LastLoginFail) < 3*time.Minute {
						return
					}
					t.startPlayerLogin(realUID, func(text string) {
						t.pushNotify(realUID, u.Username+": "+text)
					})
				}(gameUID)
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()

	if envBind := strings.TrimSpace(os.Getenv("WEB_PORT")); envBind != "" {
		if !strings.Contains(envBind, ":") {
			bindAddr = "127.0.0.1:" + envBind
		} else {
			bindAddr = envBind
		}
	}
	if bindAddr == "" {
		bindAddr = "127.0.0.1:8080"
	}

	pass := strings.TrimSpace(t.WebPass)
	if pass == "" {
		pass = strings.TrimSpace(os.Getenv("WEB_PASS"))
	}
	handler := t.webRoutes()
	if pass != "" {
		want := []byte(pass)
		base := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, gotPass, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(gotPass), want) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="TYTD Auto Bot"`)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			base.ServeHTTP(w, r)
		})
	}

	srv := &http.Server{
		Addr:              bindAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		log.Println("[local] đang tắt server...")
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
	}()

	displayURL := bindAddr
	if strings.HasPrefix(displayURL, ":") {
		displayURL = "127.0.0.1" + displayURL
	}
	log.Printf("============================================================")
	log.Printf(" TYTD Auto Bot — Chế độ cá nhân (Đa tài khoản · Web cục bộ)")
	log.Printf(" Mở trình duyệt tại: http://%s", displayURL)
	log.Printf(" Database: %s", dbPath)
	log.Printf("============================================================")

	if dbPath != "" {
		t.ecStatePath = filepath.Join(filepath.Dir(dbPath), "elixir_comp_config.json")
		t.agStatePath = filepath.Join(filepath.Dir(dbPath), "account_guard_config.json")
	}
	go t.ecAutoResume(ctx)
	go t.agAutoResume(ctx)

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("[local] lỗi khởi chạy web server: %v", err)
	}
}
