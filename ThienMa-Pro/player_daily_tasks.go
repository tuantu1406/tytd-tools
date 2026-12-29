package tytd_go

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

// Reusable 6-task Event Daily Missions suite (verified from official H5 client & protos):
//   1. Chặt cây 500 lần (S_CHAT_CAY, auto-equip/sell via dealChopDrops)
//   2. Khiêu chiến Đấu Pháp 5 lần (20410 -> 019a, 20412 -> 019c, free attempts only)
//   3. Kích hoạt Huyết Mạch 3 lần (20622 -> 026e, auto-delete/dissolve via 20623 -> 026f)
//   4. Khiêu chiến Dị Thú Xâm Lược 3 lần (21401 -> 0579)
//   5. Thu thập đạo cụ 10 lần tại Phúc Địa bản thân (21052 -> 041c, 21060 -> 0424 dispatch+recall x10, 21063 leave)
//   6. Huyền Quyết Thế Giới Nhỏ lĩnh ngộ 2 lần (214308 -> 37e4)
//   7. Quét nhận toàn bộ thưởng Nhiệm Vụ Ngày của sự kiện.

const (
	DAILY_RANK_BATTLE_LIST_CMD  = "00004fba" // 20410 -> 019a
	DAILY_RANK_BATTLE_FIGHT_CMD = "00004fbc" // 20412 -> 019c
	DAILY_INVADE_CHALLENGE_CMD  = "00005399" // 21401 -> 0579
	DAILY_UNIVERSE_SKILL_CMD    = "00034524" // 214308 -> 37e4
	DAILY_HOMELAND_LEAVE_CMD    = "00005247" // 21063

	SERVER_RANK_BATTLE_LIST      = "019a"
	SERVER_RANK_BATTLE_CHALLENGE = "019c"
	SERVER_INVADE_CHALLENGE      = "0579"
	SERVER_UNIVERSE_SKILL_DRAW   = "37e4"
	SERVER_HOMELAND_DISPATCH     = "0424"
)

func (p *Player) dailyRoundTrip(cmdHex, respHex string, body []byte, timeout time.Duration) ([]byte, error) {
	p.ClMu.Lock()
	if p.clChans == nil {
		p.clChans = make(map[string]chan []byte)
	}
	ch := make(chan []byte, 1)
	p.clChans[respHex] = ch
	p.ClMu.Unlock()

	defer func() {
		p.ClMu.Lock()
		if p.clChans[respHex] == ch {
			delete(p.clChans, respHex)
		}
		p.ClMu.Unlock()
	}()

	p.write(pack.Pack(cmdHex, body, p.UID))
	select {
	case data := <-ch:
		return data, nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("timeout %s", respHex)
	case <-p.ctx.Done():
		return nil, fmt.Errorf("context cancelled")
	}
}

