package tytd_go

import (
	"fmt"
	"strings"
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
		time.Sleep(450 * time.Millisecond)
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
			time.Sleep(300 * time.Millisecond)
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
		time.Sleep(500 * time.Millisecond)
		clearPending()
		time.Sleep(800 * time.Millisecond)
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
		time.Sleep(450 * time.Millisecond)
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
		time.Sleep(350 * time.Millisecond)
	}
	return done
}

// parseHomelandRewardPositions extracts resource node positions (HomelandRewardMsg.pos = f4)
// from HomelandEnterResp { optional HomelandMsg homeland = 1; } -> HomelandMsg { repeated HomelandRewardMsg reward = 2; }.
func parseHomelandRewardPositions(raw []byte) []int32 {
	var positions []int32
	_, hl := tylooExtractFieldBytes(raw, 1)
	if len(hl) == 0 {
		return nil
	}
	b := hl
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
			if pos, _ := tylooExtractFieldBytes(sub, 4); pos > 0 {
				positions = append(positions, pos)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return positions
}

func homelandDispatchReq(playerID int64, pos, workerNum int32) []byte {
	// HomelandDispatchWorkerReq { required int64 playerId = 1; required int32 pos = 2; required int32 workerNum = 3; }
	var b []byte
	b = pwVarintField(b, 1, uint64(playerID))
	b = pwVarintField(b, 2, uint64(pos))
	b = pwVarintField(b, 3, uint64(workerNum))
	return b
}

// dailyTaskHomelandSelf10 enters ONLY the player's OWN Homeland (never explores other players),
// dispatches 1 mouse to collect a local resource node and immediately recalls it (workerNum=0),
// repeating 10 times so the daily mission "Thu thập đạo cụ 10 lần tại Phúc Địa" completes instantly.
func (p *Player) dailyTaskHomelandSelf10() int {
	enterReq := pwVarintField(nil, 1, uint64(p.UID))
	raw, err := p.dailyRoundTrip(S_HOMELAND_ENTER, SERVER_MY_HOMELAND_INFO, enterReq, 4*time.Second)
	var positions []int32
	if err == nil {
		positions = parseHomelandRewardPositions(raw)
	}
	if len(positions) == 0 {
		positions = []int32{1, 2, 3, 4, 5, 6}
	}
	defer func() {
		p.write(pack.Pack(DAILY_HOMELAND_LEAVE_CMD, []byte{}, p.UID))
	}()

	done := 0
	// Pick first valid node in own homeland; repeat dispatch (workerNum=1) + immediate recall (workerNum=0) 10 times.
	targetPos := positions[0]
	for i := 0; i < 10; i++ {
		dispRaw, err := p.dailyRoundTrip(CHAYCHUOT_PHUCDIA_CMD, SERVER_HOMELAND_DISPATCH,
			homelandDispatchReq(int64(p.UID), targetPos, 1), 3*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(dispRaw, 1)
		if ret != 0 {
			// Try another node position in own homeland if this slot was busy/empty
			if i == 0 && len(positions) > 1 {
				positions = positions[1:]
				targetPos = positions[0]
				i--
				continue
			}
			break
		}
		time.Sleep(250 * time.Millisecond)
		// Immediately recall (DoRecall: workerNum=0)
		_, _ = p.dailyRoundTrip(CHAYCHUOT_PHUCDIA_CMD, SERVER_HOMELAND_DISPATCH,
			homelandDispatchReq(int64(p.UID), targetPos, 0), 3*time.Second)
		done++
		time.Sleep(250 * time.Millisecond)
	}
	return done
}

// dailyTaskChop500 chops up to 500 times using maxChopTimes() per burst (auto-equip/sell runs via dealChopDrops).
func (p *Player) dailyTaskChop500() int {
	p.setChopStop(false)
	chopped := 0
	for chopped < 500 {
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
		time.Sleep(550 * time.Millisecond)
	}
	return chopped
}

// RunEventDailyMissionsSuite executes all 6 daily missions (Đấu Pháp 5 · Huyết Mạch 3 ·
// Dị Thú 3 · Phúc Địa bản thân 10 · Thế Giới Nhỏ 2 · Chặt cây 500) and then sweeps
// all event daily mission rewards for actType (e.g., 150 Thương Đồ -> +60 Huyền Tinh).
func (p *Player) RunEventDailyMissionsSuite(actType int32) string {
	var parts []string

	arenaN := p.dailyTaskRankBattle5()
	parts = append(parts, fmt.Sprintf("Đấu Pháp %d/5", arenaN))

	bloodN := p.dailyTaskBloodline3()
	parts = append(parts, fmt.Sprintf("Huyết Mạch %d/3", bloodN))

	invadeN := p.dailyTaskInvade3()
	parts = append(parts, fmt.Sprintf("Dị Thú %d/3", invadeN))

	hlN := p.dailyTaskHomelandSelf10()
	parts = append(parts, fmt.Sprintf("Phúc Địa %d/10", hlN))

	uniN := p.dailyTaskUniverseSkill2()
	parts = append(parts, fmt.Sprintf("Thế Giới Nhỏ %d/2", uniN))

	chopN := p.dailyTaskChop500()
	parts = append(parts, fmt.Sprintf("Chặt cây %d/500", chopN))

	claimed := 0
	if aid, ok := p.activeIDForType(actType); ok && aid > 0 {
		time.Sleep(500 * time.Millisecond)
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
