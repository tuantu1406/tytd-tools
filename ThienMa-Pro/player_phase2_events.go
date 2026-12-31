package tytd_go

import (
	"fmt"
	"log"
	"sync"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	pb "google.golang.org/protobuf/proto"
)

// Phase 2 Big Events (all opcodes verified against event_wiki):
//   - 60  Công Thành Chiến Bang  (UNION_AREA_WAR — 206001..206026)
//   - 131 Tứ Thánh Bảo Vực       (MONOPOLY       — 213101..213142)
//   - 175 Chiến Trường Thượng Cổ (WAR_SEASON     — 217501..217612)
//   - 305 Đại Náo Thiên Cung     (HEAVEN_BATTLE  — 230501..230539)
//   - 321 Ngự Khôi Tranh Phong   (PUPPET_WARFARE — 232101..232135)
//
// All automated actions strictly obey Item Ban: free daily sign/worship,
// free regenerated-stamina dice rolls, ally/union welfare claims, and
// 21003 Free/AD shop + condition reward sweeps only.

const (
	uawActivityType    = 60
	monoActivityType   = 131
	wsActivityType     = 175
	hbActivityType     = 305
	puppetActivityType = 321

	// 60 UNION_AREA_WAR
	UAW_BASE_INFO_CMD  = "000324b1" // 206001 -> 1771
	UAW_DEVELOP_CMD    = "000324bb" // 206011 -> 177b
	UAW_WORSHIP_CMD    = "000324c0" // 206016 -> 1780
	UAW_BET_REWARD_CMD = "000324ca" // 206026 -> 178a

	SERVER_UAW_BASE_INFO  = "1771"
	SERVER_UAW_DEVELOP    = "177b"
	SERVER_UAW_WORSHIP    = "1780"
	SERVER_UAW_BET_REWARD = "178a"

	// 131 MONOPOLY
	MONO_ENTER_ACT_CMD     = "0003406d" // 213101 -> 332d
	MONO_ENTER_MAP_CMD     = "0003406e" // 213102 -> 332e
	MONO_ROLL_DICE_CMD     = "0003406f" // 213103 -> 332f
	MONO_MONSTER_REWARD    = "0003407a" // 213114 -> 333a
	MONO_RECV_BLESSING_CMD = "00034080" // 213120 -> 3340
	MONO_EVENT_HANDLE_CMD  = "00034083" // 213123 -> 3343
	MONO_WORSHIP_CMD       = "00034096" // 213142 -> 3356

	SERVER_MONO_ENTER_ACT    = "332d"
	SERVER_MONO_ENTER_MAP    = "332e"
	SERVER_MONO_ROLL_DICE    = "332f"
	SERVER_MONO_MONSTER_RWD  = "333a"
	SERVER_MONO_RECV_BLESS   = "3340"
	SERVER_MONO_EVENT_HANDLE = "3343"
	SERVER_MONO_WORSHIP      = "3356"

	// 175 WAR_SEASON
	WS_ENTER_ACT_CMD     = "0003519d" // 217501 -> 445d
	WS_MANOR_BONUS_CMD   = "000351a4" // 217508 -> 4464
	WS_PRIVILEGE_RWD_CMD = "000351c0" // 217536 -> 4480
	WS_SIGN_CMD          = "000351c1" // 217537 -> 4481
	WS_WORSHIP_CMD       = "000351c5" // 217541 -> 4485
	WS_TASK_REWARD_CMD   = "000351cf" // 217551 -> 448f
	WS_WORSHIP_TITLE_CMD = "000351e5" // 217573 -> 44a5
	WS_ACTIVE_TASK_CMD   = "0003520c" // 217612 -> 44cc

	SERVER_WS_ENTER_ACT     = "445d"
	SERVER_WS_MANOR_BONUS   = "4464"
	SERVER_WS_PRIVILEGE_RWD = "4480"
	SERVER_WS_SIGN          = "4481"
	SERVER_WS_WORSHIP       = "4485"
	SERVER_WS_TASK_REWARD   = "448f"
	SERVER_WS_WORSHIP_TITLE = "44a5"
	SERVER_WS_ACTIVE_TASK   = "44cc"

	// 305 HEAVEN_BATTLE
	HB_ENTER_CMD         = "00038465" // 230501 -> 7725
	HB_TILE_REWARD_CMD   = "00038481" // 230529 -> 7741
	HB_TREASURE_RECV_CMD = "00038488" // 230536 -> 7748
	HB_WORSHIP_CMD       = "0003848b" // 230539 -> 774b

	SERVER_HB_ENTER         = "7725"
	SERVER_HB_TILE_REWARD   = "7741"
	SERVER_HB_TREASURE_RECV = "7748"
	SERVER_HB_WORSHIP       = "774b"

	// 321 PUPPET_WARFARE
	PUPPET_ENTER_CMD       = "00038aa5" // 232101 -> 7d65
	PUPPET_ENTER_MAP_CMD   = "00038aa6" // 232102 -> 7d66
	PUPPET_ROLL_DICE_CMD   = "00038aa7" // 232103 -> 7d67
	PUPPET_WORSHIP_CMD     = "00038aad" // 232109 -> 7d6d
	PUPPET_EVENT_CMD       = "00038ab1" // 232113 -> 7d71
	PUPPET_ASSIST_RWD_CMD  = "00038abd" // 232125 -> 7d7d
	PUPPET_WELFARE_RWD_CMD = "00038ac1" // 232129 -> 7d81
	PUPPET_GET_WELFARE_CMD = "00038ac2" // 232130 -> 7d82

	SERVER_PUPPET_ENTER       = "7d65"
	SERVER_PUPPET_ENTER_MAP   = "7d66"
	SERVER_PUPPET_ROLL_DICE   = "7d67"
	SERVER_PUPPET_WORSHIP     = "7d6d"
	SERVER_PUPPET_EVENT       = "7d71"
	SERVER_PUPPET_ASSIST_RWD  = "7d7d"
	SERVER_PUPPET_WELFARE_RWD = "7d81"
	SERVER_PUPPET_GET_WELFARE = "7d82"
)

