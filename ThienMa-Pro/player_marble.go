package tytd_go

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

// 343 Toàn Châu Bảo Cảnh (MARBLE_REBATE) — bespoke engine & UI.
// Verified against event_wiki/sk_toan_chau_bao_canh.md & live 710076 21003 config:
//   - 234301 (0003933d -> 85fd): MarbleDrawReq{activityId=1, times=2} (times: 1, 5, 10)
//   - 234302 (0003933e -> 85fe): MarbleSelectHitRewardReq
//   - 234304 (00039340 -> 8600): MarbleReceiveMarbleRewardReq{activityId=1, left=2(bool), rewardIdList=3}

const (
	marbleActivityType = 343

	MARBLE_DRAW_CMD     = "0003933d" // 234301
	MARBLE_SELECT_CMD   = "0003933e" // 234302
	MARBLE_RECEIVE_CMD  = "00039340" // 234304
	SERVER_MARBLE_DRAW  = "85fd"
	SERVER_MARBLE_RECV  = "8600"
)

type MarbleConfig struct {
	DrawMultiplier    int  `json:"draw_multiplier"`     // 1, 5, or 10
	MaxDrawsPerCycle  int  `json:"max_draws_per_cycle"` // 1..20
	AutoClaimStarLoop bool `json:"auto_claim_star_loop"`
	BuyJadePacks      bool `json:"buy_jade_packs"`
}

func defaultMarbleConfig() MarbleConfig {
	return MarbleConfig{
		DrawMultiplier:    1,
		MaxDrawsPerCycle:  5,
		AutoClaimStarLoop: true,
		BuyJadePacks:      true,
	}
}

type MarbleSnapshot struct {
	Synced        bool
	HitLeftCount  int32
	HitRightCount int32
	LastReward    string
	LastSyncStr   string
}

type marbleState struct {
	mu            sync.Mutex
	seats         map[string]chan []byte
	hitLeftCount  int32
	hitRightCount int32
	lastReward    string
	lastSync      time.Time
}

func (p *Player) marbleEnsure() *marbleState {
	p.MarbleMu.Lock()
	defer p.MarbleMu.Unlock()
	if p.Marble == nil {
		p.Marble = &marbleState{seats: map[string]chan []byte{}}
	}
	return p.Marble
}

func (p *Player) marbleDeliverFrame(msgType string, data []byte) {
	st := p.marbleEnsure()
	cp := make([]byte, len(data))
	copy(cp, data)
	st.mu.Lock()
	ch := st.seats[msgType]
	st.mu.Unlock()
	if ch != nil {
		select {
		case ch <- cp:
		default:
		}
	}
}

func (p *Player) marbleRoundTrip(cmdHex, respHex string, payload []byte, timeout time.Duration) ([]byte, error) {
	st := p.marbleEnsure()
	ch := make(chan []byte, 1)
	st.mu.Lock()
	st.seats[respHex] = ch
	st.mu.Unlock()
	defer func() {
		st.mu.Lock()
		if st.seats[respHex] == ch {
			delete(st.seats, respHex)
		}
		st.mu.Unlock()
	}()
	p.write(pack.Pack(cmdHex, payload, p.UID))
	select {
	case b := <-ch:
		return b, nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("marble timeout %s", respHex)
	case <-p.ctx.Done():
		return nil, p.ctx.Err()
	}
}

func (st *marbleState) parseDrawResp(b []byte) (int32, string) {
	var ret int32 = -1
	var reward string
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ret, reward
			}
			ret = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return ret, reward
			}
			reward = s
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return ret, reward
			}
			st.mu.Lock()
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					if sn == 1 {
						st.hitLeftCount = int32(v)
					} else if sn == 2 {
						st.hitRightCount = int32(v)
					}
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			st.lastSync = time.Now()
			st.mu.Unlock()
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return ret, reward
			}
			b = b[m:]
		}
	}
	if reward != "" {
		st.mu.Lock()
		st.lastReward = reward
		st.mu.Unlock()
	}
	return ret, reward
}

