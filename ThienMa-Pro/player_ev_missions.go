package tytd_go

import (
	"fmt"
	"sort"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	pb "google.golang.org/protobuf/proto"
)

// buildCondRewardArrBatches groups conditionIds by condition Type (sorted ascending
// within each type) and chunks each group into ReqGetActivityConditionRewardByArr
// payloads (max 25 per batch). Grouping by type is essential because the server
// claims rungs in order and stops at the first unreached conditionId (ret=203).
func buildCondRewardArrBatches(aid int32, condCfgs []*proto.ActivityConditionConfig) []*proto.ReqGetActivityConditionRewardByArr {
	byType := map[int32][]int32{}
	var types []int32
	for _, c := range condCfgs {
		cid := c.GetConditionId()
		ct := c.GetType()
		if cid <= 0 || ct == 84 || cid >= 20000 {
			continue
		}
		if _, ok := byType[ct]; !ok {
			types = append(types, ct)
		}
		byType[ct] = append(byType[ct], cid)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	var batches []*proto.ReqGetActivityConditionRewardByArr
	for _, ct := range types {
		ids := byType[ct]
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for i := 0; i < len(ids); i += 25 {
			end := i + 25
			if end > len(ids) {
				end = len(ids)
			}
			refs := make([]*proto.AcitivityConditionDataArr, 0, end-i)
			for _, cid := range ids[i:end] {
				refs = append(refs, &proto.AcitivityConditionDataArr{
					ActivityId:  pb.Int32(aid),
					ConditionId: pb.Int32(cid),
				})
			}
			batches = append(batches, &proto.ReqGetActivityConditionRewardByArr{
				ActivityDataList: refs,
			})
		}
	}
	return batches
}

// BlindSweepAchievementsAndRanks implements rule.md Section 0.2:
//   - 21045 (cross-server union recharge milestones: type==84 or conditionId>=20000)
//   - 21033 (one call per distinct milestone/task type to batch-settle ready rows)
//   - 21022 (generic achievement array claim grouped by type via ReqGetActivityConditionRewardByArr)
//   - 21006 (season rank reward claim for rankType=1 personal, rankType=2 union)
// Never gates on stale local progress counters — server is the sole arbiter and all
// claims are idempotent and free (0 items spent).
func (p *Player) BlindSweepAchievementsAndRanks(aid int32, condCfgs []*proto.ActivityConditionConfig) int {
	if aid <= 0 {
		return 0
	}
	claimed := 0
	seenTypes := map[int32]bool{}
	for _, c := range condCfgs {
		cid := c.GetConditionId()
		ct := c.GetType()
		if ct == 84 || cid >= 20000 {
			req, err := pb.Marshal(&proto.ReceiveCrossUnionRechargeRewardReq{
				ActivityId:  pb.Int32(aid),
				ConditionId: pb.Int32(cid),
			})
			if err == nil {
				p.write(pack.Pack(ACTIVITY_CROSS_RECHARGE_CMD, req, p.UID))
				claimed++
				time.Sleep(30 * time.Millisecond)
			}
		} else {
			if !seenTypes[ct] && ct > 0 {
				seenTypes[ct] = true
				req, err := pb.Marshal(&proto.ReqGetActivityConditionReward{
					ActivityId:  pb.Int32(aid),
					ConditionId: pb.Int32(ct),
				})
				if err == nil {
					p.write(pack.Pack(ACTIVITY_TOKEN_REWARD_CMD, req, p.UID))
					claimed++
					time.Sleep(30 * time.Millisecond)
				}
			}
		}
	}
	// 21022: batch-claim achievement panel rows grouped by type using official proto schema
	for _, batch := range buildCondRewardArrBatches(aid, condCfgs) {
		if b, err := pb.Marshal(batch); err == nil {
			p.write(pack.Pack(ACTIVITY_COND_REWARD_ARR_CMD, b, p.UID))
			claimed++
			time.Sleep(30 * time.Millisecond)
		}
	}
	// 21006: claim personal (rankType=1) and union (rankType=2) rank rewards (free & idempotent)
	for _, rt := range []int32{1, 2} {
		var b []byte
		b = pwVarintField(b, 1, uint64(aid))
		b = pwVarintField(b, 2, uint64(rt))
		p.write(pack.Pack(ACTIVITY_RANK_REWARD_CMD, b, p.UID))
		time.Sleep(30 * time.Millisecond)
	}
	return claimed
}

// DoEventDailyMissions automatically performs the free daily missions that grant
// event items/stamina/dice for actType, then runs a blind sweep of all task,
// milestone, and achievement rewards (21045 + 21033 + 21022 + 21006) — strictly
// NEVER consuming paid or banned items.
func (p *Player) DoEventDailyMissions(actType int32) string {
	aid, ok := p.activeIDForType(actType)
	if !ok || aid <= 0 {
		return "Sự kiện hiện chưa mở"
	}
	// Pull latest 21003 config so conditionConfig/mallConfig are populated.
	p.activityPull(aid)
	time.Sleep(300 * time.Millisecond)

	var steps []string
	switch actType {
	case monoActivityType:
		_ = p.MonopolyAssistAndRescue()
		_, _ = p.phase2RoundTrip(MONO_MONSTER_REWARD, SERVER_MONO_MONSTER_RWD, tylooReqActID(aid), 3*time.Second)
		b := p.MonopolyClaimBlessings()
		_, _ = p.phase2RoundTrip(MONO_WORSHIP_CMD, SERVER_MONO_WORSHIP, tylooReqActID(aid), 3*time.Second)
		steps = append(steps, fmt.Sprintf("Tế lễ + Hỗ trợ bang + Quà Thủ Vệ + %d Phúc Duyên", b))
	case puppetActivityType:
		_ = p.PuppetAssistAndRescue()
		_ = p.PuppetResolveAndClaimBox()
		steps = append(steps, "Hỗ trợ bang + Tách đồ mở rương")
	case tylooActivityType:
		_ = p.TylooSlaveRevoltAndRescue()
		_ = p.TylooClaimBlessings()
		steps = append(steps, "Giải cứu bang + Nhận Phúc Nguyên")
	case skyTradeActivityType:
		p.skyTradeReport(aid)
		_ = p.SkyTradeAutoLiquid()
		steps = append(steps, "Báo giá cảng + Tưới/Nhận Linh Dịch")
	case 305:
		_ = p.HeavenBattleDailyWelfare()
		steps = append(steps, "Tế lễ + Nhận quà ô/rương")
	case uawActivityType:
		_, _ = p.phase2RoundTrip(UAW_WORSHIP_CMD, SERVER_UAW_WORSHIP, tylooReqActID(aid), 3*time.Second)
		_, _ = p.phase2RoundTrip(UAW_BET_REWARD_CMD, SERVER_UAW_BET_REWARD, tylooReqActID(aid), 3*time.Second)
		steps = append(steps, "Tế lễ + Dự đoán")
	case 175:
		_ = p.WarSeasonSignIn()
		_ = p.WarSeasonClaimManorBonus()
		steps = append(steps, "Điểm danh + Thưởng lãnh địa")
	}

	// Buy 0-cost/AD/Jade shop items (completes daily AD/pack missions) + blind sweep all achievements/milestones.
	var bought, claimed int
	switch actType {
	case tylooActivityType:
		st := p.tylooEnsure()
		st.mu.Lock()
		malls, conds := st.mallCfgs, st.condCfgs
		st.mu.Unlock()
		bought, claimed = p.genericWelfareCore(aid, malls, conds, true)
	case skyTradeActivityType:
		st := p.stEx()
		st.mu.Lock()
		malls, conds := st.mallCfgs, st.condCfgs
		st.mu.Unlock()
		bought, claimed = p.genericWelfareCore(aid, malls, conds, true)
	default:
		bought, claimed = p.phase2RunGeneric21003(actType, aid)
	}
	if mt := backendMallTypeForEvent(actType); mt > 0 {
		bm, _, _ := p.BuyBackendMallFreeAndJade(mt, 0)
		bought += bm
	}
	var note string
	if len(steps) > 0 {
		note = steps[0] + " · "
	}
	return fmt.Sprintf("Làm nhiệm vụ xong (%sNhận %d mốc/thành tựu, mua %d gói Free/Ngọc)", note, claimed, bought)
}
