package tytd_go

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"tytd_go/internal/pack"
	"tytd_go/internal/proto"
	"tytd_go/internal/xiyoujs"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

const (
	XIYOU_WEAR_SKILL_CMD         = "000386c1" // 231105 {activityId, skillId}
	XIYOU_WEAR_PASSIVE_CMD       = "000386c2" // 231106 {activityId, passiveSkillIds[]}
	XIYOU_WEAR_RUNIC_CMD         = "000386c3" // 231107 {activityId, skillId, runicId}
	XIYOU_MAGIC_WEAPON_WEAR_CMD  = "000386cf" // 231119 {activityId, id}
	XIYOU_MAGIC_WEAPON_DATA_CMD  = "000386d3" // 231123 {activityId}

	SERVER_XIYOU_WEAR_SKILL        = "7981" // 31105
	SERVER_XIYOU_WEAR_PASSIVE      = "7982" // 31106
	SERVER_XIYOU_WEAR_RUNIC        = "7983" // 31107
	SERVER_XIYOU_MAGIC_WEAPON_WEAR = "798f" // 31119
	SERVER_XIYOU_MAGIC_WEAPON_DATA = "7993" // 31123

	xiyouGinsengItemID = int32(105280) // Nhân Sâm Tây Du
)

func (p *Player) evLog(tag, msg string) {
	log.Printf("[%s] [%s] %s", p.Username, tag, msg)
	if p.ChatID != 0 {
		recordEventLog(p.ChatID, fmt.Sprintf("%s (Tây Du): %s", p.Username, msg))
	}
}

// xiyouGinsengCount returns current Nhân Sâm count from XiYouPlayerDataMsg.Items.
func xiyouGinsengCount(info *proto.XiYouPlayerDataMsg) int64 {
	if info == nil {
		return 0
	}
	for _, it := range info.GetItems() {
		if it.GetItemId() == xiyouGinsengItemID {
			return it.GetItemCount()
		}
	}
	return 0
}

// xiyouSmartAttackTimes chooses 1 sâm/nhịp when user enabled lowSamMode,
// when Nhân Sâm is scarce, or when exp deficit to next realm far exceeds
// current Nhân Sâm (mirrors the smart 1-sâm climb mode).
func (p *Player) xiyouSmartAttackTimes() int32 {
	if p.xiyou.lowSamMode.Load() {
		return 1
	}
	realm := p.xiyou.realm.Load()
	expStr := p.xiyou.str(&p.xiyou.exp)
	ginseng := p.xiyou.ginseng.Load()
	hasSnap := p.xiyou.hasGinseng.Load()

	if !hasSnap {
		return xiyouAttackTimes
	}
	if ginseng <= 0 {
		return 1
	}
	need := xiyoujs.RealmExpNeed(realm)
	curExp, _ := strconv.ParseFloat(strings.TrimSpace(expStr), 64)
	expDeficit := need - curExp
	if expDeficit > 0 {
		estGinseng := int64(expDeficit / 10.0)
		if estGinseng > ginseng && ginseng < 5000 {
			if !p.xiyou.lowSamLogged.Swap(true) {
				p.evLog("taydu", fmt.Sprintf(
					"🌿 Chuyển chế độ 1 sâm/nhịp LEO ẢI (CG %d | thiếu %.0f exp ≈ %d sâm, hiện có %d sâm)",
					realm, expDeficit, estGinseng, ginseng))
			}
			return 1
		}
	}
	if ginseng < 500 {
		if !p.xiyou.lowSamLogged.Swap(true) {
			p.evLog("taydu", fmt.Sprintf(
				"🌿 Chuyển chế độ 1 sâm/nhịp tiết kiệm (CG %d | sâm còn %d)", realm, ginseng))
		}
		return 1
	}
	p.xiyou.lowSamLogged.Store(false)
	return xiyouAttackTimes
}

