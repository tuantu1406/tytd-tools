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
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

// Tây Du Phục Ma (XiYou — activityType = 311) extended growth, welfare & dedicated /ev/taydu UI.
const (
	xiyouActivityType = int32(311)

	XIYOU_WEAR_EQUIP_CMD    = "000386bf" // 231103 -> 797f
	XIYOU_RESOLVE_EQUIP_CMD = "000386c0" // 231104 -> 7980
	XIYOU_BRESS_UP_CMD      = "000386ca" // 231114 -> 798a
	XIYOU_BRESS_SPEED_CMD   = "000386cb" // 231115 -> 798b
	XIYOU_GET_UNDEAL_CMD    = "000386d4" // 231124 -> 7994
	XIYOU_REALM_UP_CMD      = "000386d5" // 231125 -> 7995
	XIYOU_SIGN_CMD          = "000386da" // 231130 -> 799a
	XIYOU_TAKE_REWARD_CMD   = "000386dc" // 231132 -> 799c
	XIYOU_RUNIC_ALL_UP_CMD  = "000386dd" // 231133 -> 799d

	SERVER_XIYOU_WEAR_EQUIP  = "797f"
	SERVER_XIYOU_BRESS_UP    = "798a"
	SERVER_XIYOU_BRESS_SPEED = "798b"
	SERVER_XIYOU_GET_UNDEAL  = "7994"
	SERVER_XIYOU_REALM_UP    = "7995"
	SERVER_XIYOU_SIGN        = "799a"
	SERVER_XIYOU_TAKE_REWARD = "799c"
	SERVER_XIYOU_RUNIC_ALL_UP = "799d"
)

type XiYouSnapshot struct {
	Synced       bool
	ActID        int32
	Progress     int32
	Realm        int32
	Power        string
	SecretID     int32
	Ginseng      int64
	LowSamMode   bool
	MainOn       bool
	SecretOn     bool
	MainParked   bool
	SecretParked bool
}

var xiyouUpgradeMu sync.Map // *Player -> *sync.Mutex

func (p *Player) xiyouUpgLock() *sync.Mutex {
	if v, ok := xiyouUpgradeMu.Load(p); ok {
		return v.(*sync.Mutex)
	}
	m := &sync.Mutex{}
	actual, _ := xiyouUpgradeMu.LoadOrStore(p, m)
	return actual.(*sync.Mutex)
}

func (p *Player) XiYouSnapshotOf() XiYouSnapshot {
	actID := p.xiyou.actID.Load()
	pw, _ := p.xiyou.power.Load().(string)
	prog := p.xiyou.progress.Load()
	return XiYouSnapshot{
		Synced:       actID > 0 || prog > 0,
		ActID:        actID,
		Progress:     prog,
		Realm:        p.xiyou.realm.Load(),
		Power:        pw,
		SecretID:     p.xiyou.secID.Load(),
		Ginseng:      p.xiyou.ginseng.Load(),
		LowSamMode:   p.xiyou.lowSamMode.Load(),
		MainOn:       p.Xiyou && !p.xiyou.mainDisabled.Load(),
		SecretOn:     p.Xiyou && !p.xiyou.secretDisabled.Load(),
		MainParked:   p.xiyou.mainStopped.Load() || p.xiyou.bossWall.Load() > 0,
		SecretParked: p.xiyou.secStopped.Load() || p.xiyou.secParked.Load(),
	}
}

func (p *Player) xiyouResolveActID() int32 {
	if id := p.xiyou.actID.Load(); id > 0 {
		return id
	}
	if id := p.xiyouFindActivity(); id > 0 {
		p.xiyou.actID.Store(id)
		return id
	}
	if id, ok := p.activeIDForType(xiyouActivityType); ok && id > 0 {
		p.xiyou.actID.Store(id)
		return id
	}
	return 0
}

