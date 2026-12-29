package tytd_go

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

// ─── Vạn Minh Tranh Phong — 6-Module Task-Driven Automation Suite ────────────
// Module 1: Dynamic Task Catalog (S_GET_BACKEND_GAME_TASK_CONFIG = 20809, systemId=381) + p.tasks Diff
// Module 2: Task-Driven Daily Executors (exact `need` per completeType, 0 Jade)
// Module 3: Union & Social Module (Like 238111, Worship 238121, Union daily/task triggers)
// Module 4: Weekly Event Bridge (COPY 64 — 0-Jade free welfare sweeps on open events)
// Module 5: Background Auto-Claimer (periodic 20m sweep of 20503 + 238113 so 0 points drop)
// Module 6: Smart Prediction (238114..238116) + Vạn Minh Đạo Đài (TopFeastTime 238700..238713)

const (
	BACKEND_GAME_TASK_CFG_CMD = "00005149" // 20809 -> 0329 BackendGameTaskConfigReq{systemId=1}
	TOPFEAST_APPLY_CMD        = "0003a46e" // 238702 -> 972e TopFeastTimeApplyReq{feastId=1, ownerId=2}
	TOPFEAST_LOTTERY_DRAW_CMD = "0003a479" // 238713 -> 9739 TopFeastTimeLotteryDrawReq{openNum=1}
	DAILY_WILDBOSS_SWEEP_CMD  = "000050fd" // 20733 -> 02dd WildBossRepeatReq{} (free sweep)

	SERVER_BACKEND_GAME_TASK_CFG = "0329"
	SERVER_TOPFEAST_ENTRY_SYNC   = "972c" // 238700 TopFeastTimeEntrySyncMsg
	SERVER_TOPFEAST_APPLY        = "972e"
	SERVER_TOPFEAST_LOTTERY_DRAW = "9739"
	SERVER_DAILY_WILDBOSS_SWEEP  = "02dd"

	peakDuelSystemID int32 = 381
)

// ─── Module 1: Dynamic Task Catalog (20809) & Progress Diff ──────────────────

type PeakDuelBackendTask struct {
	ID             int32
	Name           string
	Desc           string
	Type           int32
	LittleType     int32
	CompleteType   int32
	CompleteParams string
	Target         int64
	Rewards        string
	JumpID         string
	BigType        int32 // 64=COPY, 65=ACTIVE, 66=RECHARGE, 67=ACHI
}

type PeakDuelTaskView struct {
	ID           int32
	GroupLabel   string // COPY(64) / ACTIVE(65) / RECHARGE(66) / ACHI(67)
	CompleteType int32
	Desc         string
	Progress     int64
	Target       int64
	Status       string // "ready" | "auto" | "done" | "manual"
	ModuleKey    string // "chop"|"arena"|"bloodline"|"invade"|"homeland"|"universe"|"wildboss"|"union"|"event"|""
	Rewards      string
}

type PeakDuelCatalogSnapshot struct {
	Tasks      []PeakDuelTaskView
	ReadyCount int
	AutoCount  int
	DoneCount  int
	FetchedAt  time.Time
}

var peakDuelCatalogStore sync.Map // *Player -> *PeakDuelCatalogSnapshot
var peakDuelFeastIDStore sync.Map // *Player -> string (feastId from 238700)

func (p *Player) PeakDuelCatalogOf() PeakDuelCatalogSnapshot {
	if v, ok := peakDuelCatalogStore.Load(p); ok {
		if s, ok := v.(*PeakDuelCatalogSnapshot); ok && s != nil {
			cp := *s
			cp.Tasks = append([]PeakDuelTaskView(nil), s.Tasks...)
			return cp
		}
	}
	return PeakDuelCatalogSnapshot{}
}

func peakDuelBigTypeLabel(bigType, taskType int32) string {
	t := bigType
	if t == 0 {
		t = taskType
	}
	switch t {
	case 64:
		return "Sự Kiện (64)"
	case 65:
		return "Cơ Bản (65)"
	case 66:
		return "Nạp (66)"
	case 67:
		return "Thành Tựu (67)"
	default:
		return fmt.Sprintf("Nhóm %d", t)
	}
}