type genericActDetailCache struct {
	activityID int32
	mallCfgs   []*proto.ActivityMallTempMsg
	condCfgs   []*proto.ActivityConditionConfig
	updatedAt  time.Time
}

type phase2State struct {
	mu      sync.Mutex
	seats   map[string]chan []byte
	cfgByTy map[int32]*genericActDetailCache
	lastMsg map[int32]string
}

func (p *Player) phase2Ensure() *phase2State {
	p.Phase2Mu.Lock()
	defer p.Phase2Mu.Unlock()
	if p.Phase2 == nil {
		p.Phase2 = &phase2State{
			seats:   map[string]chan []byte{},
			cfgByTy: map[int32]*genericActDetailCache{},
			lastMsg: map[int32]string{},
		}
	}
	return p.Phase2
}

// phase2MergeConfig caches 21003 mall & condition configs for ANY activityType.
func (p *Player) phase2MergeConfig(data []byte) {
	var rsp proto.RspGetActivityDetail
	if err := pb.Unmarshal(data, &rsp); err != nil {
		return
	}
	cc := rsp.GetActivity().GetDetailConfig().GetCommonConfig()
	mc := cc.GetMainConfig()
	if mc == nil || mc.GetType() == 0 {
		return
	}
	var malls []*proto.ActivityMallTempMsg
	for _, mcfg := range cc.GetMallConfig() {
		if mt := mcfg.GetMallTempMsg(); mt != nil {
			malls = append(malls, mt)
		}
	}
	st := p.phase2Ensure()
	st.mu.Lock()
	st.cfgByTy[mc.GetType()] = &genericActDetailCache{
		activityID: mc.GetActivityId(),
		mallCfgs:   malls,
		condCfgs:   cc.GetConditionConfig(),
		updatedAt:  time.Now(),
	}
	st.mu.Unlock()
}

func (p *Player) phase2DeliverFrame(msgType string, data []byte) {
	st := p.phase2Ensure()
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

func (p *Player) phase2RoundTrip(cmdHex, respHex string, payload []byte, timeout time.Duration) ([]byte, error) {
	st := p.phase2Ensure()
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
		return nil, fmt.Errorf("timeout %s", respHex)
	case <-p.ctx.Done():
		return nil, p.ctx.Err()
	}
}

func (p *Player) activeIDForType(actType int32) (int32, bool) {
	nowMs := time.Now().UnixMilli()
	for _, e := range p.ActList.snapshot() {
		if e.Type == actType && e.BeginTime <= nowMs && nowMs < e.EndTime {
			return e.ActivityID, true
		}
	}
	return 0, false
}

// backendMallTypeForEvent maps activity types to their verified MALL_TYPE_*
// constants from h5_extracted/beautified/script.js for 20808 + 20601 pack buys.
func backendMallTypeForEvent(actType int32) int32 {
	switch actType {
	case uawActivityType: // 60 Công Thành Chiến Bang
		return 40 // MALL_TYPE_UNION_AREA_WAR_GIFT
	case monoActivityType: // 131 Tứ Thánh Bảo Vực
		return 78 // MALL_TYPE_MONOPOLY
	case wsActivityType: // 175 Chiến Trường Thượng Cổ
		return 97 // MALL_TYPE_WAR_SEASON
	case hbActivityType: // 305 Đại Náo Thiên Cung
		return 121 // MALL_TYPE_HEAVENBATTLE
	case puppetActivityType: // 321 Ngự Khôi Tranh Phong
		return 127 // MALL_TYPE_PUPPET_WARFARE_SHOP
	case 343: // Toàn Châu Bảo Cảnh
		return 143 // MALL_TYPE_MARBLE_REBATE
	case 345: // Thần Khư Cấm Địa
		return 146 // MALL_TYPE_TYLOO
	}
	return 0
}