// XiYouSync refreshes XiYouPlayerDataInfo (231116) for the UI snapshot.
func (p *Player) XiYouSync() string {
	aid := p.xiyouResolveActID()
	if aid <= 0 {
		return "Tây Du Phục Ma chưa mở"
	}
	body, _ := pb.Marshal(&proto.XiYouPlayerDataInfoReq{ActivityId: aid})
	p.write(pack.Pack(XIYOU_DATA_INFO_CMD, body, p.UID))
	time.Sleep(1200 * time.Millisecond)
	s := p.XiYouSnapshotOf()
	return fmt.Sprintf("Ải %d · Cảnh giới %d · Lực %s · Ảo Cảnh %d", s.Progress, s.Realm, s.Power, s.SecretID)
}

func (p *Player) xiyouAutoUpgradeQuiet(aid int32) {
	mu := p.xiyouUpgLock()
	if !mu.TryLock() {
		return
	}
	defer mu.Unlock()
	_ = p.xiyouUpgradeCore(aid)
}

// XiYouAutoUpgrade runs a complete free growth pass:
//  1. Fetch undealt equipment (231124): wear upgrades (231103 isResolve=true) or dissolve weaker drops (231104) for Pha Lê Mệnh Cách.
//  2. Upgrade Đạo Vận (231114) + free AD speed-up (231115, isUseADTime=true — NEVER spends Bảo Liên Cầu Đạo).
//  3. Breakthrough Cảnh Giới (231125).
//  4. Upgrade all Đạo Văn (231133).
func (p *Player) XiYouAutoUpgrade() string {
	aid := p.xiyouResolveActID()
	if aid <= 0 {
		return "Tây Du Phục Ma chưa mở"
	}
	mu := p.xiyouUpgLock()
	mu.Lock()
	defer mu.Unlock()
	return p.xiyouUpgradeCore(aid)
}

func (p *Player) xiyouUpgradeCore(aid int32) string {
	reqAct := tylooReqActID(aid)
	worn, dissolved := 0, 0

	// 1. Fetch undealt equipment (XiYouGetUnDealEquipmentReq{activityId})
	if raw, err := p.dailyRoundTrip(XIYOU_GET_UNDEAL_CMD, SERVER_XIYOU_GET_UNDEAL, reqAct, 4*time.Second); err == nil {
		// Parse repeated equipment entries (field 2 bytes -> id=1 int64)
		var ids []int64
		b := raw
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if num == 2 && typ == protowire.BytesType {
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				if eid, _ := tylooExtractFieldBytes(sub, 1); eid > 0 {
					ids = append(ids, int64(eid))
				}
			} else {
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
		var toResolve []int64
		for _, eid := range ids {
			// Try wearing with isResolve=true (auto-dissolves replaced slot item); if server rejects, add to dissolve batch.
			wReq := tylooReqActID(aid)
			wReq = pwVarintField(wReq, 2, uint64(eid))
			wReq = pwVarintField(wReq, 3, 1) // isResolve = true
			wRaw, err := p.dailyRoundTrip(XIYOU_WEAR_EQUIP_CMD, SERVER_XIYOU_WEAR_EQUIP, wReq, 3*time.Second)
			if err == nil {
				if ret, _ := tylooExtractFieldBytes(wRaw, 1); ret == 0 {
					worn++
					continue
				}
			}
			toResolve = append(toResolve, eid)
		}
		if len(toResolve) > 0 {
			rReq := tylooReqActID(aid)
			for _, eid := range toResolve {
				rReq = pwVarintField(rReq, 2, uint64(eid))
			}
			p.write(pack.Pack(XIYOU_RESOLVE_EQUIP_CMD, rReq, p.UID))
			dissolved = len(toResolve)
		}
	}

	// 2. Upgrade Đạo Vận (231114) + free AD speed-up (231115, speedUpType=1, isUseADTime=true, NEVER uses Bảo Liên Cầu Đạo)
	bressUp := 0
	if raw, err := p.dailyRoundTrip(XIYOU_BRESS_UP_CMD, SERVER_XIYOU_BRESS_UP, reqAct, 3*time.Second); err == nil {
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
			bressUp++
		}
	}
	adReq := tylooReqActID(aid)
	adReq = pwVarintField(adReq, 2, 1) // speedUpType = 1 (AD)
	adReq = pwVarintField(adReq, 4, 1) // isUseADTime = true
	_, _ = p.dailyRoundTrip(XIYOU_BRESS_SPEED_CMD, SERVER_XIYOU_BRESS_SPEED, adReq, 2*time.Second)

	// 3. Breakthrough Cảnh Giới (231125)
	realmUp := 0
	for i := 0; i < 3; i++ {
		raw, err := p.dailyRoundTrip(XIYOU_REALM_UP_CMD, SERVER_XIYOU_REALM_UP, reqAct, 3*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		realmUp++
		time.Sleep(200 * time.Millisecond)
	}

	// 4. Upgrade all Đạo Văn (231133)
	runicUp := 0
	if raw, err := p.dailyRoundTrip(XIYOU_RUNIC_ALL_UP_CMD, SERVER_XIYOU_RUNIC_ALL_UP, reqAct, 3*time.Second); err == nil {
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
			runicUp++
		}
	}

	return fmt.Sprintf("Dưỡng thành: mặc %d · tách %d · Đạo Vận +%d · Độ Kiếp +%d · Đạo Văn +%d",
		worn, dissolved, bressUp, realmUp, runicUp)
}

