package tytd_go

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"

	"google.golang.org/protobuf/encoding/protowire"
)

// Tiên Cảnh Vị Ương (WeYound — activityType 186) manual Web UI controls:
// Chiến Trường Vân Khuyết (218630/218631), manual item use (218605),
// on-demand explore & full welfare/tree sweep.
// Kept in a separate file from wyEngineFiles so the auto-loop stays 100%
// compliant with TestWyBanSourceScan (never auto-bites items or auto-PvPs).
const (
	WY_CHALLENGE_LIST_CMD = "00035606" // 218630 -> 48c6
	WY_CHALLENGE_CMD      = "00035607" // 218631 -> 48c7

	SERVER_WE_YOUND_USE_ITEM       = "48ad" // 18605
	SERVER_WE_YOUND_CHALLENGE_LIST = "48c6" // 18630
	SERVER_WE_YOUND_CHALLENGE      = "48c7" // 18631

	wyItemStamina = int32(105185) // Hương Ngưng Thần Quy Nguyên
	wyItemFight   = int32(105186) // Lệnh Chiến Vị Ương
)

type WeYoundUnionChallenge struct {
	UnionID     int64
	UnionName   string
	ServerID    int64
	Star        int64 // Tiên Cảnh Phúc Trạch
	Rank        int32
	Level       int32 // Cấp cứ điểm
	ReduceBlood int64
}

type WeYoundSnapshot struct {
	Synced     bool
	Floor      int32
	Hp         int32
	Power      string
	Points     int64
	AssistNum  int32
	FreeChalls int32
	Unions     []WeYoundUnionChallenge
	UpdatedAt  string
}

var wyExStore sync.Map // *Player -> *WeYoundSnapshot

func (p *Player) WeYoundSnapshotOf() WeYoundSnapshot {
	if v, ok := wyExStore.Load(p); ok {
		if s, ok := v.(*WeYoundSnapshot); ok && s != nil {
			cp := *s
			cp.Unions = append([]WeYoundUnionChallenge(nil), s.Unions...)
			return cp
		}
	}
	return WeYoundSnapshot{}
}

func (p *Player) wyStoreSnap(fn func(*WeYoundSnapshot)) {
	cur := p.WeYoundSnapshotOf()
	fn(&cur)
	cur.UpdatedAt = time.Now().In(ictZone).Format("15:04:05")
	wyExStore.Store(p, &cur)
}

func decodeWeYoundUnionBase(raw []byte) (uid int64, name string, serverID, star int64) {
	b := raw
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
				return
			}
			uid = int64(v)
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return
			}
			name = s
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			serverID = int64(v)
			b = b[m:]
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			star = int64(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	return
}

func decodeWeYoundChallengeList(raw []byte) ([]WeYoundUnionChallenge, int32) {
	var unions []WeYoundUnionChallenge
	var battleNum int32
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return unions, battleNum
			}
			b = b[m:]
			var u WeYoundUnionChallenge
			sb := sub
			for len(sb) > 0 {
				sn, st, snn := protowire.ConsumeTag(sb)
				if snn < 0 {
					break
				}
				sb = sb[snn:]
				switch {
				case sn == 1 && st == protowire.BytesType:
					baseBytes, sm := protowire.ConsumeBytes(sb)
					if sm < 0 {
						break
					}
					u.UnionID, u.UnionName, u.ServerID, u.Star = decodeWeYoundUnionBase(baseBytes)
					sb = sb[sm:]
				case sn == 2 && st == protowire.VarintType:
					v, sm := protowire.ConsumeVarint(sb)
					if sm >= 0 {
						u.ReduceBlood = int64(v)
						sb = sb[sm:]
					}
				case sn == 4 && st == protowire.VarintType:
					v, sm := protowire.ConsumeVarint(sb)
					if sm >= 0 {
						u.Rank = int32(v)
						sb = sb[sm:]
					}
				case sn == 6 && st == protowire.VarintType:
					v, sm := protowire.ConsumeVarint(sb)
					if sm >= 0 {
						u.Level = int32(v)
						sb = sb[sm:]
					}
				default:
					sm := protowire.ConsumeFieldValue(sn, st, sb)
					if sm < 0 {
						break
					}
					sb = sb[sm:]
				}
			}
			if u.UnionID > 0 {
				unions = append(unions, u)
			}
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return unions, battleNum
			}
			battleNum = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return unions, battleNum
			}
			b = b[m:]
		}
	}
	return unions, battleNum
}