// peakDuelMapModuleKey maps a BackendGameTaskConfig to the automated module that satisfies it.
func peakDuelMapModuleKey(cfg PeakDuelBackendTask) string {
	if cfg.BigType == 66 || cfg.Type == 66 {
		return "" // Recharge tasks are claimed via 238113, not auto-purchased
	}
	if cfg.BigType == 67 || cfg.Type == 67 {
		return "" // Cumulative achievement milestones
	}
	switch cfg.CompleteType {
	case 2, 1002: // Chặt cây
		return "chop"
	case 15, 29, 115: // Khiêu chiến Đấu Pháp
		return "arena"
	case 54, 154, 240: // Kích hoạt / Rút Huyết Mạch
		return "bloodline"
	case 34, 49, 134: // Khiêu chiến Dị Thú Xâm Lược
		return "invade"
	case 43, 44, 45, 143: // Phúc Địa (thu thập / phái chuột)
		return "homeland"
	case 280, 281, 310: // Huyền Quyết Thế Giới Nhỏ
		return "universe"
	case 25, 26, 125: // Quét / Khiêu chiến Yêu Vương
		return "wildboss"
	case 68, 69, 70, 71, 72, 73: // Nhiệm vụ Bang (Cống hiến / Trảm yêu / Treo thưởng / Tầm bảo)
		return "union"
	}
	if cfg.BigType == 64 || cfg.Type == 64 {
		return "event"
	}
	return ""
}

func parseBackendTaskTarget(params string) int64 {
	s := strings.TrimSpace(params)
	if s == "" {
		return 1
	}
	// Format is usually "500|0|0|0" or "5"
	first := strings.Split(s, "|")[0]
	if v, err := strconv.ParseInt(strings.TrimSpace(first), 10, 64); err == nil && v > 0 {
		return v
	}
	return 1
}

