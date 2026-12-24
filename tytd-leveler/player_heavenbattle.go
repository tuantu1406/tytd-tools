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

// 305 Đại Náo Thiên Cung (HEAVEN_BATTLE) — verified from h5_extracted/protobuf_decoded/HeavenBattle.proto
// & h5_extracted/beautified/remoteHeavenBattle.js + MALL_TYPE_HEAVENBATTLE = 121.
const (
	HB_LOCK_BODY_CMD   = "00038467" // 230503 -> 7727 (HeavenBattleLockBodyReq{activityId, separationIdx})
	HB_USE_ENERGY_CMD  = "00038469" // 230505 -> 7729 (HeavenBattleUseEnergyItemReq{activityId, useCount})
	HB_DELEGATE_CMD    = "0003846a" // 230506 -> 772a (HeavenBattleApplyDelegateReq{activityId, isCancel})
	HB_BATTLE_CMD      = "0003847b" // 230523 -> 773b (HeavenBattleGridBattleReq)
	HB_REWARD_LIST_CMD = "00038480" // 230528 -> 7740 (HeavenBattleCommonReq -> HeavenBattleGridRewardListResp)
	HB_SWEEP_CMD       = "00038483" // 230531 -> 7743 (HeavenBattleSweepReq)
	HB_BOSS_GUIDE_CMD  = "00038484" // 230532 -> 7744 (HeavenBattleCommonReq -> HeavenBattleBossGuideResp)
	HB_SWEEP_INFO_CMD  = "0003848e" // 230542 -> 774e (HeavenBattleGetSweepInfoReq)

	SERVER_HB_LOCK_BODY   = "7727"
	SERVER_HB_USE_ENERGY  = "7729"
	SERVER_HB_DELEGATE    = "772a"
	SERVER_HB_BATTLE      = "773b"
	SERVER_HB_REWARD_LIST = "7740"
	SERVER_HB_SWEEP       = "7743"
	SERVER_HB_BOSS_GUIDE  = "7744"
	SERVER_HB_SWEEP_INFO  = "774e"

	mallTypeHeavenBattle = int32(121) // MALL_TYPE_HEAVENBATTLE
)

type HeavenBattleSnapshot struct {
	Synced          bool
	ActivityID      int32
	Energy          int32
	LittleBossCount int32
	BigBossCount    int32
	CanWorship      bool
	MarkGrid        int32
	LastBattleGrid  int32
	BigBossGrid     int32
	LittleBossGrid  int32
	PendingTiles    int
	SweepGrids      []int32
	FightValue      string
	LastSyncStr     string
}

type heavenBattleState struct {
	mu   sync.Mutex
	snap HeavenBattleSnapshot
}

func (p *Player) hbEnsure() *heavenBattleState {
	p.HbMu.Lock()
	defer p.HbMu.Unlock()
	if p.Hb == nil {
		p.Hb = &heavenBattleState{}
	}
	return p.Hb
}

func (p *Player) HeavenBattleSnapshotOf() HeavenBattleSnapshot {
	st := p.hbEnsure()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.snap
}

func hbReqActInt32(aid int32, field protowire.Number, val int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	if val != 0 {
		b = protowire.AppendTag(b, field, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(val))
	}
	return b
}

func hbReqGridBattle(aid, gridID int32, targetUID int64, monsterIdx, bodyIdx int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gridID))
	if targetUID > 0 {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(targetUID))
	}
	if monsterIdx > 0 {
		b = protowire.AppendTag(b, 4, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(monsterIdx))
	}
	b = protowire.AppendTag(b, 5, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(bodyIdx))
	return b
}

func hbReqSweep(aid int32, targetUID int64, gridID, count int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	if targetUID > 0 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(targetUID))
	}
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gridID))
	b = protowire.AppendTag(b, 4, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(count))
	return b
}