// XiYouRunWelfare claims sign-in (231130), milestone take-rewards (231132),
// achievements/token & Free/AD/Jade packs (21003/21005).
func (p *Player) XiYouRunWelfare() string {
	aid := p.xiyouResolveActID()
	if aid <= 0 {
		return "Tây Du Phục Ma chưa mở"
	}
	// 1. Sign-in reward (231130) & TakeReward types 1..4 (231132)
	_, _ = p.dailyRoundTrip(XIYOU_SIGN_CMD, SERVER_XIYOU_SIGN, tylooReqActID(aid), 3*time.Second)
	for tp := int32(1); tp <= 4; tp++ {
		req := tylooReqActID(aid)
		req = pwVarintField(req, 2, uint64(tp))
		_, _ = p.dailyRoundTrip(XIYOU_TAKE_REWARD_CMD, SERVER_XIYOU_TAKE_REWARD, req, 2*time.Second)
	}
	// 2. Generic 21003 Free/AD/Jade packs + Blind Achievements/Token sweep
	bought, claimed := p.phase2RunGeneric21003(xiyouActivityType, aid)
	claimed += p.BlindSweepAchievementsAndRanks(aid, nil)
	return fmt.Sprintf("Phúc lợi Tây Du xong (gói Free/Ngọc %d · mốc/thành tựu %d)", bought, claimed)
}

// ---- Web Page & Actions (/ev/taydu) ----------------------------------------

func (t *TeleBot) webXiYouPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webXiYouAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/taydu", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, xiyouActivityType, 0)
	type row struct {
		U      model.User
		Online bool
		Snap   XiYouSnapshot
	}
	var rows []row
	onN, mainN, secN := 0, 0, 0
	for _, a := range accs {
		var pl *Player
		var snap XiYouSnapshot
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					pl = p
					onN++
					snap = p.XiYouSnapshotOf()
					if snap.MainOn {
						mainN++
					}
					if snap.SecretOn {
						secN++
					}
				}
			}
		}
		rows = append(rows, row{U: a, Online: pl != nil, Snap: snap})
	}
	t.webRender(w, r, "ev_taydu", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Rows": rows,
		"OnlineN": onN, "MainN": mainN, "SecN": secN, "TotalN": len(rows),
	})
}