// parseBackendGameTaskConfigResp decodes BackendGameTaskConfigResp (20809 -> 0329):
// f1=ret, f2=repeated BackendGameTaskConfig.
func parseBackendGameTaskConfigResp(raw []byte) (int32, []PeakDuelBackendTask) {
	var ret int32
	var out []PeakDuelBackendTask
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			ret = int32(v)
			b = b[m:]
		} else if num == 2 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var cfg PeakDuelBackendTask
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
					switch sn {
					case 2:
						cfg.ID = int32(v)
					case 6:
						cfg.Type = int32(v)
					case 7:
						cfg.LittleType = int32(v)
					case 12:
						cfg.CompleteType = int32(v)
					case 17:
						cfg.BigType = int32(v)
					}
					sub = sub[k:]
				} else if styp == protowire.BytesType {
					s, k := protowire.ConsumeString(sub)
					if k < 0 {
						break
					}
					switch sn {
					case 3:
						cfg.Name = s
					case 4:
						cfg.Desc = s
					case 11:
						cfg.JumpID = s
					case 13:
						cfg.CompleteParams = s
					case 14:
						cfg.Rewards = s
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
			if cfg.ID > 0 {
				cfg.Target = parseBackendTaskTarget(cfg.CompleteParams)
				out = append(out, cfg)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return ret, out
}

func buildPeakDuelCatalogView(cfgs []PeakDuelBackendTask, progressByID map[int32]int64, stateByID map[int32]int32) PeakDuelCatalogSnapshot {
	snap := PeakDuelCatalogSnapshot{FetchedAt: time.Now()}
	for _, c := range cfgs {
		val := progressByID[c.ID]
		st := stateByID[c.ID]
		modKey := peakDuelMapModuleKey(c)
		status := "manual"
		if st == 1 {
			status = "done"
			snap.DoneCount++
		} else if val >= c.Target && c.Target > 0 {
			status = "ready"
			snap.ReadyCount++
		} else if modKey != "" {
			status = "auto"
			snap.AutoCount++
		}
		desc := strings.TrimSpace(c.Desc)
		if desc == "" || desc == "0" {
			desc = strings.TrimSpace(c.Name)
		}
		if desc == "" || desc == "0" {
			desc = fmt.Sprintf("NV #%d (cType=%d)", c.ID, c.CompleteType)
		}
		snap.Tasks = append(snap.Tasks, PeakDuelTaskView{
			ID:           c.ID,
			GroupLabel:   peakDuelBigTypeLabel(c.BigType, c.Type),
			CompleteType: c.CompleteType,
			Desc:         desc,
			Progress:     val,
			Target:       c.Target,
			Status:       status,
			ModuleKey:    modKey,
			Rewards:      c.Rewards,
		})
	}
	sort.SliceStable(snap.Tasks, func(i, j int) bool {
		rank := func(st string) int {
			switch st {
			case "ready":
				return 0
			case "auto":
				return 1
			case "manual":
				return 2
			default:
				return 3
			}
		}
		if rank(snap.Tasks[i].Status) != rank(snap.Tasks[j].Status) {
			return rank(snap.Tasks[i].Status) < rank(snap.Tasks[j].Status)
		}
		return snap.Tasks[i].ID < snap.Tasks[j].ID
	})
	return snap
}

// PeakDuelFetchTaskCatalog (Module 1) queries 20809 (systemId=381) and diffs against p.tasks.
func (p *Player) PeakDuelFetchTaskCatalog() (PeakDuelCatalogSnapshot, error) {
	req := pwVarintField(nil, 1, uint64(peakDuelSystemID))
	raw, err := p.dailyRoundTrip(BACKEND_GAME_TASK_CFG_CMD, SERVER_BACKEND_GAME_TASK_CFG, req, 4*time.Second)
	if err != nil {
		return PeakDuelCatalogSnapshot{}, err
	}
	ret, cfgs := parseBackendGameTaskConfigResp(raw)
	if ret != 0 {
		return PeakDuelCatalogSnapshot{}, fmt.Errorf("20809 ret=%d", ret)
	}
	prog := map[int32]int64{}
	states := map[int32]int32{}
	p.TaskMu.Lock()
	for id, e := range p.tasks {
		if e == nil || e.data == nil {
			continue
		}
		if v, err := strconv.ParseInt(strings.TrimSpace(e.data.GetValue()), 10, 64); err == nil {
			prog[id] = v
		}
		states[id] = e.data.GetState()
	}
	p.TaskMu.Unlock()

	snap := buildPeakDuelCatalogView(cfgs, prog, states)
	peakDuelCatalogStore.Store(p, &snap)
	return snap, nil
}

// ─── Module 2: Task-Driven Daily Executors (Exact Need, 0 Jade) ──────────────

func peakDuelComputeModuleNeeds(cat PeakDuelCatalogSnapshot) map[string]int {
	needs := map[string]int{}
	for _, tv := range cat.Tasks {
		if tv.Status != "auto" || tv.ModuleKey == "" {
			continue
		}
		rem := int(tv.Target - tv.Progress)
		if rem <= 0 {
			continue
		}
		if rem > needs[tv.ModuleKey] {
			needs[tv.ModuleKey] = rem
		}
	}
	return needs
}

func (p *Player) dailyTaskChopN(limit int) int {
	if limit <= 0 {
		return 0
	}
	if limit > 500 {
		limit = 500
	}
	p.setChopStop(false)
	chopped := 0
	for chopped < limit {
		if !p.chopAllowed() {
			return chopped
		}
		select {
		case <-p.ctx.Done():
			return chopped
		default:
		}
		p.dreamMu.Lock()
		stopped := p.chopStop
		p.dreamMu.Unlock()
		if stopped {
			break
		}
		sl := p.maxChopTimes()
		if sl <= 0 {
			sl = 1
		}
		ck := &proto.ChatCay{Zz: pb.Int32(1), Oke: sl}
		body, _ := pb.Marshal(ck)
		p.write(pack.Pack(S_CHAT_CAY, body, p.UID))
		chopped += int(sl)
		time.Sleep(100 * time.Millisecond)
	}
	return chopped
}

func (p *Player) dailyTaskRankBattleN(limit int) int {
	if limit <= 0 {
		return 0
	}
	if limit > 5 {
		limit = 5
	}
	_, _ = p.dailyRoundTrip(DAILY_RANK_BATTLE_LIST_CMD, SERVER_RANK_BATTLE_LIST, []byte{}, 3*time.Second)
	done := 0
	for i := 0; i < limit; i++ {
		req := pwVarintField(nil, 1, uint64(i))
		raw, err := p.dailyRoundTrip(DAILY_RANK_BATTLE_FIGHT_CMD, SERVER_RANK_BATTLE_CHALLENGE, req, 4*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		done++
		time.Sleep(180 * time.Millisecond)
	}
	return done
}

func (p *Player) dailyTaskBloodlineN(limit int) int {
	if limit <= 0 {
		return 0
	}
	if limit > 5 {
		limit = 5
	}
	clearPending := func() {
		n, err := p.hmUndealCount()
		if err != nil || n <= 0 {
			return
		}
		for k := 0; k < n && k < 12; k++ {
			ret, err := p.hmDeleteOne()
			if err != nil || ret == hmRetNothingToDeal || ret != 0 {
				break
			}
			time.Sleep(120 * time.Millisecond)
		}
	}
	clearPending()
	done := 0
	for i := 0; i < limit; i++ {
		body, _ := pb.Marshal(&proto.TalentRandomReq{RandomTimes: pb.Int32(1)})
		raw, err := p.dailyRoundTrip(S_TALENT_RANDOM, SERVER_TALENT_RANDOM, body, 4*time.Second)
		if err != nil {
			break
		}
		var rsp proto.TalentRandomResp
		if pb.Unmarshal(raw, &rsp) != nil || rsp.GetRet() != 0 {
			break
		}
		done++
		time.Sleep(200 * time.Millisecond)
		clearPending()
		time.Sleep(250 * time.Millisecond)
	}
	return done
}

func (p *Player) dailyTaskInvadeN(limit int) int {
	if limit <= 0 {
		return 0
	}
	if limit > 3 {
		limit = 3
	}
	done := 0
	for i := 0; i < limit; i++ {
		raw, err := p.dailyRoundTrip(DAILY_INVADE_CHALLENGE_CMD, SERVER_INVADE_CHALLENGE, []byte{}, 4*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		done++
		time.Sleep(180 * time.Millisecond)
	}
	return done
}

func (p *Player) dailyTaskUniverseSkillN(limit int) int {
	if limit <= 0 {
		return 0
	}
	if limit > 3 {
		limit = 3
	}
	done := 0
	for i := 0; i < limit; i++ {
		req := pwVarintField(nil, 1, 1)
		raw, err := p.dailyRoundTrip(DAILY_UNIVERSE_SKILL_CMD, SERVER_UNIVERSE_SKILL_DRAW, req, 4*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		done++
		time.Sleep(150 * time.Millisecond)
	}
	return done
}

// dailyTaskWildBossFree executes at most 1 free WildBoss sweep (20733 -> 02dd, 0 Jade).
func (p *Player) dailyTaskWildBossFree() int {
	raw, err := p.dailyRoundTrip(DAILY_WILDBOSS_SWEEP_CMD, SERVER_DAILY_WILDBOSS_SWEEP, nil, 3500*time.Millisecond)
	if err != nil {
		return 0
	}
	if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
		return 1
	}
	return 0
}

// PeakDuelRunDailyModules (Module 2) runs ONLY the exact missing counts from 20809 (or falls back to safe free suite).
func (p *Player) PeakDuelRunDailyModules(cat PeakDuelCatalogSnapshot) string {
	needs := peakDuelComputeModuleNeeds(cat)
	useCatalog := len(cat.Tasks) > 0
	if !useCatalog {
		needs = map[string]int{
			"arena": 5, "bloodline": 3, "invade": 3,
			"homeland": 1, "universe": 2, "chop": 500, "wildboss": 1,
		}
	}
	var rb, bl, inv, hl, us, ch, wb int
	var wg sync.WaitGroup
	run := func(fn func()) {
		wg.Add(1)
		go func() { defer wg.Done(); fn() }()
	}
	if n := needs["arena"]; n > 0 {
		run(func() { rb = p.dailyTaskRankBattleN(n) })
	}
	if n := needs["bloodline"]; n > 0 {
		run(func() { bl = p.dailyTaskBloodlineN(n) })
	}
	if n := needs["invade"]; n > 0 {
		run(func() { inv = p.dailyTaskInvadeN(n) })
	}
	if n := needs["homeland"]; n > 0 {
		run(func() { hl = p.dailyTaskHomelandSelf10() })
	}
	if n := needs["universe"]; n > 0 {
		run(func() { us = p.dailyTaskUniverseSkillN(n) })
	}
	if n := needs["chop"]; n > 0 {
		run(func() { ch = p.dailyTaskChopN(n) })
	}
	if n := needs["wildboss"]; n > 0 {
		run(func() { wb = p.dailyTaskWildBossFree() })
	}
	wg.Wait()

	var parts []string
	if rb > 0 {
		parts = append(parts, fmt.Sprintf("Đấu Pháp %d", rb))
	}
	if bl > 0 {
		parts = append(parts, fmt.Sprintf("Huyết Mạch %d", bl))
	}
	if inv > 0 {
		parts = append(parts, fmt.Sprintf("Dị Thú %d", inv))
	}
	if hl > 0 {
		parts = append(parts, fmt.Sprintf("Phúc Địa %d", hl))
	}
	if us > 0 {
		parts = append(parts, fmt.Sprintf("Huyền Quyết %d", us))
	}
	if ch > 0 {
		parts = append(parts, fmt.Sprintf("Chặt cây %d", ch))
	}
	if wb > 0 {
		parts = append(parts, fmt.Sprintf("Yêu Vương %d", wb))
	}
	if len(parts) == 0 {
		return "Không còn NV Cơ Bản nào thiếu"
	}
	return strings.Join(parts, " · ")
}

// ─── Module 3: Union & Social Module ─────────────────────────────────────────

func (p *Player) PeakDuelRunUnionSocial() string {
	_ = p.PeakDuelSync()
	snap := p.PeakDuelSnapshotOf()

	// Trigger union daily info pulse (22117) so any claimable union daily tasks sync
	p.write(pack.Pack(S_BANG_SOINOI_INFO, []byte{}, p.UID))

	// Like up to 5 unliked match members (238111)
	liked := 0
	if snap.BattleID > 0 {
		for _, pid := range snap.MemberIDs {
			if snap.LikedIDs[pid] || liked >= 5 {
				continue
			}
			var req []byte
			req = pwVarintField(req, 1, uint64(pid))
			if snap.GroupID > 0 {
				req = pwVarintField(req, 2, uint64(snap.GroupID))
			}
			req = pwVarintField(req, 3, uint64(snap.BattleID))
			raw, err := p.dailyRoundTrip(PEAKDUEL_LIKE_CMD, SERVER_PEAKDUEL_LIKE, req, 3*time.Second)
			if err != nil {
				break
			}
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
				break
			}
			liked++
			time.Sleep(80 * time.Millisecond)
		}
	}

	// Worship Bảng Vàng (238121)
	worshipped := false
	if snap.CanWorship && !snap.Worshiped {
		var req []byte
		if snap.GroupID > 0 {
			req = pwVarintField(req, 1, uint64(snap.GroupID))
		}
		if raw, err := p.dailyRoundTrip(PEAKDUEL_WORSHIP_CMD, SERVER_PEAKDUEL_WORSHIP, req, 3*time.Second); err == nil {
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
				worshipped = true
			}
		}
	}

	return fmt.Sprintf("Bang & Xã Hội: Like %d · Bái lạy %v", liked, worshipped)
}

// ─── Module 4: Weekly Event Bridge (COPY 64 — Strictly 0 Jade) ───────────────

func (p *Player) PeakDuelRunEventBridge() string {
	var ran []string
	// 1. Đại Hội Luyện Đan (190) — 0 Jade free welfare
	if aid, ok := p.activeIDForType(pharmacyActivityType); ok && aid > 0 {
		_ = p.PharmacySafeWelfare()
		ran = append(ran, "Luyện Đan (0 Ngọc)")
	}
	// 2. Loạn Đấu Bang (53) — Milestones + Free packs only (buyJade=false)
	if aid, ok := p.ubResolveActivityID(); ok && aid > 0 {
		_ = p.UnionBattleClaimMilestones()
		_ = p.UnionBattleBuyPacks(true, false)
		ran = append(ran, "Loạn Đấu (0 Ngọc)")
	}
	// 3. Thí Luyện Đệ Tử (304) — Free welfare + free packs only (buyJade=false)
	if aid, ok := p.prResolveActID(); ok && aid > 0 {
		_ = p.PupilRogueWelfareAndPacks(true, false)
		ran = append(ran, "Thí Luyện Đệ Tử (0 Ngọc)")
	}
	// 4. Other open Phase-2 war events (Tứ Thánh 131, Thượng Cổ 175, Đại Náo 305, Ngự Khôi 321, Công Thành 60)
	for _, ev := range []struct {
		ty   int32
		name string
	}{
		{uawActivityType, "Công Thành"},
		{monoActivityType, "Tứ Thánh"},
		{wsActivityType, "Thượng Cổ"},
		{hbActivityType, "Đại Náo"},
		{puppetActivityType, "Ngự Khôi"},
	} {
		if aid, ok := p.activeIDForType(ev.ty); ok && aid > 0 {
			_ = p.BlindSweepAchievementsAndRanks(aid, nil)
			ran = append(ran, ev.name)
		}
	}
	if len(ran) == 0 {
		return "Cầu nối Sự Kiện: chưa có sự kiện tuần nào đang mở"
	}
	return "Cầu nối Sự Kiện (0 Ngọc): " + strings.Join(ran, " · ")
}

// ─── Module 5: Auto-Claimer (20503 + 238113) ─────────────────────────────────

var peakDuelAutoClaimer = struct {
	mu      sync.Mutex
	running map[string]bool
	cancels map[string]context.CancelFunc
	lastRun map[string]string
}{
	running: map[string]bool{},
	cancels: map[string]context.CancelFunc{},
	lastRun: map[string]string{},
}

func peakDuelAutoClaimState(leaderID string) (bool, string) {
	peakDuelAutoClaimer.mu.Lock()
	defer peakDuelAutoClaimer.mu.Unlock()
	return peakDuelAutoClaimer.running[leaderID], peakDuelAutoClaimer.lastRun[leaderID]
}

func (t *TeleBot) peakDuelToggleAutoClaimer(chatID int64, leaderID string, enable bool) string {
	peakDuelAutoClaimer.mu.Lock()
	if !enable {
		if c := peakDuelAutoClaimer.cancels[leaderID]; c != nil {
			c()
		}
		delete(peakDuelAutoClaimer.cancels, leaderID)
		peakDuelAutoClaimer.running[leaderID] = false
		peakDuelAutoClaimer.mu.Unlock()
		return "Đã tắt Tự động chốt điểm Vạn Minh (20p/lần)"
	}
	if peakDuelAutoClaimer.running[leaderID] {
		peakDuelAutoClaimer.mu.Unlock()
		return "Tự động chốt điểm Vạn Minh đang bật sẵn"
	}
	ctx, cancel := context.WithCancel(context.Background())
	peakDuelAutoClaimer.running[leaderID] = true
	peakDuelAutoClaimer.cancels[leaderID] = cancel
	peakDuelAutoClaimer.mu.Unlock()

	go func() {
		sweep := func() {
			accs := t.allManagedAccounts(leaderID)
			nAcc, nTasks := 0, 0
			for _, a := range accs {
				id, err := strconv.ParseInt(a.ID, 10, 64)
				if err != nil {
					continue
				}
				if v, ok := t.session.Load(id); ok {
					if pl, ok := v.(*Player); ok && pl.Running {
						nAcc++
						nTasks += pl.peakDuelClaimAllReadyTasks()
						_, _ = pl.dailyRoundTrip(PEAKDUEL_CLAIM_RECHARGE_CMD, SERVER_PEAKDUEL_CLAIM_RECHARGE, nil, 3*time.Second)
					}
				}
			}
			peakDuelAutoClaimer.mu.Lock()
			peakDuelAutoClaimer.lastRun[leaderID] = fmt.Sprintf("%s (%d acc · quét %d NV)", time.Now().In(ictZone).Format("15:04:05"), nAcc, nTasks)
			peakDuelAutoClaimer.mu.Unlock()
		}
		sweep()
		tk := time.NewTicker(20 * time.Minute)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				sweep()
			}
		}
	}()
	return "Đã bật Tự động chốt điểm Vạn Minh (quét 20503 + 238113 mỗi 20 phút, chống sót điểm cuối trận)"
}