func (p *Player) MarbleSnapshotOf() MarbleSnapshot {
	st := p.marbleEnsure()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.lastSync.IsZero() {
		return MarbleSnapshot{}
	}
	return MarbleSnapshot{
		Synced:        true,
		HitLeftCount:  st.hitLeftCount,
		HitRightCount: st.hitRightCount,
		LastReward:    st.lastReward,
		LastSyncStr:   st.lastSync.In(ictZone).Format("15:04:05"),
	}
}

// MarbleDraw fires 234301 with exact multiplier (1, 5, or 10).
func (p *Player) MarbleDraw(times int32) string {
	aid, ok := p.activeIDForType(marbleActivityType)
	if !ok {
		return "Toàn Châu Bảo Cảnh (343) chưa mở"
	}
	if times != 1 && times != 5 && times != 10 {
		times = 1
	}
	req := tylooReqUseItem(aid, times) // field 1 = activityId, field 2 = times
	raw, err := p.marbleRoundTrip(MARBLE_DRAW_CMD, SERVER_MARBLE_DRAW, req, 5*time.Second)
	if err != nil {
		return "Bắn bi: timeout"
	}
	ret, _ := p.marbleEnsure().parseDrawResp(raw)
	if ret != 0 {
		return fmt.Sprintf("Bắn bi ×%d: server từ chối (ret=%d — có thể hết bi hoặc chưa mở khóa hệ số)", times, ret)
	}
	s := p.MarbleSnapshotOf()
	return fmt.Sprintf("Đã bắn bi ×%d! (Chạm Trái: %d · Phải: %d)", times, s.HitLeftCount, s.HitRightCount)
}

// MarbleClaimStarLoop sends 234304 for Left (left=true) or Right (left=false) star loop.
func (p *Player) MarbleClaimStarLoop(left bool) string {
	aid, ok := p.activeIDForType(marbleActivityType)
	if !ok {
		return "Toàn Châu Bảo Cảnh (343) chưa mở"
	}
	b := pwVarintField(nil, 1, uint64(aid))
	if left {
		b = pwVarintField(b, 2, 1)
	} else {
		b = pwVarintField(b, 2, 0)
	}
	raw, err := p.marbleRoundTrip(MARBLE_RECEIVE_CMD, SERVER_MARBLE_RECV, b, 4*time.Second)
	if err != nil {
		return "Nhận thưởng Vòng Sao: timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 2)
	side := "Phải"
	if left {
		side = "Trái"
	}
	if ret != 0 {
		return fmt.Sprintf("Vòng Sao %s: chưa có mốc nhận (ret=%d)", side, ret)
	}
	return fmt.Sprintf("Đã nhận thưởng Vòng Sao %s!", side)
}

// MarbleRunWelfare claims Left + Right star loop rewards + 21003 Shop & Milestones.
func (p *Player) MarbleRunWelfare(buyJade bool) string {
	aid, ok := p.activeIDForType(marbleActivityType)
	if !ok {
		return "Toàn Châu Bảo Cảnh (343) chưa mở"
	}
	_ = p.MarbleClaimStarLoop(true)
	_ = p.MarbleClaimStarLoop(false)
	b, c := p.GenericActivityWelfareWithItem(aid, buyJade)
	return fmt.Sprintf("Welfare Bắn Bi xong (shop %d, mốc %d)", b, c)
}

// ---- Bespoke /ev/toanchau Web Handler --------------------------------------

func (t *TeleBot) webMarblePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webMarbleAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/toanchau", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, marbleActivityType, 0)

	sharedCfg := defaultMarbleConfig()
	if len(accs) > 0 {
		accs[0].LoadEventConfig("toanchau", &sharedCfg)
	}

	type accRow struct {
		U      model.User
		Online bool
		AutoOn bool
		Snap   MarbleSnapshot
	}
	var rows []accRow
	onlineN, autoN := 0, 0
	for _, a := range accs {
		var p *Player
		var snap MarbleSnapshot
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					p = pl
					onlineN++
					snap = pl.MarbleSnapshotOf()
				}
			}
		}
		ef := a.GetEventFlag("toanchau")
		if ef.Auto {
			autoN++
		}
		rows = append(rows, accRow{U: a, Online: p != nil, AutoOn: ef.Auto, Snap: snap})
	}
	t.webRender(w, r, "ev_marble", chatID, u, webCSRFOf(r), map[string]any{
		"Open":    open,
		"Window":  win,
		"Cfg":     sharedCfg,
		"Rows":    rows,
		"OnlineN": onlineN,
		"AutoN":   autoN,
		"TotalN":  len(rows),
	})
}