// WeYoundSyncChallengeList fetches 218630 (Chiến Trường Vân Khuyết union list + battleNum).
func (p *Player) WeYoundSyncChallengeList() []WeYoundUnionChallenge {
	actID, ok := p.wyActiveActivity()
	if !ok || actID <= 0 {
		return nil
	}
	var req []byte
	req = pwVarintField(req, 1, uint64(actID))
	raw, err := p.dailyRoundTrip(WY_CHALLENGE_LIST_CMD, SERVER_WE_YOUND_CHALLENGE_LIST, req, 4*time.Second)
	if err != nil {
		return nil
	}
	unions, free := decodeWeYoundChallengeList(raw)
	p.wyStoreSnap(func(s *WeYoundSnapshot) {
		s.Synced = true
		s.Unions = unions
		s.FreeChalls = free
	})
	return unions
}

// WeYoundSync refreshes board info (218601) + Chiến Trường Vân Khuyết list (218630).
func (p *Player) WeYoundSync() string {
	actID, ok := p.wyActiveActivity()
	if !ok || actID <= 0 {
		return "Tiên Cảnh Vị Ương chưa mở"
	}
	if resp, err := p.wyEnter(actID, false); err == nil && resp != nil && resp.GetRet() == 0 && resp.GetScene() != nil {
		sc := resp.GetScene()
		pl := sc.GetPlayer()
		p.wyStoreSnap(func(s *WeYoundSnapshot) {
			s.Synced = true
			s.Floor = sc.GetFloor()
			if pl != nil {
				s.Hp = pl.GetHp()
				s.Power = pl.GetPower()
				s.Points = pl.GetPoint()
				s.AssistNum = pl.GetAssistNum()
				if pl.GetBattleNum() > 0 {
					s.FreeChalls = pl.GetBattleNum()
				}
			}
		})
	}
	_ = p.WeYoundSyncChallengeList()
	s := p.WeYoundSnapshotOf()
	return fmt.Sprintf("Đã đồng bộ Tiên Cảnh (Tầng %d · Thể lực %d · Linh lực %s · Điểm %d · KC Free %d)",
		s.Floor, s.Hp, s.Power, s.Points, s.FreeChalls)
}

// WeYoundDrainExplore runs one immediate fog-explore + monster sweep + floor-box pass
// using ONLY available stamina (NEVER spends Hương Ngưng Thần Quy Nguyên).
func (p *Player) WeYoundDrainExplore() string {
	actID, ok := p.wyActiveActivity()
	if !ok || actID <= 0 {
		return "Tiên Cảnh Vị Ương chưa mở"
	}
	_ = p.wyTick(actID)
	_ = p.WeYoundSync()
	s := p.WeYoundSnapshotOf()
	return fmt.Sprintf("Đã xả khám phá bản đồ (KHÔNG tiêu item) · Tầng %d · Thể lực còn %d · Điểm %d",
		s.Floor, s.Hp, s.Points)
}

// WeYoundRunWelfare runs full Welfare Parity + Ngọc Thụ Thần Đàn in exact order:
// Tế lễ → Quà nạp Bang → Cứu bẫy hỗ trợ → Nhận rương tầng → Quét Thành tựu/Mốc & Mua gói Free/QC/Tiên Ngọc →
// Tưới hết 3 Đá Linh Vũ → Nhận nhanh Đá Linh Vũ (id=0) → Nhận Hương Ngưng Thần từ Ngọc Thụ.
func (p *Player) WeYoundRunWelfare() string {
	actID, ok := p.wyActiveActivity()
	if !ok || actID <= 0 {
		return "Tiên Cảnh Vị Ương chưa mở"
	}
	_, _ = p.wyWorship(actID)
	p.wyGiftCycle(actID)
	p.wyAssistCycle(actID)
	_, _ = p.wyRewardFloor(actID)
	p.wyCondSweep(actID)
	p.wyShopSweep(actID)
	// Water tree AFTER gifts/achievements/packs so freshly earned Đá Linh Vũ are donated immediately!
	p.wyWaterTree(actID)
	_ = p.WeYoundSync()
	return "Phúc lợi & Ngọc Thụ xong (Tế lễ · Quà nạp · Cứu bẫy · Rương tầng · Thành tựu · Gói Free/QC/Ngọc · Tưới & Nhận Đá Linh Vũ)"
}