// ─── Module 6: Smart Guess (238114..238116) & Vạn Minh Đạo Đài (238700..238713)

// peakDuelPickSafestGuess selects the option with highest Heat (community consensus).
func peakDuelPickSafestGuess(opts []PeakDuelGuessOption) (PeakDuelGuessOption, bool) {
	if len(opts) == 0 {
		return PeakDuelGuessOption{}, false
	}
	best := opts[0]
	for _, o := range opts[1:] {
		if o.Heat > best.Heat {
			best = o
		}
	}
	return best, true
}

func (p *Player) PeakDuelPlaceGuessSmart() string {
	_ = p.PeakDuelSync()
	snap := p.PeakDuelSnapshotOf()
	best, ok := peakDuelPickSafestGuess(snap.GuessOptions)
	if !ok {
		return "Chưa có cặp đấu dự đoán (chỉ mở trong GĐ Đỉnh Cao)"
	}
	return p.PeakDuelPlaceGuess(best.BattleID, best.UnionID, 0) + fmt.Sprintf(" [An toàn: %s · Heat %d]", best.UnionName, best.Heat)
}

type topFeastPlatform struct {
	OwnerID     int64
	SeatedCount int32
}

type topFeastScene struct {
	SeatedPlatformID int64
	AppliedOwnerIDs  map[int64]bool
	Platforms        []topFeastPlatform
}