func (t *TeleBot) webMarbleAction(r *http.Request, chatID int64, leaderID string) string {
	d := t.ydb.GetDB()
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	times, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("times")))
	if times != 1 && times != 5 && times != 10 {
		times = 1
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

	forAll := func(label string, fn func(pl *Player, a model.User) string) string {
		n := 0
		for _, a := range accs {
			pl, _ := getOnline(a.ID)
			if pl == nil {
				continue
			}
			n++
			go func(p *Player, u model.User) {
				t.pushNotify(chatID, u.Username+" (Bắn Bi): "+fn(p, u))
			}(pl, a)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", label, n)
	}

	switch act {
	case "save_strategy_all":
		mult, _ := strconv.Atoi(r.FormValue("draw_multiplier"))
		if mult != 1 && mult != 5 && mult != 10 {
			mult = 1
		}
		maxD, _ := strconv.Atoi(r.FormValue("max_draws_per_cycle"))
		if maxD < 1 {
			maxD = 1
		}
		if maxD > 20 {
			maxD = 20
		}
		cfg := MarbleConfig{
			DrawMultiplier:    mult,
			MaxDrawsPerCycle:  maxD,
			AutoClaimStarLoop: r.FormValue("auto_claim_star_loop") == "on",
			BuyJadePacks:      r.FormValue("buy_jade_packs") == "on",
		}
		for i := range accs {
			accs[i].SaveEventConfig("toanchau", cfg)
			accs[i].SetEventFlag("toanchau", func(f *model.EventFlag) { f.UseItem = cfg.BuyJadePacks })
			_ = model.CreateUser(d, &accs[i])
		}
		return fmt.Sprintf("Đã lưu chiến lược Bắn Bi (hệ số ×%d, tối đa %d phát/đợt) cho %d tài khoản", mult, maxD, len(accs))

	case "toggle_all_on", "toggle_all_off":
		on := act == "toggle_all_on"
		for i := range accs {
			t.setEventToggleForAccount("toanchau", &accs[i], on)
		}
		if on {
			return fmt.Sprintf("Đã BẬT Auto Bắn Bi cho %d tài khoản", len(accs))
		}
		return fmt.Sprintf("Đã TẮT Auto Bắn Bi cho %d tài khoản", len(accs))

	case "toggle_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		on := r.FormValue("on") == "1"
		t.setEventToggleForAccount("toanchau", a, on)
		return "Đã cập nhật Auto Bắn Bi cho " + a.Username

	case "draw_all":
		return forAll(fmt.Sprintf("bắn bi ×%d", times), func(p *Player, _ model.User) string { return p.MarbleDraw(int32(times)) })
	case "claim_left_all":
		return forAll("nhận Vòng Sao Trái", func(p *Player, _ model.User) string { return p.MarbleClaimStarLoop(true) })
	case "claim_right_all":
		return forAll("nhận Vòng Sao Phải", func(p *Player, _ model.User) string { return p.MarbleClaimStarLoop(false) })
	case "welfare_all":
		return forAll("chạy Welfare Bắn Bi", func(p *Player, u model.User) string {
			cfg := defaultMarbleConfig()
			u.LoadEventConfig("toanchau", &cfg)
			return p.MarbleRunWelfare(cfg.BuyJadePacks)
		})

	case "draw_one", "claim_left_one", "claim_right_one", "welfare_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		go func() {
			var res string
			switch act {
			case "draw_one":
				res = pl.MarbleDraw(int32(times))
			case "claim_left_one":
				res = pl.MarbleClaimStarLoop(true)
			case "claim_right_one":
				res = pl.MarbleClaimStarLoop(false)
			case "welfare_one":
				cfg := defaultMarbleConfig()
				a.LoadEventConfig("toanchau", &cfg)
				res = pl.MarbleRunWelfare(cfg.BuyJadePacks)
			}
			t.pushNotify(chatID, a.Username+" (Bắn Bi): "+res)
		}()
		return "Đã gửi lệnh cho " + a.Username + "…"
	}
	return "!!thao tác không hợp lệ"
}