func hbReqReceiveGridRewards(aid int32, gridIDs []int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	if len(gridIDs) == 1 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(gridIDs[0]))
	}
	for _, g := range gridIDs {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(g))
	}
	return b
}

func hbParseGridIDsFromList(raw []byte) []int32 {
	var out []int32
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if (num == 2 || num == 3) && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			for len(sub) > 0 {
				sn, st, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && st == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					if v > 0 {
						out = append(out, int32(v))
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, st, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return out
}

func (p *Player) HeavenBattleSync() string {
	aid, ok := p.activeIDForType(hbActivityType)
	if !ok || aid <= 0 {
		return "Đại Náo Thiên Cung (305) hiện chưa mở"
	}
	snap := HeavenBattleSnapshot{Synced: true, ActivityID: aid, LastSyncStr: time.Now().Format("15:04:05")}
	if raw, err := p.phase2RoundTrip(HB_ENTER_CMD, SERVER_HB_ENTER, tylooReqActID(aid), 4*time.Second); err == nil {
		b := raw
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			switch {
			case num == 2 && typ == protowire.BytesType: // playerBaseMsg
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				for len(sub) > 0 {
					sn, st, snn := protowire.ConsumeTag(sub)
					if snn < 0 {
						break
					}
					sub = sub[snn:]
					if st == protowire.VarintType {
						v, k := protowire.ConsumeVarint(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						switch sn {
						case 3:
							snap.Energy = int32(v)
						case 8:
							snap.LittleBossCount = int32(v)
						case 9:
							snap.BigBossCount = int32(v)
						case 13:
							snap.MarkGrid = int32(v)
						case 17:
							snap.LittleBossGrid = int32(v)
						}
					} else if sn == 10 && st == protowire.BytesType {
						s, k := protowire.ConsumeString(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						snap.FightValue = s
					} else {
						k := protowire.ConsumeFieldValue(sn, st, sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
					}
				}
			case num == 13 && typ == protowire.VarintType:
				v, m := protowire.ConsumeVarint(b)
				if m < 0 {
					break
				}
				b = b[m:]
				snap.CanWorship = v != 0
			case num == 16 && typ == protowire.VarintType:
				v, m := protowire.ConsumeVarint(b)
				if m < 0 {
					break
				}
				b = b[m:]
				snap.LastBattleGrid = int32(v)
			default:
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
	}
	if raw, err := p.phase2RoundTrip(HB_REWARD_LIST_CMD, SERVER_HB_REWARD_LIST, tylooReqActID(aid), 3*time.Second); err == nil {
		snap.PendingTiles = len(hbParseGridIDsFromList(raw))
	}
	if raw, err := p.phase2RoundTrip(HB_BOSS_GUIDE_CMD, SERVER_HB_BOSS_GUIDE, tylooReqActID(aid), 3*time.Second); err == nil {
		b := raw
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if (num == 2 || num == 3) && typ == protowire.BytesType {
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				var gid, leftHp int32
				for len(sub) > 0 {
					sn, st, snn := protowire.ConsumeTag(sub)
					if snn < 0 {
						break
					}
					sub = sub[snn:]
					if st == protowire.VarintType {
						v, k := protowire.ConsumeVarint(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						if sn == 1 {
							gid = int32(v)
						} else if sn == 2 {
							leftHp = int32(v)
						}
					} else {
						k := protowire.ConsumeFieldValue(sn, st, sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
					}
				}
				if num == 3 && gid > 0 {
					snap.BigBossGrid = gid
				} else if num == 2 && gid > 0 && leftHp > 0 && snap.LittleBossGrid == 0 {
					snap.LittleBossGrid = gid
				}
			} else {
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
	}
	st := p.hbEnsure()
	st.mu.Lock()
	st.snap = snap
	st.mu.Unlock()
	return fmt.Sprintf("Thể lực %d · Boss lớn #%d · Boss nhỏ #%d · Mục tiêu #%d · Quà ô: %d",
		snap.Energy, snap.BigBossGrid, snap.LittleBossGrid, snap.MarkGrid, snap.PendingTiles)
}

func (p *Player) HeavenBattleDailyWelfare() string {
	aid, ok := p.activeIDForType(hbActivityType)
	if !ok || aid <= 0 {
		return "Đại Náo Thiên Cung (305) hiện chưa mở"
	}
	_, _ = p.phase2RoundTrip(HB_WORSHIP_CMD, SERVER_HB_WORSHIP, tylooReqActID(aid), 3*time.Second)
	for sep := int32(0); sep < 3; sep++ {
		_, _ = p.phase2RoundTrip(HB_LOCK_BODY_CMD, SERVER_HB_LOCK_BODY, hbReqActInt32(aid, 2, sep), 2*time.Second)
		time.Sleep(100 * time.Millisecond)
	}
	tilesClaimed := 0
	if raw, err := p.phase2RoundTrip(HB_REWARD_LIST_CMD, SERVER_HB_REWARD_LIST, tylooReqActID(aid), 3*time.Second); err == nil {
		if gids := hbParseGridIDsFromList(raw); len(gids) > 0 {
			_, _ = p.phase2RoundTrip(HB_TILE_REWARD_CMD, SERVER_HB_TILE_REWARD, hbReqReceiveGridRewards(aid, gids), 4*time.Second)
			tilesClaimed = len(gids)
		}
	}
	shopB, condC := p.phase2RunGeneric21003(hbActivityType, aid)
	freeB, jadeB, _ := p.BuyBackendMallFreeAndJade(mallTypeHeavenBattle, 0)
	msg := fmt.Sprintf("Tế lễ + Sync 3 PT + %d quà ô + shop21005 %d/mốc %d + Mall#121 Free %d/Ngọc %d",
		tilesClaimed, shopB, condC, freeB, jadeB)
	p.phase2SetStatus(hbActivityType, msg)
	return msg
}

func (p *Player) HeavenBattleAttackGrid(gridID, bodyIdx int32) string {
	aid, ok := p.activeIDForType(hbActivityType)
	if !ok || aid <= 0 {
		return "Đại Náo Thiên Cung (305) hiện chưa mở"
	}
	snap := p.HeavenBattleSnapshotOf()
	if gridID <= 0 {
		switch {
		case snap.MarkGrid > 0:
			gridID = snap.MarkGrid
		case snap.BigBossGrid > 0:
			gridID = snap.BigBossGrid
		case snap.LittleBossGrid > 0:
			gridID = snap.LittleBossGrid
		case snap.LastBattleGrid > 0:
			gridID = snap.LastBattleGrid
		}
	}
	if gridID <= 0 {
		return "Chưa xác định được ô mục tiêu (nhập ID ô hoặc bấm Đồng bộ trước)"
	}
	raw, err := p.phase2RoundTrip(HB_BATTLE_CMD, SERVER_HB_BATTLE, hbReqGridBattle(aid, gridID, int64(p.UID), 0, bodyIdx), 4*time.Second)
	if err != nil {
		return fmt.Sprintf("Đánh ô #%d: timeout", gridID)
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	if ret == 0 {
		return fmt.Sprintf("Đã đánh ô #%d (PT %d) thành công (ret=0)", gridID, bodyIdx)
	}
	return fmt.Sprintf("Đánh ô #%d (PT %d): ret=%d", gridID, bodyIdx, ret)
}

func (p *Player) HeavenBattleQuickSweep(gridID, count int32) string {
	aid, ok := p.activeIDForType(hbActivityType)
	if !ok || aid <= 0 {
		return "Đại Náo Thiên Cung (305) hiện chưa mở"
	}
	if count <= 0 || count > 20 {
		count = 1
	}
	snap := p.HeavenBattleSnapshotOf()
	if gridID <= 0 {
		if snap.LastBattleGrid > 0 {
			gridID = snap.LastBattleGrid
		} else if snap.MarkGrid > 0 {
			gridID = snap.MarkGrid
		}
	}
	if gridID <= 0 {
		return "Chưa có ô để quét nhanh (nhập ID ô hoặc bấm Đồng bộ trước)"
	}
	raw, err := p.phase2RoundTrip(HB_SWEEP_CMD, SERVER_HB_SWEEP, hbReqSweep(aid, int64(p.UID), gridID, count), 4*time.Second)
	if err != nil {
		return fmt.Sprintf("Quét nhanh ô #%d: timeout", gridID)
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	return fmt.Sprintf("Quét nhanh ×%d ô #%d (ret=%d)", count, gridID, ret)
}

func (p *Player) HeavenBattleUseEnergy(count int32) string {
	aid, ok := p.activeIDForType(hbActivityType)
	if !ok || aid <= 0 {
		return "Đại Náo Thiên Cung (305) hiện chưa mở"
	}
	if count <= 0 {
		count = 1
	}
	raw, err := p.phase2RoundTrip(HB_USE_ENERGY_CMD, SERVER_HB_USE_ENERGY, hbReqActInt32(aid, 2, count), 3*time.Second)
	if err != nil {
		return "Dùng đạo cụ Thể lực (230505): timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	return fmt.Sprintf("Đã dùng ×%d đạo cụ hồi Thể lực (230505, ret=%d)", count, ret)
}

func (p *Player) HeavenBattleDelegate(enable bool) string {
	aid, ok := p.activeIDForType(hbActivityType)
	if !ok || aid <= 0 {
		return "Đại Náo Thiên Cung (305) hiện chưa mở"
	}
	cancelFlag := int32(0)
	if !enable {
		cancelFlag = 1
	}
	p.write(pack.Pack(HB_DELEGATE_CMD, hbReqActInt32(aid, 2, cancelFlag), p.UID))
	if enable {
		return "Đã gửi xin Ủy thác Chỉ Huy Đại Náo Thiên Cung (230506)"
	}
	return "Đã huỷ Ủy thác Đại Náo Thiên Cung (230506)"
}

// ---- Web Page & Multi-Account Actions (/ev/dainao) -------------------------

type hbAccRow struct {
	M      model.User
	Online bool
	Snap   HeavenBattleSnapshot
	Status string
}

func (t *TeleBot) webHeavenBattlePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webHeavenBattleAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/dainao", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, hbActivityType, 0)
	type targetOpt struct {
		GridID int32
		Label  string
	}
	var targets []targetOpt
	seenGrid := map[int32]bool{}
	var rows []hbAccRow
	onN, auN := 0, 0
	for _, m := range accs {
		row := hbAccRow{M: m}
		if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					row.Online = true
					onN++
					row.Snap = p.HeavenBattleSnapshotOf()
					row.Status = p.Phase2StatusLine(hbActivityType)
					if row.Snap.BigBossGrid > 0 && !seenGrid[row.Snap.BigBossGrid] {
						seenGrid[row.Snap.BigBossGrid] = true
						targets = append(targets, targetOpt{GridID: row.Snap.BigBossGrid, Label: fmt.Sprintf("👑 Boss Lớn (Ô #%d)", row.Snap.BigBossGrid)})
					}
					if row.Snap.LittleBossGrid > 0 && !seenGrid[row.Snap.LittleBossGrid] {
						seenGrid[row.Snap.LittleBossGrid] = true
						targets = append(targets, targetOpt{GridID: row.Snap.LittleBossGrid, Label: fmt.Sprintf("👹 Thiên Tướng / Boss Nhỏ (Ô #%d)", row.Snap.LittleBossGrid)})
					}
				}
			}
		}
		if m.AutoHeavenBattle {
			auN++
		}
		rows = append(rows, row)
	}
	t.webRender(w, r, "ev_heavenbattle", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Rows": rows,
		"OnlineN": onN, "AutoN": auN, "TotalN": len(rows), "Targets": targets,
	})
}

func (t *TeleBot) webHeavenBattleAction(r *http.Request, chatID int64, leaderID string) string {
	act := r.FormValue("action")
	if act == "toggle_all_on" || act == "toggle_all_off" {
		on := act == "toggle_all_on"
		if db := t.ydb.GetDB(); db != nil {
			for _, m := range t.allManagedAccounts(leaderID) {
				m.AutoHeavenBattle = on
				_ = model.UpdateUser(db, &m)
				if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
					if v, ok := t.session.Load(id); ok {
						if p, ok := v.(*Player); ok && p.Running {
							p.AutoHeavenBattle = on
						}
					}
				}
			}
		}
		if on {
			return "Đã bật Auto Đại Náo Thiên Cung (305) cho toàn bộ tài khoản"
		}
		return "Đã tắt Auto Đại Náo Thiên Cung (305) cho toàn bộ tài khoản"
	}
	if act == "toggle_one" {
		accID := strings.TrimSpace(r.FormValue("acc_id"))
		on := r.FormValue("on") == "1"
		if db := t.ydb.GetDB(); db != nil {
			for _, m := range t.allManagedAccounts(leaderID) {
				if m.ID == accID {
					m.AutoHeavenBattle = on
					_ = model.UpdateUser(db, &m)
					if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
						if v, ok := t.session.Load(id); ok {
							if p, ok := v.(*Player); ok && p.Running {
								p.AutoHeavenBattle = on
							}
						}
					}
					return "Đã cập nhật Auto Đại Náo Thiên Cung cho " + m.Username
				}
			}
		}
		return "!!không tìm thấy tài khoản"
	}
	gridID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("grid_id")))
	bodyIdx, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("body_idx")))
	cnt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
	if cnt <= 0 {
		cnt = 1
	}

	runOnPlayer := func(p *Player, a string) string {
		switch a {
		case "sync":
			return p.HeavenBattleSync()
		case "missions":
			return p.DoEventDailyMissions(hbActivityType)
		case "welfare":
			return p.HeavenBattleDailyWelfare()
		case "attack":
			return p.HeavenBattleAttackGrid(int32(gridID), int32(bodyIdx))
		case "sweep":
			return p.HeavenBattleQuickSweep(int32(gridID), int32(cnt))
		case "energy":
			return p.HeavenBattleUseEnergy(int32(cnt))
		case "delegate_on":
			return p.HeavenBattleDelegate(true)
		case "delegate_off":
			return p.HeavenBattleDelegate(false)
		}
		return ""
	}

	if strings.HasSuffix(act, "_all") {
		base := strings.TrimSuffix(act, "_all")
		sent := 0
		for _, m := range t.allManagedAccounts(leaderID) {
			if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
				if v, ok := t.session.Load(id); ok {
					if p, ok := v.(*Player); ok && p.Running {
						sent++
						pl := p
						go func() {
							if res := runOnPlayer(pl, base); res != "" {
								t.pushNotify(chatID, fmt.Sprintf("%s (Đại Náo 305): %s", pl.Username, res))
							}
						}()
					}
				}
			}
		}
		return fmt.Sprintf("Đã gửi lệnh [%s] cho %d tài khoản online", base, sent)
	}

	accID := strings.TrimSpace(r.FormValue("acc_id"))
	id, err := strconv.ParseInt(accID, 10, 64)
	if err != nil {
		return "!!thiếu mã tài khoản"
	}
	v, ok := t.session.Load(id)
	p, ok := v.(*Player)
	if !ok || !p.Running {
		return "!!tài khoản chưa ONLINE"
	}
	base := strings.TrimSuffix(act, "_one")
	go func() {
		if res := runOnPlayer(p, base); res != "" {
			t.pushNotify(chatID, fmt.Sprintf("%s (Đại Náo 305): %s", p.Username, res))
		}
	}()
	return fmt.Sprintf("Đã gửi lệnh [%s] cho %s", base, p.Username)
}