// dailyTaskRankBattle5 challenges Arena (Đấu Pháp) up to 5 free times.
func (p *Player) dailyTaskRankBattle5() int {
	_, _ = p.dailyRoundTrip(DAILY_RANK_BATTLE_LIST_CMD, SERVER_RANK_BATTLE_LIST, []byte{}, 3*time.Second)
	done := 0
	for i := 0; i < 5; i++ {
		// RankBattleChallengeReq { required int32 index = 1; }
		req := pwVarintField(nil, 1, uint64(i))
		raw, err := p.dailyRoundTrip(DAILY_RANK_BATTLE_FIGHT_CMD, SERVER_RANK_BATTLE_CHALLENGE, req, 4*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		done++
		time.Sleep(180 * time.Millisecond)
	}
	return done
}

// dailyTaskBloodline3 rolls Huyết Mạch 3 times and automatically dissolves/deletes each result.
func (p *Player) dailyTaskBloodline3() int {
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
	for i := 0; i < 3; i++ {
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
		time.Sleep(300 * time.Millisecond)
	}
	return done
}

// dailyTaskInvade3 challenges Dị Thú Xâm Lược up to 3 free times.
func (p *Player) dailyTaskInvade3() int {
	done := 0
	for i := 0; i < 3; i++ {
		raw, err := p.dailyRoundTrip(DAILY_INVADE_CHALLENGE_CMD, SERVER_INVADE_CHALLENGE, []byte{}, 4*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		done++
		time.Sleep(180 * time.Millisecond)
	}
	return done
}

// dailyTaskUniverseSkill2 draws Huyền Quyết Thế Giới Nhỏ 2 times.
func (p *Player) dailyTaskUniverseSkill2() int {
	done := 0
	for i := 0; i < 2; i++ {
		// UniverseSkillDrawReq { required int32 times = 1; }
		req := pwVarintField(nil, 1, 1)
		raw, err := p.dailyRoundTrip(DAILY_UNIVERSE_SKILL_CMD, SERVER_UNIVERSE_SKILL_DRAW, req, 4*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		done++
		time.Sleep(150 * time.Millisecond)
	}
	return done
}

// Keep the server position, including zero. Distance (field 3) is not a timestamp.
func parseHomelandRewardPositions(raw []byte) []int32 {
	var out []int32
	home := pdBytes(raw, 1)
	seen := map[int32]bool{}
	for len(home) > 0 {
		tag, kind, size := protowire.ConsumeTag(home)
		if size < 0 {
			return nil
		}
		home = home[size:]
		n := protowire.ConsumeFieldValue(tag, kind, home)
		if n < 0 {
			return nil
		}
		if tag == 2 && kind == protowire.BytesType {
			node, m := protowire.ConsumeBytes(home)
			if m < 0 {
				return nil
			}
			pos, ok := pdInt(node, 4)
			finish, _ := pdInt(node, 8)
			if ok && pos <= 5 && len(pdBytes(node, 1)) > 0 && len(pdBytes(node, 6)) == 0 && len(pdBytes(node, 7)) == 0 && finish == 0 && !seen[int32(pos)] {
				out = append(out, int32(pos))
				seen[int32(pos)] = true
			}
		}
		home = home[n:]
	}
	return out
}

func homelandDispatchReq(playerID int64, pos, workerNum int32) []byte {
	// HomelandDispatchWorkerReq { required int64 playerId = 1; required int32 pos = 2; required int32 workerNum = 3; }
	var b []byte
	b = pwVarintField(b, 1, uint64(playerID))
	b = pwVarintField(b, 2, uint64(pos))
	b = pwVarintField(b, 3, uint64(workerNum))
	return b
}

// Assign one available worker to a real node. Never recall an existing collection.
func (p *Player) dailyTaskHomelandSelf10() int {
	if p.pdPaused.Load() || !pdInHours(p.policy().mouse, time.Now()) {
		return 0
	}
	raw, err := p.dailyRoundTrip(S_HOMELAND_ENTER, SERVER_MY_HOMELAND_INFO, pwVarintField(nil, 1, uint64(p.UID)), 4*time.Second)
	if err != nil {
		return 0
	}
	defer p.write(pack.Pack(DAILY_HOMELAND_LEAVE_CMD, nil, p.UID))
	positions := parseHomelandRewardPositions(raw)
	if len(positions) == 0 {
		p.pdMark("Chuột", "Không có ô trống đã xác minh")
		return 0
	}
	result, err := p.dailyRoundTrip(CHAYCHUOT_PHUCDIA_CMD, SERVER_HOMELAND_DISPATCH, homelandDispatchReq(int64(p.UID), positions[0], 1), 4*time.Second)
	if err != nil {
		p.pdMark("Chuột", "Chưa có phản hồi")
		return 0
	}
	if ret, ok := pdInt(result, 1); ok && ret == 0 {
		return 1
	}
	return 0
}

func (p *Player) dailyTaskChop500() int {
	p.setChopStop(false)
	chopped := 0
	for chopped < 500 {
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

// RunEventDailyMissionsSuite executes all 6 daily missions (Đấu Pháp 5 · Huyết Mạch 3 ·
// Dị Thú 3 · Phúc Địa bản thân 1 · Thế Giới Nhỏ 2 · Chặt cây 500) in parallel and then sweeps
// all event daily mission rewards for actType (e.g., 150 Thương Đồ -> +60 Huyền Tinh).
func (p *Player) RunEventDailyMissionsSuite(actType int32) string {
	var arenaN, bloodN, invadeN, hlN, uniN, chopN int
	var wg sync.WaitGroup
	wg.Add(6)
	go func() { defer wg.Done(); arenaN = p.dailyTaskRankBattle5() }()
	go func() { defer wg.Done(); bloodN = p.dailyTaskBloodline3() }()
	go func() { defer wg.Done(); invadeN = p.dailyTaskInvade3() }()
	go func() { defer wg.Done(); hlN = p.dailyTaskHomelandSelf10() }()
	go func() { defer wg.Done(); uniN = p.dailyTaskUniverseSkill2() }()
	go func() { defer wg.Done(); chopN = p.dailyTaskChop500() }()
	wg.Wait()

	parts := []string{
		fmt.Sprintf("Đấu Pháp %d/5", arenaN),
		fmt.Sprintf("Huyết Mạch %d/3", bloodN),
		fmt.Sprintf("Dị Thú %d/3", invadeN),
		fmt.Sprintf("Phúc Địa · đã điều %d chuột", hlN),
		fmt.Sprintf("Thế Giới Nhỏ %d/2", uniN),
		fmt.Sprintf("Chặt cây %d/500", chopN),
	}

	claimed := 0
	if aid, ok := p.activeIDForType(actType); ok && aid > 0 {
		time.Sleep(200 * time.Millisecond)
		var conds []*proto.ActivityConditionConfig
		if actType == skyTradeActivityType {
			c := p.stEx()
			c.mu.Lock()
			conds = c.condCfgs
			c.mu.Unlock()
		}
		claimed = p.BlindSweepAchievementsAndRanks(aid, conds)
	}
	return fmt.Sprintf("Xong NV Ngày (%s) · Nhận %d mốc thưởng", strings.Join(parts, " · "), claimed)
}