func (p *Player) phase2RunGeneric21003(actType, aid int32) (int, int) {
	st := p.phase2Ensure()
	st.mu.Lock()
	c := st.cfgByTy[actType]
	st.mu.Unlock()
	if c == nil || time.Since(c.updatedAt) > 30*time.Minute {
		p.activityPull(aid)
		time.Sleep(350 * time.Millisecond)
		st.mu.Lock()
		c = st.cfgByTy[actType]
		st.mu.Unlock()
	}
	bought, claimed := 0, 0
	if c != nil {
		bought, claimed = p.GenericActivityWelfareSweep(aid, c.mallCfgs, c.condCfgs)
	}
	if mt := backendMallTypeForEvent(actType); mt > 0 {
		fb, jb, _ := p.BuyBackendMallFreeAndJade(mt, 0)
		bought += fb + jb
	}
	return bought, claimed
}

func (p *Player) phase2SetStatus(actType int32, msg string) {
	st := p.phase2Ensure()
	st.mu.Lock()
	st.lastMsg[actType] = msg
	st.mu.Unlock()
}

// Phase2StatusLine returns the latest status string for any Phase 2 event.
func (p *Player) Phase2StatusLine(actType int32) string {
	st := p.phase2Ensure()
	st.mu.Lock()
	msg := st.lastMsg[actType]
	st.mu.Unlock()
	if msg != "" {
		return msg
	}
	if _, ok := p.activeIDForType(actType); ok {
		return "Đang mở · Chờ chu kỳ"
	}
	return "Sự kiện chưa mở"
}