// xiyouFetchBagMagicWeapons queries 231123 to get unequipped Pháp Bảo in bag.
func (p *Player) xiyouFetchBagMagicWeapons(actID int32) []*proto.XiYouMagicWeaponDataMsg {
	raw, err := p.dailyRoundTrip(XIYOU_MAGIC_WEAPON_DATA_CMD, SERVER_XIYOU_MAGIC_WEAPON_DATA, tylooReqActID(actID), 5*time.Second)
	if err != nil {
		return nil
	}
	var out []*proto.XiYouMagicWeaponDataMsg
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			ret, m := protowire.ConsumeVarint(b)
			if m < 0 || ret != 0 {
				return nil
			}
			b = b[m:]
			continue
		}
		if num == 2 && typ == protowire.BytesType {
			entry, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			// XiYouUnDealMagicWeaponDataMsg: field 1 = XiYouMagicWeaponDataMsg
			eb := entry
			for len(eb) > 0 {
				enum, etyp, en := protowire.ConsumeTag(eb)
				if en < 0 {
					break
				}
				eb = eb[en:]
				if enum == 1 && etyp == protowire.BytesType {
					mwBytes, em := protowire.ConsumeBytes(eb)
					if em < 0 {
						break
					}
					var mw proto.XiYouMagicWeaponDataMsg
					if pb.Unmarshal(mwBytes, &mw) == nil && mw.GetId() > 0 {
						out = append(out, &mw)
					}
					break
				}
				em := protowire.ConsumeFieldValue(enum, etyp, eb)
				if em < 0 {
					break
				}
				eb = eb[em:]
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return out
}

// xiyouLoadoutSpec describes a mutable FREE loadout (Runes + Actives + Passives + Bag Pháp Bảo).
type xiyouLoadoutSpec struct {
	roleJSON   map[string]interface{}
	mwSwaps    map[int32]int64 // magicWeapon.type -> bag weapon id to wear
}

func cloneRoleMap(r map[string]interface{}) map[string]interface{} {
	c := map[string]interface{}{}
	b, _ := json.Marshal(r)
	_ = json.Unmarshal(b, &c)
	return c
}

func cloneMWMap(m map[int32]int64) map[int32]int64 {
	c := make(map[int32]int64, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

func xiyouSkillsOf(r map[string]interface{}) map[int32]struct {
	cur   int32
	owned []int32
} {
	out := map[int32]struct {
		cur   int32
		owned []int32
	}{}
	sl, _ := r["skills"].([]interface{})
	for _, s := range sl {
		sm, _ := s.(map[string]interface{})
		if sm == nil {
			continue
		}
		sidF, ok := sm["skillId"].(float64)
		if !ok {
			continue
		}
		sid := int32(sidF)
		var cur int32
		if c, ok := sm["currentRunicId"].(float64); ok {
			cur = int32(c)
		}
		var owned []int32
		rd, _ := sm["runicDatas"].([]interface{})
		for _, rdd := range rd {
			rm, _ := rdd.(map[string]interface{})
			if rm == nil {
				continue
			}
			if rid, ok := rm["runicId"].(float64); ok && int32(rid) > 0 {
				owned = append(owned, int32(rid))
			}
		}
		out[sid] = struct {
			cur   int32
			owned []int32
		}{cur: cur, owned: owned}
	}
	return out
}

func xiyouSetRunic(r map[string]interface{}, skill, runic int32) {
	sl, _ := r["skills"].([]interface{})
	for _, s := range sl {
		sm, _ := s.(map[string]interface{})
		if sm == nil {
			continue
		}
		if sid, ok := sm["skillId"].(float64); ok && int32(sid) == skill {
			if runic == 0 {
				delete(sm, "currentRunicId")
			} else {
				sm["currentRunicId"] = float64(runic)
			}
			return
		}
	}
}

func xiyouActiveOf(r map[string]interface{}) map[int32]int32 {
	out := map[int32]int32{}
	us, _ := r["useSkills"].([]interface{})
	for _, u := range us {
		if f, ok := u.(float64); ok && int32(f) > 0 {
			id := int32(f)
			out[id/1000] = id
		}
	}
	return out
}

func xiyouSetActive(r map[string]interface{}, typ, magic int32) {
	cur := xiyouActiveOf(r)
	cur[typ] = magic
	arr := make([]interface{}, 0, 5)
	for tp := int32(1); tp <= 5; tp++ {
		if v, ok := cur[tp]; ok {
			arr = append(arr, float64(v))
		}
	}
	r["useSkills"] = arr
}

func xiyouPassiveOf(r map[string]interface{}) []int32 {
	var out []int32
	ps, _ := r["passiveSkillIds"].([]interface{})
	for _, pv := range ps {
		if f, ok := pv.(float64); ok && int32(f) > 0 {
			out = append(out, int32(f))
		}
	}
	return out
}

func xiyouSwapMagicWeapon(r map[string]interface{}, mwJSON map[string]interface{}) {
	typF, _ := mwJSON["type"].(float64)
	typ := int32(typF)
	list, _ := r["magicWeapon"].([]interface{})
	replaced := false
	for i, item := range list {
		im, _ := item.(map[string]interface{})
		if im == nil {
			continue
		}
		if t, ok := im["type"].(float64); ok && int32(t) == typ {
			list[i] = mwJSON
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, mwJSON)
	}
	r["magicWeapon"] = list
}

func xiyouFormatLoadoutSummary(r map[string]interface{}, mwSwaps map[int32]int64) string {
	act := xiyouActiveOf(r)
	var use []int32
	for tp := int32(1); tp <= 5; tp++ {
		if v, ok := act[tp]; ok {
			use = append(use, v)
		}
	}
	pas := xiyouPassiveOf(r)
	sort.Slice(pas, func(i, j int) bool { return pas[i] < pas[j] })
	if len(mwSwaps) > 0 {
		return fmt.Sprintf("use=%v pas=%v (+%d Pháp Bảo)", use, pas, len(mwSwaps))
	}
	return fmt.Sprintf("use=%v pas=%v", use, pas)
}

// xiyouOptimizeBossLoadout evaluates the current loadout on multi-core Goja,
// searches FREE owned loadouts (Runes + Actives + Passives + Bag Pháp Bảo) if
// win-rate is 0%, applies the winning loadout to the account, and returns:
//   - canWin: true if either current or optimized loadout wins at least 1 offline seed
//   - updatedInfo: fresh server-truth XiYouPlayerDataMsg after applying swaps (or original)
//   - summary: human-readable status line
func (p *Player) xiyouOptimizeBossLoadout(ctx context.Context, actID, row, next int32, info *proto.XiYouPlayerDataMsg) (bool, *proto.XiYouPlayerDataMsg, string) {
	if info == nil {
		return false, nil, "không có DATA_INFO"
	}
	js0, err := protojson.Marshal(info)
	if err != nil {
		return false, info, fmt.Sprintf("marshal role lỗi: %v", err)
	}

	workers := xiyoujs.DefaultPoolWorkers()
	// Deterministic 50-seed probe for baseline win rate.
	evalSeeds := make([]int32, 50)
	rng := rand.New(rand.NewSource(int64(row)*997 + 1337))
	for i := range evalSeeds {
		evalSeeds[i] = rng.Int31n(900_000) + 10_000
	}

	p.evLog("taydu", fmt.Sprintf("=== TỚI BOSS %d → %d (lực %s) ===", row, next, info.GetPower()))
	baseStats, err := xiyoujs.EvalLoadout(ctx, js0, row, evalSeeds, workers)
	if err != nil && baseStats.Tested == 0 {
		return true, info, fmt.Sprintf("sim lỗi (%v) — chuyển sang săn seed trực tiếp", err)
	}
	p.evLog("taydu", fmt.Sprintf("📊 Boss %d: bộ hiện tại thắng %.1f%% (%d/%d seed | HP_TB %.1f%%, HP_Min %.1f%%)",
		row, baseStats.WinRate, baseStats.Wins, baseStats.Tested, baseStats.AvgHpLeftPct, baseStats.MinHpLeftPct))

	// If current loadout already wins offline, proceed straight to real seed farming!
	if baseStats.Wins > 0 {
		return true, info, fmt.Sprintf("Bộ hiện tại thắng %.1f%% (%d/%d)", baseStats.WinRate, baseStats.Wins, baseStats.Tested)
	}

	// Fetch bag Pháp Bảo (231123) for free swap candidates.
	bagMW := p.xiyouFetchBagMagicWeapons(actID)
	bagMWByType := map[int32][]map[string]interface{}{}
	bagMWID := map[int32][]int64{}
	for _, mw := range bagMW {
		raw, merr := protojson.Marshal(mw)
		if merr != nil {
			continue
		}
		m := map[string]interface{}{}
		if json.Unmarshal(raw, &m) == nil {
			tp := mw.GetType()
			bagMWByType[tp] = append(bagMWByType[tp], m)
			bagMWID[tp] = append(bagMWID[tp], mw.GetId())
		}
	}

	baseRole := map[string]interface{}{}
	if err := json.Unmarshal(js0, &baseRole); err != nil {
		return false, info, "unmarshal role lỗi"
	}

	skillsMap := xiyouSkillsOf(baseRole)
	var mutableSkills []int32
	for sid, sk := range skillsMap {
		if len(sk.owned) > 1 || (sk.cur == 0 && len(sk.owned) > 0) {
			mutableSkills = append(mutableSkills, sid)
		}
	}
	sort.Slice(mutableSkills, func(i, j int) bool { return mutableSkills[i] < mutableSkills[j] })

	realm := info.GetRealmId()
	actByType := map[int32][]int32{}
	var passivePool []int32
	for _, m := range xiyoujs.MagicRows() {
		if m.Unlock > realm {
			continue
		}
		if m.Type >= 1 && m.Type <= 5 {
			actByType[m.Type] = append(actByType[m.Type], m.ID)
		} else if m.Type == 6 {
			passivePool = append(passivePool, m.ID)
		}
	}
	var mwTypes []int32
	for tp := range bagMWByType {
		mwTypes = append(mwTypes, tp)
	}

	if len(mutableSkills) == 0 && len(actByType) == 0 && len(passivePool) < 2 && len(mwTypes) == 0 {
		msg := fmt.Sprintf("❌ Boss %d: 0/%d thắng (HP_TB %.1f%%, HP_Min %.1f%%) — không có bộ khác để đổi, thiếu lực!",
			row, baseStats.Tested, baseStats.AvgHpLeftPct, baseStats.MinHpLeftPct)
		p.evLog("taydu", msg)
		return false, info, msg
	}

	p.evLog("taydu", fmt.Sprintf("🧠 Đang tìm bộ tối ưu cho Boss %d (Go %d nhân + %d Pháp Bảo túi)...",
		row, workers, len(bagMW)))
	tSearch := time.Now()

	// Seed baseline with empty-rune fix first.
	startSpec := xiyouLoadoutSpec{roleJSON: cloneRoleMap(baseRole), mwSwaps: map[int32]int64{}}
	for sid, sk := range skillsMap {
		if sk.cur == 0 && len(sk.owned) > 0 {
			xiyouSetRunic(startSpec.roleJSON, sid, sk.owned[0])
		}
	}

	mutateSpec := func(from xiyouLoadoutSpec) xiyouLoadoutSpec {
		c := xiyouLoadoutSpec{
			roleJSON: cloneRoleMap(from.roleJSON),
			mwSwaps:  cloneMWMap(from.mwSwaps),
		}
		k := 1 + rng.Intn(3)
		for i := 0; i < k; i++ {
			lever := rng.Intn(4)
			switch lever {
			case 0: // Runic stone
				if len(mutableSkills) == 0 {
					continue
				}
				sid := mutableSkills[rng.Intn(len(mutableSkills))]
				opts := skillsMap[sid].owned
				xiyouSetRunic(c.roleJSON, sid, opts[rng.Intn(len(opts))])
			case 1: // Active magic (type 1..5)
				if len(actByType) == 0 {
					continue
				}
				tps := make([]int32, 0, len(actByType))
				for tp := range actByType {
					tps = append(tps, tp)
				}
				tp := tps[rng.Intn(len(tps))]
				opts := actByType[tp]
				xiyouSetActive(c.roleJSON, tp, opts[rng.Intn(len(opts))])
			case 2: // Passive skills (up to 3)
				if len(passivePool) < 2 {
					continue
				}
				cur := xiyouPassiveOf(c.roleJSON)
				if len(cur) == 0 {
					cur = []int32{passivePool[0]}
				}
				if len(cur) < 3 && len(passivePool) >= 3 {
					for len(cur) < 3 {
						cur = append(cur, passivePool[rng.Intn(len(passivePool))])
					}
				} else {
					cur[rng.Intn(len(cur))] = passivePool[rng.Intn(len(passivePool))]
				}
				seen := map[int32]bool{}
				arr := make([]interface{}, 0, 3)
				for _, v := range cur {
					if !seen[v] && len(arr) < 3 {
						seen[v] = true
						arr = append(arr, float64(v))
					}
				}
				c.roleJSON["passiveSkillIds"] = arr
			case 3: // Bag Pháp Bảo swap
				if len(mwTypes) == 0 {
					continue
				}
				tp := mwTypes[rng.Intn(len(mwTypes))]
				idx := rng.Intn(len(bagMWByType[tp]))
				xiyouSwapMagicWeapon(c.roleJSON, bagMWByType[tp][idx])
				c.mwSwaps[tp] = bagMWID[tp][idx]
			}
		}
		return c
	}

	// Stage 1: Fast screen on 10 probe seeds across 28 mutated candidates.
	probeSeeds := evalSeeds[:10]
	type scoredCand struct {
		spec  xiyouLoadoutSpec
		stats xiyoujs.EvalStats
		score float64
	}
	scoreOf := func(st xiyoujs.EvalStats) float64 {
		// Higher wins is always better; tie-break by lower AvgHpLeftPct & lower DeadCount.
		return float64(st.Wins)*1000.0 - st.AvgHpLeftPct*5.0 - float64(st.DeadCount)*2.0
	}

	best := scoredCand{spec: startSpec, stats: baseStats, score: scoreOf(baseStats)}
	archive := []scoredCand{best}

	const maxCandidates = 28
	for i := 0; i < maxCandidates; i++ {
		select {
		case <-ctx.Done():
			return false, info, "đã dừng tối ưu"
		default:
		}
		parent := best.spec
		if i%7 == 0 {
			parent = startSpec
		} else if len(archive) > 1 && rng.Intn(3) == 0 {
			parent = archive[rng.Intn(len(archive))].spec
		}
		cand := mutateSpec(parent)
		raw, _ := json.Marshal(cand.roleJSON)
		st, serr := xiyoujs.EvalLoadout(ctx, raw, row, probeSeeds, workers)
		if serr != nil && st.Tested == 0 {
			continue
		}
		sc := scoreOf(st)
		entry := scoredCand{spec: cand, stats: st, score: sc}
		if sc > best.score {
			best = entry
			archive = append(archive, entry)
			sort.Slice(archive, func(a, b int) bool { return archive[a].score > archive[b].score })
			if len(archive) > 5 {
				archive = archive[:5]
			}
		}
		// Early exit once we find a strong winner (≥3/10 wins on probe seeds).
		if best.stats.Wins >= 3 {
			break
		}
	}

	// Stage 2: Full verification of the best candidate on all 50 seeds.
	bestRaw, _ := json.Marshal(best.spec.roleJSON)
	fullStats, _ := xiyoujs.EvalLoadout(ctx, bestRaw, row, evalSeeds, workers)
	elapsed := time.Since(tSearch).Round(100 * time.Millisecond)

	if fullStats.Wins == 0 {
		msg := fmt.Sprintf("❌ Bộ mạnh nhất tìm ra vẫn 0/%d (%v | HP_TB %.2f%%, HP_Min %.2f%%) — thiếu lực!",
			fullStats.Tested, elapsed, fullStats.AvgHpLeftPct, fullStats.MinHpLeftPct)
		p.evLog("taydu", msg)
		return false, info, msg
	}

	p.evLog("taydu", fmt.Sprintf("✅ Tìm được bộ thắng %d/%d (%v): %s",
		fullStats.Wins, fullStats.Tested, elapsed, xiyouFormatLoadoutSummary(best.spec.roleJSON, best.spec.mwSwaps)))

	// Apply FREE wear ops to live account.
	applied := p.xiyouApplyLoadout(actID, baseRole, best.spec)
	if !applied {
		p.evLog("taydu", "⚠️ Không thể lắp đủ bộ mới — tiếp tục thử với bộ hiện tại")
	}

	// Re-fetch server-truth DATA_INFO after equipping new loadout.
	freshInfo := p.xiyouFetchDataInfoSync(actID)
	if freshInfo != nil {
		info = freshInfo
		p.xiyouFoldPlayerData(freshInfo)
	}
	p.evLog("taydu", fmt.Sprintf("🪄 Đã lắp bộ mới: %s | lực=%s | tỉ lệ thắng ~%.1f%%",
		xiyouFormatLoadoutSummary(best.spec.roleJSON, best.spec.mwSwaps), info.GetPower(), fullStats.WinRate))
	return true, info, fmt.Sprintf("Đã tối ưu bộ thắng %.1f%% (%d/%d)", fullStats.WinRate, fullStats.Wins, fullStats.Tested)
}

func (p *Player) xiyouApplyLoadout(actID int32, baseRole map[string]interface{}, target xiyouLoadoutSpec) bool {
	okAll := true
	// 1) Active magics (231105)
	baseAct := xiyouActiveOf(baseRole)
	wantAct := xiyouActiveOf(target.roleJSON)
	for tp := int32(1); tp <= 5; tp++ {
		if w, ok := wantAct[tp]; ok && baseAct[tp] != w {
			b, _ := pb.Marshal(&proto.XiYouWearSkillReq{ActivityId: actID, SkillId: w})
			if _, err := p.dailyRoundTrip(XIYOU_WEAR_SKILL_CMD, SERVER_XIYOU_WEAR_SKILL, b, 5*time.Second); err != nil {
				okAll = false
			}
			time.Sleep(120 * time.Millisecond)
		}
	}
	// 2) Passive skills (231106)
	basePas := xiyouPassiveOf(baseRole)
	wantPas := xiyouPassiveOf(target.roleJSON)
	sort.Slice(basePas, func(i, j int) bool { return basePas[i] < basePas[j] })
	sort.Slice(wantPas, func(i, j int) bool { return wantPas[i] < wantPas[j] })
	if fmt.Sprint(basePas) != fmt.Sprint(wantPas) && len(wantPas) > 0 {
		b, _ := pb.Marshal(&proto.XiYouWearPassiveSkillReq{ActivityId: actID, PassiveSkillIds: wantPas})
		if _, err := p.dailyRoundTrip(XIYOU_WEAR_PASSIVE_CMD, SERVER_XIYOU_WEAR_PASSIVE, b, 5*time.Second); err != nil {
			okAll = false
		}
		time.Sleep(120 * time.Millisecond)
	}
	// 3) Runic stones (231107)
	baseSk := xiyouSkillsOf(baseRole)
	wantSk := xiyouSkillsOf(target.roleJSON)
	for sid, wsk := range wantSk {
		if bsk, ok := baseSk[sid]; !ok || bsk.cur != wsk.cur {
			if wsk.cur > 0 {
				b, _ := pb.Marshal(&proto.XiYouSkillWearRunicReq{ActivityId: actID, SkillId: sid, RunicId: wsk.cur})
				if _, err := p.dailyRoundTrip(XIYOU_WEAR_RUNIC_CMD, SERVER_XIYOU_WEAR_RUNIC, b, 5*time.Second); err != nil {
					okAll = false
				}
				time.Sleep(120 * time.Millisecond)
			}
		}
	}
	// 4) Bag Pháp Bảo (231119)
	for _, mwID := range target.mwSwaps {
		if mwID <= 0 {
			continue
		}
		b, _ := pb.Marshal(&proto.XiYouMagicWeaponWearReq{ActivityId: actID, Id: mwID})
		if _, err := p.dailyRoundTrip(XIYOU_MAGIC_WEAPON_WEAR_CMD, SERVER_XIYOU_MAGIC_WEAPON_WEAR, b, 5*time.Second); err != nil {
			okAll = false
		}
		time.Sleep(120 * time.Millisecond)
	}
	return okAll
}

func (p *Player) xiyouFetchDataInfoSync(actID int32) *proto.XiYouPlayerDataMsg {
	p.xiyou.chans()
	body, _ := pb.Marshal(&proto.XiYouPlayerDataInfoReq{ActivityId: actID})
	p.write(pack.Pack(XIYOU_DATA_INFO_CMD, body, p.UID))
	select {
	case <-p.ctx.Done():
		return nil
	case info := <-p.xiyou.infoCh:
		return info
	case <-time.After(8 * time.Second):
		return nil
	}
}

// XiYouSimulateAndOptimizeBoss runs one-shot offline boss simulation + loadout
// optimization (and pushes the boss if winnable) on demand from the Web UI.
func (p *Player) XiYouSimulateAndOptimizeBoss() string {
	actID := p.xiyouResolveActID()
	if actID == 0 {
		return "Tây Du Phục Ma chưa mở"
	}
	// Quick upgrade equipment/realm/runes before boss simulation.
	p.xiyouAutoUpgradeQuiet(actID)
	info := p.xiyouFetchDataInfoSync(actID)
	if info == nil {
		return "Không lấy được dữ liệu nhân vật (DATA_INFO timeout)"
	}
	p.xiyouFoldPlayerData(info)
	cur := info.GetProgress()
	st, ok := xiyouStageTable()[cur]
	if !ok || st.next == 0 {
		return fmt.Sprintf("Ải %d hiện chưa phải ải Boss kế tiếp", cur)
	}
	if !xiyouIsBossRow(xiyouStageTable(), cur) {
		return fmt.Sprintf("Ải %d đang là ải thường (chưa tới Boss) — hãy bật Chính Tuyến để leo lên Boss", cur)
	}
	ctx, cancel := context.WithTimeout(p.ctx, 90*time.Second)
	defer cancel()
	canWin, _, summary := p.xiyouOptimizeBossLoadout(ctx, actID, cur, st.next, info)
	if !canWin {
		return summary
	}
	won, _ := p.xiyouBossSim(actID, cur, st.next)
	if won {
		return fmt.Sprintf("🏆 Đã tối ưu & QUA BOSS %d → %d!", cur, st.next)
	}
	log.Printf("[%s] [XiYou] tối ưu xong (%s) nhưng lượt săn seed chưa chốt được", p.Username, summary)
	return summary + " — đã lắp bộ mới, bật Chính Tuyến để săn tiếp seed thật"
}