// peakDuelHandleFeastEntrySync caches feastId from 238700 (TopFeastTimeEntrySyncMsg).
func (p *Player) peakDuelHandleFeastEntrySync(raw []byte) {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			// TopFeastTimeEntryMsg: f1=feastId (string)
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && styp == protowire.BytesType {
					fid, k := protowire.ConsumeString(sub)
					if k >= 0 && fid != "" {
						peakDuelFeastIDStore.Store(p, fid)
						return
					}
				}
				k := protowire.ConsumeFieldValue(sn, styp, sub)
				if k < 0 {
					break
				}
				sub = sub[k:]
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

func parseTopFeastEnterResp(raw []byte) (int32, topFeastScene) {
	var ret int32
	sc := topFeastScene{AppliedOwnerIDs: map[int64]bool{}}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			ret = int32(v)
			b = b[m:]
		} else if num == 2 && typ == protowire.BytesType {
			sceneBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			for len(sceneBytes) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sceneBytes)
				if snn < 0 {
					break
				}
				sceneBytes = sceneBytes[snn:]
				switch {
				case sn == 2 && styp == protowire.BytesType:
					// TopFeastTimePlatformSimpleMsg: f1=owner(PlayerBaseDataMsg{f1=playerId}), f3=seatedPlayerCount
					pbBytes, k := protowire.ConsumeBytes(sceneBytes)
					if k < 0 {
						return ret, sc
					}
					sceneBytes = sceneBytes[k:]
					var pl topFeastPlatform
					for len(pbBytes) > 0 {
						pn, ptyp, pnn := protowire.ConsumeTag(pbBytes)
						if pnn < 0 {
							break
						}
						pbBytes = pbBytes[pnn:]
						if pn == 1 && ptyp == protowire.BytesType {
							ow, ok := protowire.ConsumeBytes(pbBytes)
							if ok < 0 {
								break
							}
							pbBytes = pbBytes[ok:]
							pid, _, _, _ := parsePharmPlayerBaseData(ow)
							pl.OwnerID = pid
						} else if pn == 3 && ptyp == protowire.VarintType {
							v, ok := protowire.ConsumeVarint(pbBytes)
							if ok < 0 {
								break
							}
							pl.SeatedCount = int32(v)
							pbBytes = pbBytes[ok:]
						} else {
							ok := protowire.ConsumeFieldValue(pn, ptyp, pbBytes)
							if ok < 0 {
								break
							}
							pbBytes = pbBytes[ok:]
						}
					}
					if pl.OwnerID > 0 {
						sc.Platforms = append(sc.Platforms, pl)
					}
				case sn == 5 && styp == protowire.VarintType:
					v, k := protowire.ConsumeVarint(sceneBytes)
					if k < 0 {
						return ret, sc
					}
					sc.SeatedPlatformID = int64(v)
					sceneBytes = sceneBytes[k:]
				case sn == 9 && styp == protowire.VarintType:
					v, k := protowire.ConsumeVarint(sceneBytes)
					if k < 0 {
						return ret, sc
					}
					sc.AppliedOwnerIDs[int64(v)] = true
					sceneBytes = sceneBytes[k:]
				default:
					k := protowire.ConsumeFieldValue(sn, styp, sceneBytes)
					if k < 0 {
						return ret, sc
					}
					sceneBytes = sceneBytes[k:]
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
	return ret, sc
}

func selectTopFeastApplyTargets(sc topFeastScene, maxTotal int) []int64 {
	if sc.SeatedPlatformID > 0 {
		return nil
	}
	rem := maxTotal - len(sc.AppliedOwnerIDs)
	if rem <= 0 {
		return nil
	}
	cands := append([]topFeastPlatform(nil), sc.Platforms...)
	sort.SliceStable(cands, func(i, j int) bool {
		return cands[i].SeatedCount < cands[j].SeatedCount
	})
	var out []int64
	for _, c := range cands {
		if len(out) >= rem {
			break
		}
		if c.OwnerID <= 0 || sc.AppliedOwnerIDs[c.OwnerID] {
			continue
		}
		out = append(out, c.OwnerID)
	}
	return out
}

func encodeFeastStringField1(feastID string) []byte {
	if feastID == "" {
		return nil
	}
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, feastID)
	return b
}

