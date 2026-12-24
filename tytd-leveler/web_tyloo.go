package tytd_go

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"tytd_go/internal/model"
)

// webTylooPage renders the bespoke /ev/tyloo management UI tailored to
// 345 Thần Khư Cấm Địa's real gameplay mechanics and 21003 config.
func (t *TeleBot) webTylooPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webTylooAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/tyloo", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, tylooActivityType, 0)

	// Shared strategy preview: read from first account (or default).
	sharedCfg := model.DefaultTylooConfig()
	if len(accs) > 0 {
		sharedCfg = accs[0].GetTylooConfig()
	}

	type accRow struct {
		U       model.User
		Online  bool
		AutoOn  bool
		Cfg     model.TylooConfig
		Snap    TylooSnapshot
	}
	var rows []accRow
	onlineN, autoN := 0, 0
	for _, a := range accs {
		var p *Player
		var snap TylooSnapshot
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					p = pl
					onlineN++
					snap = pl.TylooSnapshotOf()
				}
			}
		}
		if a.AutoTyloo {
			autoN++
		}
		rows = append(rows, accRow{
			U:      a,
			Online: p != nil,
			AutoOn: a.AutoTyloo,
			Cfg:    a.GetTylooConfig(),
			Snap:   snap,
		})
	}

	t.webRender(w, r, "ev_tyloo", chatID, u, webCSRFOf(r), map[string]any{
		"Open":       open,
		"Window":     win,
		"Cfg":        sharedCfg,
		"Rows":       rows,
		"OnlineN":    onlineN,
		"AutoN":      autoN,
		"TotalN":     len(rows),
		"SafeFloors": []int{0, 3, 5, 8, 10, 13, 15, 18, 20, 25, 30, 40, 50},
	})
}