// WeYoundChallengeDrain spends ONLY available free battleNum attempts (218631) in
// Chiến Trường Vân Khuyết (19:00–22:00) against targetUnionID (0 = auto-pick highest rank with Phúc Trạch).
// NEVER spends Lệnh Chiến Vị Ương (105186).
func (p *Player) WeYoundChallengeDrain(targetUnionID int64) string {
	actID, ok := p.wyActiveActivity()
	if !ok || actID <= 0 {
		return "Tiên Cảnh Vị Ương chưa mở"
	}
	unions := p.WeYoundSyncChallengeList()
	s := p.WeYoundSnapshotOf()
	if s.FreeChalls <= 0 {
		return "Hết lượt thách đấu miễn phí (0 lượt — dùng ô Lệnh Chiến Vị Ương nếu muốn nạp thêm)"
	}
	targetName := ""
	if targetUnionID <= 0 {
		for _, u := range unions {
			if u.Star > 0 {
				targetUnionID = u.UnionID
				targetName = u.UnionName
				break
			}
		}
		if targetUnionID <= 0 && len(unions) > 0 {
			targetUnionID = unions[0].UnionID
			targetName = unions[0].UnionName
		}
	} else {
		for _, u := range unions {
			if u.UnionID == targetUnionID {
				targetName = u.UnionName
				break
			}
		}
	}
	if targetUnionID <= 0 {
		return "Chưa có danh sách Bang địch (Chiến Trường Vân Khuyết mở 19:00–22:00)"
	}
	hits := 0
	for i := int32(0); i < s.FreeChalls && i < 20; i++ {
		var req []byte
		req = pwVarintField(req, 1, uint64(actID))
		req = pwVarintField(req, 2, uint64(targetUnionID))
		raw, err := p.dailyRoundTrip(WY_CHALLENGE_CMD, SERVER_WE_YOUND_CHALLENGE, req, 4*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		hits++
		time.Sleep(1100 * time.Millisecond)
	}
	_ = p.WeYoundSyncChallengeList()
	lbl := targetName
	if lbl == "" {
		lbl = fmt.Sprintf("#%d", targetUnionID)
	}
	return fmt.Sprintf("Đã thách đấu %d lượt miễn phí vào Bang %s (KHÔNG tiêu lệnh)", hits, lbl)
}

// WeYoundUseItemManual sends 218605 (WeYoundUseItemReq) strictly on explicit user click.
func (p *Player) WeYoundUseItemManual(itemID, count int32) string {
	actID, ok := p.wyActiveActivity()
	if !ok || actID <= 0 {
		return "Tiên Cảnh Vị Ương chưa mở"
	}
	if count <= 0 {
		count = 1
	}
	if count > 999 {
		count = 999
	}
	var req []byte
	req = pwVarintField(req, 1, uint64(actID))
	req = pwVarintField(req, 2, uint64(itemID))
	req = pwVarintField(req, 3, uint64(count))
	raw, err := p.dailyRoundTrip(WE_YOUND_USE_ITEM_CMD, SERVER_WE_YOUND_USE_ITEM, req, 4*time.Second)
	if err != nil {
		return "Dùng vật phẩm lỗi: " + err.Error()
	}
	if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
		return fmt.Sprintf("Không đủ vật phẩm hoặc chưa tới giờ (mã %d)", ret)
	}
	_ = p.WeYoundSync()
	name := "Hương Ngưng Thần Quy Nguyên"
	if itemID == wyItemFight {
		name = "Lệnh Chiến Vị Ương"
	}
	return fmt.Sprintf("Đã dùng %d %s", count, name)
}

// ---- Web Page & Actions (/ev/tiencanh) -------------------------------------

func (t *TeleBot) webWeYoundPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webWeYoundAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/tiencanh", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, wyActivityType, 0)
	type row struct {
		U      model.User
		Online bool
		AutoOn bool
		Snap   WeYoundSnapshot
	}
	var rows []row
	var unions []WeYoundUnionChallenge
	onN, autoN := 0, 0
	for _, a := range accs {
		var pl *Player
		var snap WeYoundSnapshot
		autoOn := a.AutoTienCanh
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					pl = p
					onN++
					autoOn = p.AutoTienCanh
					snap = p.WeYoundSnapshotOf()
					if len(unions) == 0 && len(snap.Unions) > 0 {
						unions = snap.Unions
					}
				}
			}
		}
		if autoOn {
			autoN++
		}
		rows = append(rows, row{U: a, Online: pl != nil, AutoOn: autoOn, Snap: snap})
	}
	t.webRender(w, r, "ev_tiencanh", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Rows": rows, "Unions": unions,
		"OnlineN": onN, "AutoN": autoN, "TotalN": len(rows),
	})
}