func (t *TeleBot) webXiYouAction(r *http.Request, chatID int64, leaderID string) string {
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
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
	forAll := func(lbl string, fn func(*Player) string) string {
		n := 0
		for _, a := range accs {
			pl, _ := getOnline(a.ID)
			if pl == nil {
				continue
			}
			n++
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Tây Du): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}
	setMode := func(p *Player, mainOn, secOn bool) {
		if mainOn || secOn {
			armXiyou(p)
			p.xiyou.mainDisabled.Store(!mainOn)
			p.xiyou.secretDisabled.Store(!secOn)
		} else {
			p.Xiyou = false
		}
	}

	switch act {
	case "start_both_all":
		n := 0
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				armXiyou(pl)
				n++
			}
		}
		return fmt.Sprintf("Đã BẬT Chính Tuyến + Ảo Cảnh cho %d acc online", n)
	case "stop_all":
		n := 0
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				pl.Xiyou = false
				n++
			}
		}
		return fmt.Sprintf("Đã TẮT Tây Du cho %d acc online", n)
	case "only_main_all":
		n := 0
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				setMode(pl, true, false)
				n++
			}
		}
		return fmt.Sprintf("Đã BẬT riêng Ải Chính Tuyến cho %d acc online", n)
	case "only_secret_all":
		n := 0
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				setMode(pl, false, true)
				n++
			}
		}
		return fmt.Sprintf("Đã BẬT riêng Ảo Cảnh cho %d acc online", n)
	case "sync_all":
		return forAll("đồng bộ Tây Du", func(p *Player) string { return p.XiYouSync() })
	case "upgrade_all":
		return forAll("dưỡng thành nhanh (Mặc/Tách đồ · Đạo Vận · Độ Kiếp · Đạo Văn)", func(p *Player) string { return p.XiYouAutoUpgrade() })
	case "sim_boss_all":
		return forAll("mô phỏng & tối ưu bộ vượt Boss (đa nhân)", func(p *Player) string { return p.XiYouSimulateAndOptimizeBoss() })
	case "toggle_lowsam_all":
		anyOff := false
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil && !pl.xiyou.lowSamMode.Load() {
				anyOff = true
				break
			}
		}
		n := 0
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				pl.xiyou.lowSamMode.Store(anyOff)
				n++
			}
		}
		if anyOff {
			return fmt.Sprintf("Đã BẬT chế độ tiết kiệm 1 sâm/nhịp cho %d acc online", n)
		}
		return fmt.Sprintf("Đã TẮT ép 1 sâm/nhịp (về tự động 5/1 sâm) cho %d acc online", n)
	case "welfare_all":
		return forAll("nhận phúc lợi & gói Free/Ngọc Tây Du", func(p *Player) string { return p.XiYouRunWelfare() })
	case "toggle_main_one", "toggle_secret_one", "upgrade_one", "sim_boss_one", "toggle_lowsam_one", "welfare_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		switch act {
		case "toggle_main_one":
			s := pl.XiYouSnapshotOf()
			setMode(pl, !s.MainOn, s.SecretOn)
			return "Đã cập nhật Ải Chính Tuyến cho " + a.Username
		case "toggle_secret_one":
			s := pl.XiYouSnapshotOf()
			setMode(pl, s.MainOn, !s.SecretOn)
			return "Đã cập nhật Ảo Cảnh cho " + a.Username
		case "upgrade_one":
			go func() { t.pushNotify(chatID, a.Username+" (Tây Du): "+pl.XiYouAutoUpgrade()) }()
			return "Đang dưỡng thành nhanh cho " + a.Username + "…"
		case "sim_boss_one":
			go func() { t.pushNotify(chatID, a.Username+" (Tây Du): "+pl.XiYouSimulateAndOptimizeBoss()) }()
			return "Đang mô phỏng & tối ưu bộ vượt Boss cho " + a.Username + "…"
		case "toggle_lowsam_one":
			next := !pl.xiyou.lowSamMode.Load()
			pl.xiyou.lowSamMode.Store(next)
			if next {
				return "Đã BẬT chế độ 1 sâm/nhịp cho " + a.Username
			}
			return "Đã chuyển về chế độ tự động (5/1 sâm) cho " + a.Username
		case "welfare_one":
			go func() { t.pushNotify(chatID, a.Username+" (Tây Du): "+pl.XiYouRunWelfare()) }()
			return "Đang nhận phúc lợi Tây Du cho " + a.Username + "…"
		}
	}
	return "!!thao tác không hợp lệ"
}