func (t *TeleBot) webTylooAction(r *http.Request, chatID int64, leaderID string) string {
	d := t.ydb.GetDB()
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	count, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
	if count <= 0 {
		count = 1
	}

	getOnline := func(idStr string) (*Player, *model.User) {
		for i := range accs {
			if accs[i].ID == idStr {
				id, _ := strconv.ParseInt(idStr, 10, 64)
				if v, ok := t.session.Load(id); ok {
					if pl, ok := v.(*Player); ok && pl.Running {
						return pl, &accs[i]
					}
				}
				return nil, &accs[i]
			}
		}
		return nil, nil
	}

	forAllOnline := func(label string, fn func(pl *Player, un string) string) string {
		n := 0
		for _, a := range accs {
			pl, _ := getOnline(a.ID)
			if pl == nil {
				continue
			}
			n++
			go func(p *Player, un string) {
				res := fn(p, un)
				t.pushNotify(chatID, un+" (TYLOO): "+res)
			}(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", label, n)
	}

	switch act {
	case "save_strategy_all":
		safeFloor, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("safe_escape_floor")))
		minSoul, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("min_soul_pct")))
		if minSoul < 0 {
			minSoul = 0
		}
		if minSoul > 95 {
			minSoul = 95
		}
		cfg := model.TylooConfig{
			SafeEscapeFloor:      safeFloor,
			MinSoulPct:           minSoul,
			RetreatWhenBagFull:   r.FormValue("retreat_when_bag_full") == "on",
			RetreatWhenNoStamina: r.FormValue("retreat_when_no_stamina") == "on",
			UseStaminaItem:       false,
			UseLookItem:          false,
			AutoDonateLiquid:     r.FormValue("auto_donate_liquid") == "on",
			AutoSlaveAssist:      r.FormValue("auto_slave_assist") == "on",
			AutoBlessing:         r.FormValue("auto_blessing") == "on",
			BuyJadePacks:         r.FormValue("buy_jade_packs") == "on",
		}
		for i := range accs {
			accs[i].SetTylooConfig(cfg)
			accs[i].SetEventFlag("tyloo", func(f *model.EventFlag) { f.UseItem = cfg.UseStaminaItem })
			_ = model.CreateUser(d, &accs[i])
			if pl, _ := getOnline(accs[i].ID); pl != nil {
				pl.SetTylooCfg(cfg)
				pl.SetSingleEventFlag("tyloo", func(f *model.EventFlag) { f.UseItem = cfg.UseStaminaItem })
			}
		}
		return fmt.Sprintf("Đã lưu chiến lược TYLOO (rút lui tầng %d, linh lực <%d%%) cho %d tài khoản", safeFloor, minSoul, len(accs))

	case "toggle_all_on", "toggle_all_off":
		on := act == "toggle_all_on"
		for i := range accs {
			t.setEventToggleForAccount("tyloo", &accs[i], on)
		}
		if on {
			return fmt.Sprintf("Đã BẬT Auto TYLOO cho %d tài khoản", len(accs))
		}
		return fmt.Sprintf("Đã TẮT Auto TYLOO cho %d tài khoản", len(accs))

	case "toggle_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		on := r.FormValue("on") == "1"
		t.setEventToggleForAccount("tyloo", a, on)
		if on {
			return "Đã BẬT Auto TYLOO cho " + a.Username
		}
		return "Đã TẮT Auto TYLOO cho " + a.Username

	case "sync_all":
		return forAllOnline("đồng bộ TYLOO", func(p *Player, _ string) string { return p.TylooSync() })
	case "explore_all":
		return forAllOnline("thám hiểm TYLOO", func(p *Player, _ string) string { return p.TylooExploreBatch() })
	case "next_floor_all":
		return forAllOnline("xuống tầng kế", func(p *Player, _ string) string { return p.TylooNextFloor() })
	case "retreat_all":
		return forAllOnline("rút lui an toàn", func(p *Player, _ string) string { return p.TylooRetreat() })
	case "missions_all":
		return forAllOnline("làm nhiệm vụ & nhận thành tựu TYLOO", func(p *Player, _ string) string { return p.DoEventDailyMissions(tylooActivityType) })
	case "welfare_all":
		return forAllOnline("chạy đủ Welfare TYLOO", func(p *Player, _ string) string { return p.TylooRunWelfare() })
	case "revolt_rescue_all":
		return forAllOnline("phản kháng & giải cứu đồng minh", func(p *Player, _ string) string { return p.TylooSlaveRevoltAndRescue() })
	case "revolt_all":
		return forAllOnline("phản kháng & cầu cứu", func(p *Player, _ string) string { return p.TylooSlaveRevoltAndHelp() })
	case "rescue_all":
		return forAllOnline("giải cứu đồng minh", func(p *Player, _ string) string { return p.TylooRescueAllies() })
	case "use_stamina_all":
		return forAllOnline(fmt.Sprintf("dùng Hoàn Linh Tiên Lộ ×%d", count), func(p *Player, _ string) string { return p.TylooUseItem(int32(count)) })
	case "use_look_all":
		return forAllOnline(fmt.Sprintf("dùng Thông Thiên Tư Nam ×%d", count), func(p *Player, _ string) string { return p.TylooUseLookItem(int32(count)) })
	case "donate_liquid_all":
		itemID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("item_id")))
		return forAllOnline("phát Thụy Thú Ngọc bang", func(p *Player, _ string) string { return p.TylooDonateLiquid(int32(itemID), 1) })

	case "sync_one", "explore_one", "next_floor_one", "retreat_one", "welfare_one", "revolt_one", "rescue_one", "use_stamina_one", "use_look_one", "donate_liquid_one":
		pl, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		if pl == nil {
			return "!!" + a.Username + " chưa online"
		}
		itemID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("item_id")))
		go func() {
			var res string
			switch act {
			case "sync_one":
				res = pl.TylooSync()
			case "explore_one":
				res = pl.TylooExploreBatch()
			case "next_floor_one":
				res = pl.TylooNextFloor()
			case "retreat_one":
				res = pl.TylooRetreat()
			case "welfare_one":
				res = pl.TylooRunWelfare()
			case "revolt_one":
				res = pl.TylooSlaveRevoltAndHelp()
			case "rescue_one":
				res = pl.TylooRescueAllies()
			case "use_stamina_one":
				res = pl.TylooUseItem(int32(count))
			case "use_look_one":
				res = pl.TylooUseLookItem(int32(count))
			case "donate_liquid_one":
				res = pl.TylooDonateLiquid(int32(itemID), 1)
			}
			t.pushNotify(chatID, a.Username+" (TYLOO): "+res)
		}()
		return "Đã gửi lệnh cho " + a.Username + "…"

	case "login_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		id, _ := strconv.ParseInt(a.ID, 10, 64)
		t.stopPlayerForChatID(id)
		if t.startPlayerLogin(id, func(string) {}) {
			return "Đang đăng nhập " + a.Username + "…"
		}
		return "!!không đăng nhập được " + a.Username

	case "logout_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		id, _ := strconv.ParseInt(a.ID, 10, 64)
		if t.stopPlayerForChatID(id) {
			return "Đã đăng xuất " + a.Username
		}
		return "!!" + a.Username + " đang offline"
	}
	return "!!thao tác không hợp lệ"
}