// RunPhase2Welfare executes one full safe welfare + free-play pass for a Phase 2
// event type (60, 131, 175, 305, 321) or generic 21003 welfare for any other open type.
func (p *Player) RunPhase2Welfare(actType int32) string {
	aid, ok := p.activeIDForType(actType)
	if !ok {
		return fmt.Sprintf("Sự kiện Type %d chưa mở", actType)
	}
	reqAct := tylooReqActID(aid)

	switch actType {
	case uawActivityType: // 60 Công Thành Chiến Bang
		return p.UAWDailyWelfare()

	case monoActivityType: // 131 Tứ Thánh Bảo Vực (Monopoly)
		_, _ = p.phase2RoundTrip(MONO_ENTER_ACT_CMD, SERVER_MONO_ENTER_ACT, reqAct, 4*time.Second)
		_, _ = p.phase2RoundTrip(MONO_WORSHIP_CMD, SERVER_MONO_WORSHIP, reqAct, 3*time.Second)
		_, _ = p.phase2RoundTrip(MONO_MONSTER_REWARD, SERVER_MONO_MONSTER_RWD, reqAct, 3*time.Second)
		_ = p.MonopolyClaimBlessings()
		if p.EventUseItemEnabled("tuthanh") {
			p.UseEventItem("tuthanh", 1)
		}
		// Free dice rolls (bounded to 10 per cycle; server stops when free stamina = 0)
		// Resolve any active Tiên Thú Ban Phước (12-tile Match-3), Monster, Trap, or Dark Grid.
		_ = p.MonopolySync()
		snapM := p.MonopolySnapshotOf()
		if snapM.HasMatch3 || snapM.HasDarkGrid || snapM.HasMonster || snapM.Trapped {
			_ = p.MonopolyPlayMatch3()
		}
		rolls := 0
		for i := 0; i < 10; i++ {
			raw, err := p.phase2RoundTrip(MONO_ROLL_DICE_CMD, SERVER_MONO_ROLL_DICE, reqAct, 4*time.Second)
			if err != nil {
				break
			}
			ret, _ := tylooExtractFieldBytes(raw, 1)
			if ret != 0 {
				break
			}
			rolls++
			// Check if we landed on Tiên Thú Ban Phước, Monster, Trap, or Dark Grid.
			_ = p.MonopolySync()
			sm := p.MonopolySnapshotOf()
			if sm.HasMatch3 || sm.HasDarkGrid || sm.HasMonster || sm.Trapped {
				_ = p.MonopolyPlayMatch3()
			}
			time.Sleep(150 * time.Millisecond)
		}
		// Claim any monster/guardian defeat rewards unlocked during rolling before sweeping 21003 milestones.
		if rolls > 0 {
			_, _ = p.phase2RoundTrip(MONO_MONSTER_REWARD, SERVER_MONO_MONSTER_RWD, reqAct, 3*time.Second)
		}
		b, c := p.phase2RunGeneric21003(actType, aid)
		msg := fmt.Sprintf("Tung %d xúc xắc free + tế lễ + welfare (shop %d, mốc %d)", rolls, b, c)
		p.phase2SetStatus(actType, msg)
		return msg

	case wsActivityType: // 175 Chiến Trường Thượng Cổ / U Minh
		msg := p.WarSeasonClaimAllWelfare()
		_ = p.WarSeasonSyncBodyStats()
		_ = p.WarSeasonQuickChallenge(false, 10)
		if p.EventUseItemEnabled("chientruong") {
			_ = p.WarSeasonQuickChallenge(true, 1)
		}
		return msg

	case hbActivityType: // 305 Đại Náo Thiên Cung
		return p.HeavenBattleDailyWelfare()

	case puppetActivityType: // 321 Ngự Khôi Tranh Phong — full background auto (strictly excludes union challenge 232119/232127)
		_, _ = p.phase2RoundTrip(PUPPET_ENTER_CMD, SERVER_PUPPET_ENTER, reqAct, 4*time.Second)
		_, _ = p.phase2RoundTrip(PUPPET_ASSIST_RWD_CMD, SERVER_PUPPET_ASSIST_RWD, reqAct, 3*time.Second)
		// Step 1: Full welfare parity (Worship + Blessings + Rescue/Assist + 21003/Mall#127 + Send 3 Khóa Linh Lung + Claim Union Locks & Tinh Bàn)
		w1 := p.PuppetDailyWelfare()
		if p.EventUseItemEnabled("ngukhoi") {
			p.UseEventItem("ngukhoi", 1)
		}
		// Step 2: Drain all regenerated stamina (fixes ret=f1, handles Yển Giới monster askHelp=1, 3-turn Forge, Wear+3x3 Optimize, Resolve+OpenBox)
		d1 := p.PuppetDrainStamina("appearance_quality_level")
		// Step 3: Post-drain second pass — claim newly unlocked stamina/forge/resolve milestones & send/claim any newly earned Khóa Linh Lung / Tinh Bàn
		b2, c2 := p.phase2RunGeneric21003(puppetActivityType, aid)
		for _, lockID := range []int32{105324, 105325, 105326} {
			for tries := 0; tries < 10; tries++ {
				raw, err := p.phase2RoundTrip(PUPPET_SEND_WELFARE_CMD, SERVER_PUPPET_SEND_WELFARE,
					puppetReqSendWelfare(aid, lockID, 1), 3*time.Second)
				if err != nil {
					break
				}
				if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		_, _ = p.phase2RoundTrip(PUPPET_GET_WELFARE_CMD, SERVER_PUPPET_GET_WELFARE, tylooReqGetWelfareAll(aid), 3*time.Second)
		for i := 0; i < 6; i++ {
			raw, err := p.phase2RoundTrip(PUPPET_WELFARE_RWD_CMD, SERVER_PUPPET_WELFARE_RWD, reqAct, 3*time.Second)
			if err != nil {
				break
			}
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
				break
			}
			time.Sleep(120 * time.Millisecond)
		}
		msg := fmt.Sprintf("Ngự Khôi Auto: [%s] → [%s] → Quét mốc đợt 2 (shop +%d, mốc +%d)", w1, d1, b2, c2)
		p.phase2SetStatus(actType, msg)
		return msg

	default:
		b, c := p.phase2RunGeneric21003(actType, aid)
		msg := fmt.Sprintf("Welfare chung (shop %d, mốc %d)", b, c)
		p.phase2SetStatus(actType, msg)
		return msg
	}
}

func (p *Player) phase2AutoLoop() {
	select {
	case <-time.After(25 * time.Second):
	case <-p.ctx.Done():
		return
	}
	for {
		if !p.pdWait(0) { return }
		checks := []struct {
			on bool
			ty int32
		}{
			{p.AutoUnionAreaWar, uawActivityType},
			{p.AutoMonopoly, monoActivityType},
			{p.AutoWarSeason, wsActivityType},
			{p.AutoHeavenBattle, hbActivityType},
			{true, puppetActivityType}, // 321 Ngự Khôi Tranh Phong: always run full background auto (excl. union challenge) whenever event is open
		}
		for _, ck := range checks {
			if !p.pdEventDay()||!ck.on {
				continue
			}
			if _, ok := p.activeIDForType(ck.ty); ok {
				res := p.RunPhase2Welfare(ck.ty)
				log.Printf("[%s] [phase2:%d] %s", p.Username, ck.ty, res)
			}
		}
		select {
		case <-time.After(10 * time.Minute):
		case <-p.ctx.Done():
			return
		}
	}
}
