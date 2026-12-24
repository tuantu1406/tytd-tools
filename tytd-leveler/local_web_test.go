package tytd_go

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"tytd_go/internal/db"
	"tytd_go/internal/model"
)

func newTestPersonalBot(t *testing.T) *TeleBot {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test_personal.dat")
	store, err := db.NewDB(dbPath, "")
	if err != nil {
		t.Fatalf("db.NewDB: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := store.GetDB().DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	tb := &TeleBot{
		ydb:           store,
		session:       sync.Map{},
		notiChan:      make(chan NotifyMGS, 64),
		autoStartChan: make(chan uint64, 64),
		PersonalMode:  true,
		LocalRootID:   1,
	}
	if _, err := tb.ensureLocalOwner(); err != nil {
		t.Fatalf("ensureLocalOwner: %v", err)
	}
	return tb
}

func TestLocalWeb_PersonalModeAndBulkImport(t *testing.T) {
	tb := newTestPersonalBot(t)
	h := tb.webRoutes()

	if got := tb.getMaxPlayers(); got < 10000 {
		t.Fatalf("PersonalMode getMaxPlayers = %d, want >= 10000", got)
	}

	// 1. Root page renders directly without Telegram auth or /web on.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Personal Multi-Account") {
		t.Fatalf("GET / missing Personal Multi-Account header")
	}
	if strings.Contains(rec.Body.String(), "telegram-web-app.js") {
		t.Fatalf("GET / should not include telegram-web-app.js in PersonalMode")
	}

	// 2. Bulk import multiple accounts (pipe, comma, space, comments, duplicates).
	form := url.Values{}
	form.Set("action", "bulk_add")
	form.Set("bulk_list", strings.Join([]string{
		"# comment line",
		"acc_one|pass1|101",
		"acc_two,pass2,102",
		"acc_three pass3 103",
		"acc_one|pass1|101", // duplicate -> skipped
		"bad_line_only_two|fields",
	}, "\n"))
	req = httptest.NewRequest(http.MethodPost, "/members", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /members bulk_add status = %d, want 303", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "3") {
		t.Fatalf("bulk_add redirect = %q, want 3 added", loc)
	}

	members, err := model.GetMembersByLeader(tb.ydb.GetDB(), "1")
	if err != nil {
		t.Fatalf("GetMembersByLeader: %v", err)
	}
	if len(members) != 3 {
		t.Fatalf("got %d members, want 3", len(members))
	}
	for _, m := range members {
		if m.VipLevel < 2 {
			t.Errorf("member %s VipLevel = %d, want >= 2", m.Username, m.VipLevel)
		}
	}

	// 3. Switch active account to the first imported member.
	target := members[0]
	swForm := url.Values{}
	swForm.Set("id", target.ID)
	swForm.Set("next", "/")
	req = httptest.NewRequest(http.MethodPost, "/switch_account", strings.NewReader(swForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /switch_account status = %d, want 303", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != localActiveCookie || cookies[0].Value != target.ID {
		t.Fatalf("switch_account cookie not set to %s: %+v", target.ID, cookies)
	}

	// 4. Dashboard now displays the switched member account.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / with switched cookie status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), target.Username) {
		t.Fatalf("GET / with switched cookie did not show username %q", target.Username)
	}

	// 5. /members still works under root leader even while viewing a member account.
	req = httptest.NewRequest(http.MethodGet, "/members", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /members with switched cookie status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "acc_two") {
		t.Fatalf("GET /members missing acc_two")
	}

	// 6. /account hides the VIP redeem card in PersonalMode.
	req = httptest.NewRequest(http.MethodGet, "/account", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /account status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Nạp mã VIP") {
		t.Fatalf("GET /account should hide VIP redeem card in PersonalMode")
	}

	// 7. Per-event Hub (/ev) and dedicated 345 TYLOO page (/ev/tyloo).
	req = httptest.NewRequest(http.MethodGet, "/ev", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ev status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Thần Khư Cấm Địa") || !strings.Contains(rec.Body.String(), "Nhật ký hoạt động") {
		t.Fatalf("GET /ev missing TYLOO card or live log panel")
	}

	// Toggle TYLOO auto ON for all accounts via POST /ev/tyloo.
	evForm := url.Values{}
	evForm.Set("action", "toggle_all_on")
	req = httptest.NewRequest(http.MethodPost, "/ev/tyloo", strings.NewReader(evForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /ev/tyloo toggle_all_on status = %d, want 303", rec.Code)
	}
	membersAfter, _ := model.GetMembersByLeader(tb.ydb.GetDB(), "1")
	for _, m := range membersAfter {
		if !m.AutoTyloo {
			t.Errorf("member %s AutoTyloo = false after toggle_all_on", m.Username)
		}
	}

	// GET /ev/tyloo renders the dedicated event page with all accounts.
	req = httptest.NewRequest(http.MethodGet, "/ev/tyloo", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ev/tyloo status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "acc_one") || !strings.Contains(rec.Body.String(), "Tắt Auto") {
		t.Fatalf("GET /ev/tyloo missing expected account row / enabled toggle")
	}

	// 8. Phase 2 dedicated pages (/ev/congthanh, /ev/tuthanh, /ev/thuongco, /ev/dainao, /ev/ngukhoi).
	for _, slug := range []string{"congthanh", "tuthanh", "thuongco", "dainao", "ngukhoi"} {
		f := url.Values{}
		f.Set("action", "toggle_all_on")
		req = httptest.NewRequest(http.MethodPost, "/ev/"+slug, strings.NewReader(f.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("POST /ev/%s toggle_all_on status = %d, want 303", slug, rec.Code)
		}
		req = httptest.NewRequest(http.MethodGet, "/ev/"+slug, nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Tắt Auto") {
			t.Fatalf("GET /ev/%s failed or missing enabled toggle (code=%d)", slug, rec.Code)
		}
	}
}

func TestPhase234AllEventsAndUseItem(t *testing.T) {
	tb := newTestPersonalBot(t)
	h := tb.webRoutes()

	// Add one member account to verify per-event toggles and UseItem flags.
	form := url.Values{}
	form.Set("action", "bulk_add")
	form.Set("bulk_list", "tester1|pw1|710076")
	req := httptest.NewRequest(http.MethodPost, "/members", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("bulk_add status = %d", rec.Code)
	}

	specs := allEventSpecs()
	if len(specs) < 54 {
		t.Fatalf("expected >= 54 dedicated event specs, got %d", len(specs))
	}

	// Verify EVERY dedicated /ev/<slug> page renders HTTP 200 and supports item controls.
	for _, sp := range specs {
		req = httptest.NewRequest(http.MethodGet, "/ev/"+sp.Slug, nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /ev/%s status = %d, want 200", sp.Slug, rec.Code)
		}
		body := rec.Body.String()
		switch sp.Slug {
		case "tyloo":
			if !strings.Contains(body, "Rút lui an toàn") || !strings.Contains(body, "Xả thể lực") || !strings.Contains(body, "Thông Thiên Tư Nam") {
				t.Fatalf("GET /ev/tyloo missing bespoke TYLOO controls")
			}
		case "tuthanh":
			if !strings.Contains(body, "Như Ý Bàn") || !strings.Contains(body, "Xả thể lực") || !strings.Contains(body, "Cướp hết") {
				t.Fatalf("GET /ev/tuthanh missing bespoke Monopoly controls")
			}
		case "ngukhoi":
			if !strings.Contains(body, "Khiêu chiến") || !strings.Contains(body, "Tối ưu Đồ") || !strings.Contains(body, "Phúc lợi &amp; Hỗ trợ đủ") {
				t.Fatalf("GET /ev/ngukhoi missing bespoke Puppet controls")
			}
		case "thuongdo":
			if !strings.Contains(body, "Làm NV Ngày (Huyền Tinh)") || !strings.Contains(body, "Bang khiêu chiến") || !strings.Contains(body, "Tăng tốc") {
				t.Fatalf("GET /ev/thuongdo missing bespoke SkyTrade controls")
			}
		case "chientruong", "thuongco":
			if !strings.Contains(body, "Phúc lợi &amp; Quà đủ") || !strings.Contains(body, "Chiếm LĐ Thấp→Cao") || !strings.Contains(body, "Công thành / Lên Xe") || !strings.Contains(body, "Dùng Chuông") {
				t.Fatalf("GET /ev/%s missing bespoke WarSeason controls", sp.Slug)
			}
		case "dainao":
			if !strings.Contains(body, "Khiêu chiến") || !strings.Contains(body, "Quét nhanh") || !strings.Contains(body, "Dùng bình") {
				t.Fatalf("GET /ev/dainao missing bespoke HeavenBattle controls")
			}
		case "congthanh":
			if !strings.Contains(body, "Công thành") || !strings.Contains(body, "Xây thành (Linh Thạch)") || !strings.Contains(body, "Triệu hồi Thần Long") {
				t.Fatalf("GET /ev/congthanh missing bespoke UnionAreaWar controls")
			}
		case "taydu":
			if !strings.Contains(body, "Chỉ chạy Chính Tuyến") || !strings.Contains(body, "Chỉ chạy Ảo Cảnh") || !strings.Contains(body, "Dưỡng thành nhanh") {
				t.Fatalf("GET /ev/taydu missing bespoke XiYou controls")
			}
		case "peakduel":
			if !strings.Contains(body, "Vạn Minh Tranh Phong") || !strings.Contains(body, "Làm NV Cơ Bản") || !strings.Contains(body, "Nhận Điểm") {
				t.Fatalf("GET /ev/peakduel missing bespoke PeakDuel controls")
			}
		case "tiencanh":
			if !strings.Contains(body, "Tiên Cảnh Vị Ương") || !strings.Contains(body, "Chiến Trường Vân Khuyết") || !strings.Contains(body, "Hương Ngưng Thần Quy Nguyên") {
				t.Fatalf("GET /ev/tiencanh missing bespoke WeYound controls")
			}
		case "loandaulinhthu":
			if !strings.Contains(body, "Loạn Đấu Linh Thú") || !strings.Contains(body, "Nâng cấp Top 3 Thú") || !strings.Contains(body, "Thảo Phạt Bang") {
				t.Fatalf("GET /ev/loandaulinhthu missing bespoke PetsFight controls")
			}
		default:
			if !strings.Contains(body, "use_item_all") || !strings.Contains(body, "Dùng ngay") {
				t.Fatalf("GET /ev/%s missing UseItem control", sp.Slug)
			}
		}
	}

	// Verify bespoke /ev/tyloo strategy save persists TylooConfigJSON.
	tyForm := url.Values{}
	tyForm.Set("action", "save_strategy_all")
	tyForm.Set("safe_escape_floor", "15")
	tyForm.Set("min_soul_pct", "25")
	tyForm.Set("retreat_when_bag_full", "on")
	tyForm.Set("retreat_when_no_stamina", "on")
	tyForm.Set("use_stamina_item", "on")
	tyForm.Set("use_look_item", "on")
	tyForm.Set("auto_donate_liquid", "on")
	tyForm.Set("auto_slave_assist", "on")
	tyForm.Set("auto_blessing", "on")
	tyForm.Set("buy_jade_packs", "on")
	req = httptest.NewRequest(http.MethodPost, "/ev/tyloo", strings.NewReader(tyForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /ev/tyloo save_strategy_all status = %d, want 303", rec.Code)
	}
	msTy, _ := model.GetMembersByLeader(tb.ydb.GetDB(), "1")
	tyCfg := msTy[0].GetTylooConfig()
	if tyCfg.SafeEscapeFloor != 15 || tyCfg.MinSoulPct != 25 || !tyCfg.RetreatWhenBagFull || !tyCfg.RetreatWhenNoStamina || tyCfg.UseStaminaItem || tyCfg.UseLookItem || !tyCfg.BuyJadePacks {
		t.Fatalf("TylooConfig not persisted properly (Permanent Item-Ban must force UseStaminaItem=false, UseLookItem=false): %+v", tyCfg)
	}

	// Verify event 61 (hoivandao) was removed and returns 404.
	req = httptest.NewRequest(http.MethodGet, "/ev/hoivandao", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /ev/hoivandao status = %d, want 404 (removed)", rec.Code)
	}

	// Confirm removed event 343 (toanchau) returns 404.
	req = httptest.NewRequest(http.MethodGet, "/ev/toanchau", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /ev/toanchau status = %d, want 404 (removed)", rec.Code)
	}

	// Verify bespoke UIs for 131 (tuthanh), 321 (ngukhoi), 150 (thuongdo).
	for _, tc := range []struct {
		slug string
		want string
	}{
		{"tuthanh", "Như Ý Bàn"},
		{"ngukhoi", "Khiêu chiến"},
		{"thuongdo", "Bang khiêu chiến"},
	} {
		req = httptest.NewRequest(http.MethodGet, "/ev/"+tc.slug, nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("GET /ev/%s status=%d missing %q", tc.slug, rec.Code, tc.want)
		}
	}

	// Save WarSeason (175) strategy & verify EventConfigsJSON persistence.
	wsForm := url.Values{}
	wsForm.Set("action", "save_strategy_all")
	wsForm.Set("target_city_id", "12009")
	wsForm.Set("auto_revive_prop_num", "3")
	wsForm.Set("auto_sign_worship", "on")
	wsForm.Set("use_challenge_item", "on")
	wsForm.Set("auto_apply_delegate", "on")
	wsForm.Set("auto_revive_open", "on")
	req = httptest.NewRequest(http.MethodPost, "/ev/chientruong", strings.NewReader(wsForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /ev/chientruong save_strategy_all status = %d, want 303", rec.Code)
	}
	msW, _ := model.GetMembersByLeader(tb.ydb.GetDB(), "1")
	wCfg := defaultWarSeasonConfig()
	msW[0].LoadEventConfig("chientruong", &wCfg)
	if wCfg.TargetCityID != 12009 || wCfg.AutoRevivePropNum != 3 || wCfg.UseChallengeItem || !wCfg.AutoApplyDelegate || !wCfg.AutoReviveOpen {
		t.Fatalf("WarSeasonConfig not persisted properly (Permanent Item-Ban must force UseChallengeItem=false): %+v", wCfg)
	}

	// Verify Phase 3 & Phase 4 persist both Auto and UseItem in SQLite EventFlagsJSON.
	for _, slug := range []string{"daihoicauca", "bodytrial", "fishing", "staratlas"} {
		for _, act := range []string{"toggle_all_on", "toggle_item_all_on"} {
			f := url.Values{}
			f.Set("action", act)
			req = httptest.NewRequest(http.MethodPost, "/ev/"+slug, strings.NewReader(f.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("POST /ev/%s %s status = %d", slug, act, rec.Code)
			}
		}
	}
	members, err := model.GetMembersByLeader(tb.ydb.GetDB(), "1")
	if err != nil || len(members) != 1 {
		t.Fatalf("GetMembersByLeader: %v len=%d", err, len(members))
	}
	for _, slug := range []string{"daihoicauca", "bodytrial", "fishing", "staratlas"} {
		ef := members[0].GetEventFlag(slug)
		if !ef.Auto || !ef.UseItem {
			t.Errorf("slug %s flags = %+v, want Auto=true UseItem=true", slug, ef)
		}
	}
}

func TestPuppetForgePriorityAndMonopolyMatch3(t *testing.T) {
	p := &Player{}
	st := p.mpEnsure()
	st.puppetEquipMeta = map[int32]PuppetEquipMeta{
		101: {ID: 101, Quality: 5, Chara: 1001}, // appearance-changing equip
		102: {ID: 102, Quality: 6, Chara: 1002}, // appearance-changing equip, higher quality
		201: {ID: 201, Quality: 9, Chara: 0},    // non-appearance equip with higher quality
	}
	equips := []PuppetEquipInfo{
		{ID: 1, EquipID: 201, Quality: 9, EquipLevel: 50, XLine: 1, YLine: 1},
		{ID: 2, EquipID: 101, Quality: 5, EquipLevel: 40, XLine: 1, YLine: 2},
		{ID: 3, EquipID: 102, Quality: 6, EquipLevel: 20, XLine: 2, YLine: 1},
		{ID: 4, EquipID: 102, Quality: 6, EquipLevel: 35, XLine: 2, YLine: 2},
	}
	best, ok := p.selectBestForgeEquip(equips, "appearance_quality_level")
	if !ok || best.ID != 4 {
		t.Fatalf("selectBestForgeEquip(high level) = %+v, want ID=4 (appearance->quality->level)", best)
	}
	bestLow, ok := p.selectBestForgeEquip(equips, "appearance_low_level")
	if !ok || bestLow.ID != 3 {
		t.Fatalf("selectBestForgeEquip(low level) = %+v, want ID=3 (appearance->quality->low level)", bestLow)
	}
}