func (t *TeleBot) webWeYoundAction(r *http.Request, chatID int64, leaderID string) string {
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Tiên Cảnh): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}
	setAuto := func(a model.User, on bool) {
		a.AutoTienCanh = on
		_ = model.CreateUser(t.ydb.GetDB(), &a)
		if pl, _ := getOnline(a.ID); pl != nil {
			pl.AutoTienCanh = on
		}
	}

	switch act {
	case "toggle_all_on":
		for _, a := range accs {
			setAuto(a, true)
		}
		return fmt.Sprintf("Đã BẬT Auto Tiên Cảnh Vị Ương cho %d tài khoản", len(accs))
	case "toggle_all_off":
		for _, a := range accs {
			setAuto(a, false)
		}
		return fmt.Sprintf("Đã TẮT Auto Tiên Cảnh Vị Ương cho %d tài khoản", len(accs))
	case "toggle_one":
		on := r.FormValue("on") == "1"
		for _, a := range accs {
			if a.ID == accID {
				setAuto(a, on)
				return "Đã cập nhật Auto Tiên Cảnh cho " + a.Username
			}
		}
		return "!!không tìm thấy tài khoản"
	case "sync_all", "sync_challenge_list":
		return forAll("đồng bộ Tiên Cảnh Vị Ương & Chiến Trường Vân Khuyết", func(p *Player) string { return p.WeYoundSync() })
	case "drain_all":
		return forAll("xả thể lực khám phá bản đồ Tiên Cảnh", func(p *Player) string { return p.WeYoundDrainExplore() })
	case "welfare_all":
		return forAll("nhận phúc lợi, gói Free/Ngọc & tưới Ngọc Thụ", func(p *Player) string { return p.WeYoundRunWelfare() })
	case "challenge_all":
		tid, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_union_id")), 10, 64)
		return forAll("thách đấu Chiến Trường Vân Khuyết (lượt Free)", func(p *Player) string { return p.WeYoundChallengeDrain(tid) })
	case "use_stamina_all":
		cnt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
		return forAll("dùng Hương Ngưng Thần Quy Nguyên", func(p *Player) string { return p.WeYoundUseItemManual(wyItemStamina, int32(cnt)) })
	case "use_fight_all":
		cnt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
		return forAll("dùng Lệnh Chiến Vị Ương", func(p *Player) string { return p.WeYoundUseItemManual(wyItemFight, int32(cnt)) })
	case "drain_one", "welfare_one", "challenge_one", "use_stamina_one", "use_fight_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		switch act {
		case "drain_one":
			go func() { t.pushNotify(chatID, a.Username+" (Tiên Cảnh): "+pl.WeYoundDrainExplore()) }()
			return "Đang xả khám phá Tiên Cảnh cho " + a.Username + "…"
		case "welfare_one":
			go func() { t.pushNotify(chatID, a.Username+" (Tiên Cảnh): "+pl.WeYoundRunWelfare()) }()
			return "Đang nhận phúc lợi & Ngọc Thụ cho " + a.Username + "…"
		case "challenge_one":
			tid, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_union_id")), 10, 64)
			go func() { t.pushNotify(chatID, a.Username+" (Tiên Cảnh): "+pl.WeYoundChallengeDrain(tid)) }()
			return "Đang thách đấu Chiến Trường Vân Khuyết cho " + a.Username + "…"
		case "use_stamina_one":
			cnt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
			go func() { t.pushNotify(chatID, a.Username+" (Tiên Cảnh): "+pl.WeYoundUseItemManual(wyItemStamina, int32(cnt))) }()
			return "Đang dùng Hương Ngưng Thần Quy Nguyên cho " + a.Username + "…"
		case "use_fight_one":
			cnt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
			go func() { t.pushNotify(chatID, a.Username+" (Tiên Cảnh): "+pl.WeYoundUseItemManual(wyItemFight, int32(cnt))) }()
			return "Đang dùng Lệnh Chiến Vị Ương cho " + a.Username + "…"
		}
	}
	return "!!thao tác không hợp lệ"
}