// PeakDuelRunTopFeast (Module 6 — Vạn Minh Đạo Đài):
// Enters 238701, auto-applies up to 5 least-crowded platforms if not seated (238702),
// claims accumulated Khí Vận Đại Đạo (238704), and optionally opens Rương Vạn Minh (238713).
func (p *Player) PeakDuelRunTopFeast(openBoxes bool) string {
	feastID := ""
	if v, ok := peakDuelFeastIDStore.Load(p); ok {
		feastID, _ = v.(string)
	}
	raw, err := p.dailyRoundTrip(TOPFEAST_ENTER_CMD, SERVER_TOPFEAST_ENTER, encodeFeastStringField1(feastID), 4*time.Second)
	if err != nil {
		return "Đạo Đài chưa mở hoặc timeout"
	}
	ret, sc := parseTopFeastEnterResp(raw)
	if ret != 0 {
		return fmt.Sprintf("Đạo Đài chưa mở (ret=%d)", ret)
	}

	applied := 0
	for _, ownerID := range selectTopFeastApplyTargets(sc, 5) {
		var req []byte
		if feastID != "" {
			req = protowire.AppendTag(req, 1, protowire.BytesType)
			req = protowire.AppendString(req, feastID)
		}
		req = pwVarintField(req, 2, uint64(ownerID))
		if ar, aerr := p.dailyRoundTrip(TOPFEAST_APPLY_CMD, SERVER_TOPFEAST_APPLY, req, 3*time.Second); aerr == nil {
			if r, _ := tylooExtractFieldBytes(ar, 1); r == 0 {
				applied++
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	claimed := false
	if cr, cerr := p.dailyRoundTrip(TOPFEAST_CLAIM_CMD, SERVER_TOPFEAST_CLAIM, encodeFeastStringField1(feastID), 3*time.Second); cerr == nil {
		if r, _ := tylooExtractFieldBytes(cr, 1); r == 0 {
			claimed = true
		}
	}

	opened := 0
	if openBoxes {
		for _, batch := range []int32{10, 10, 10, 1, 1, 1, 1, 1} {
			req := pwVarintField(nil, 1, uint64(batch))
			dr, derr := p.dailyRoundTrip(TOPFEAST_LOTTERY_DRAW_CMD, SERVER_TOPFEAST_LOTTERY_DRAW, req, 3*time.Second)
			if derr != nil {
				break
			}
			if r, _ := tylooExtractFieldBytes(dr, 1); r != 0 {
				if batch == 10 {
					continue // not enough for 10, try 1
				}
				break
			}
			opened += int(batch)
			time.Sleep(120 * time.Millisecond)
		}
	}

	seatTxt := "Chưa có chỗ"
	if sc.SeatedPlatformID > 0 {
		seatTxt = fmt.Sprintf("Đang ngồi Đạo Đài #%d", sc.SeatedPlatformID)
	}
	return fmt.Sprintf("Đạo Đài (%s): xin +%d chỗ · thu Khí Vận %v · mở %d Rương", seatTxt, applied, claimed, opened)
}

// ─── Master Orchestrator: Smart Task-Driven All (Modules 1 → 5) ──────────────

func (p *Player) PeakDuelRunSmartAll() string {
	p.evLog("peakduel", "🚀 Bắt đầu chạy Thông Minh (Đọc NV 20809 -> Đủ module -> Chốt điểm)...")
	_ = p.PeakDuelSync()
	cat, _ := p.PeakDuelFetchTaskCatalog()

	// Run Modules 2, 3, 4 in parallel
	var m2, m3, m4 string
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); m2 = p.PeakDuelRunDailyModules(cat) }()
	go func() { defer wg.Done(); m3 = p.PeakDuelRunUnionSocial() }()
	go func() { defer wg.Done(); m4 = p.PeakDuelRunEventBridge() }()
	wg.Wait()

	// Module 5: Sweep all ready tasks (20503) + recharge batch (238113)
	time.Sleep(250 * time.Millisecond)
	claimed := p.peakDuelClaimAllReadyTasks()
	_, _ = p.dailyRoundTrip(PEAKDUEL_CLAIM_RECHARGE_CMD, SERVER_PEAKDUEL_CLAIM_RECHARGE, nil, 3*time.Second)
	_, _ = p.PeakDuelFetchTaskCatalog()
	_ = p.PeakDuelSync()

	msg := fmt.Sprintf("Xong Smart Vạn Minh: [%s] | [%s] | [%s] · Quét nhận %d NV", m2, m3, m4, claimed)
	p.evLog("peakduel", "✅ "+msg)
	return msg
}
