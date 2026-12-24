package tytd_go

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// Bí Cảnh Hang Rồng (DRAGON_HOME, activityType = 108, opcodes 210800..210881).
// Verified against h5_extracted/protobuf_decoded/DragonHome.proto and remoteDragonHome.js.
// Strict item-ban compliance: NEVER calls 210841 (ReplenishStrength) or 210842 (BreakFree) automatically;
// uses ONLY self-regenerating stamina, free teammate rescues (210851), free monster assists (210852/210853),
// reward-floor claims (210830), and free floor climbs (210823).
const (
	dhCmdEnterActivity       = 210800
	dhCmdTeamCreate          = 210803
	dhCmdTeamJoin            = 210804
	dhCmdTeamJoinAgree       = 210805
	dhCmdTeamApplyList       = 210811
	dhCmdExploreData         = 210820
	dhCmdGoNextFloor         = 210823
	dhCmdExplore             = 210824
	dhCmdReceiveReward       = 210830
	dhCmdLogList             = 210840
	dhCmdReplenishStrength   = 210841
	dhCmdRescueTrap          = 210851
	dhCmdAssistAttackMonster = 210852
	dhCmdReceiveAssistReward = 210853

	dhMaxTeamMembers = 2 // verified from remoteDragonHome.js: members.length >= 2 -> team full

	dhTileFog      = 0
	dhTileEnter    = 1
	dhTileOut      = 2
	dhTileEvent    = 3
	dhTileBlank    = 4
	dhTileKey1     = 5
	dhTileKey2     = 6
	dhTileObstacle = 7
)

type dhPos struct {
	X, Y int32
}

type dhTile struct {
	Pos      dhPos
	Type     int32
	EventID  int32
	EventUID int64
}

type dhRewardTile struct {
	Index    int32
	Received bool
}

type dhExploreState struct {
	Floor       int32
	IsReward    bool
	RewardTiles []dhRewardTile
	Tiles       []dhTile
	Exits       []dhPos
	HaveKey1    bool
	HaveKey2    bool
	Strength    int32
	TrapEndMs   int64
}

func dhEncodePos(p dhPos) []byte {
	return tmArg(tmArg(nil, 1, int64(p.X)), 2, int64(p.Y))
}

func dhEncodeExploreReq(actID int32, p dhPos) []byte {
	b := tmArg(nil, 1, int64(actID))
	pos := dhEncodePos(p)
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendBytes(b, pos)
	return b
}

func dhEncodeTeamCreateReq(actID int32, teamName string, createCount int32) []byte {
	if strings.TrimSpace(teamName) == "" {
		teamName = "HangRong"
	}
	b := tmArg(nil, 1, int64(actID))
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendString(b, teamName)
	b = tmArg(b, 3, int64(createCount))
	return b
}

func dhParsePos(raw []byte) dhPos {
	var p dhPos
	for _, f := range tmFields(raw) {
		if f.n == 1 && f.b == nil {
			p.X = int32(f.i)
		} else if f.n == 2 && f.b == nil {
			p.Y = int32(f.i)
		}
	}
	return p
}

func dhParseExploreData(fields []tmField, selfUID uint64) dhExploreState {
	var st dhExploreState
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			for _, df := range tmFields(f.b) {
				switch df.n {
				case 1:
					st.Floor = int32(df.i)
				case 2:
					if len(df.b) > 0 {
						var tile dhTile
						for _, tf := range tmFields(df.b) {
							switch tf.n {
							case 1:
								if len(tf.b) > 0 {
									tile.Pos = dhParsePos(tf.b)
								}
							case 2:
								tile.Type = int32(tf.i)
							case 3:
								tile.EventID = int32(tf.i)
							case 4:
								tile.EventUID = tf.i
							}
						}
						st.Tiles = append(st.Tiles, tile)
					}
				case 3:
					if len(df.b) > 0 {
						var pid int64
						var str int32
						var trap int64
						for _, pf := range tmFields(df.b) {
							switch pf.n {
							case 1:
								if len(pf.b) > 0 {
									for _, hf := range tmFields(pf.b) {
										if hf.n == 1 && hf.b == nil {
											pid = hf.i
										}
									}
								}
							case 6:
								str = int32(pf.i)
							case 10:
								trap = pf.i
							}
						}
						if selfUID == 0 || uint64(pid) == selfUID {
							st.Strength = str
							st.TrapEndMs = ecNormalizeMs(trap)
						}
					}
				case 8:
					if len(df.b) > 0 {
						st.Exits = append(st.Exits, dhParsePos(df.b))
					}
				case 10:
					st.HaveKey1 = df.i != 0
				case 11:
					st.HaveKey2 = df.i != 0
				}
			}
		} else if f.n == 3 && len(f.b) > 0 {
			st.IsReward = true
			for _, rf := range tmFields(f.b) {
				switch rf.n {
				case 1:
					if st.Floor == 0 {
						st.Floor = int32(rf.i)
					}
				case 2:
					if len(rf.b) > 0 {
						var rt dhRewardTile
						for _, tf := range tmFields(rf.b) {
							if tf.n == 1 && tf.b == nil {
								rt.Index = int32(tf.i)
							} else if tf.n == 3 && tf.b == nil {
								rt.Received = tf.i != 0
							}
						}
						st.RewardTiles = append(st.RewardTiles, rt)
					}
				}
			}
		}
	}
	return st
}

func dhDistToExits(p dhPos, exits []dhPos) int {
	if len(exits) == 0 {
		return int(math.Abs(float64(p.X)) + math.Abs(float64(p.Y)))
	}
	best := math.MaxInt32
	for _, ex := range exits {
		d := int(math.Abs(float64(p.X-ex.X)) + math.Abs(float64(p.Y-ex.Y)))
		if d < best {
			best = d
		}
	}
	return best
}

// dhPickNextTile selects the highest-priority tile to explore:
//  1. Any visible missing Key1 (5) or Key2 (6) tile first!
//  2. Otherwise, any Fog (0) tile orthogonally adjacent to an already-revealed non-obstacle tile,
//     closest to exitPosition (minimizes wasted stamina while building key drop probability).
//  3. Fallback: any Fog (0) tile closest to exitPosition.
func dhPickNextTile(st dhExploreState) (dhPos, string, bool) {
	revealed := map[dhPos]bool{}
	for _, t := range st.Tiles {
		if t.Type == dhTileKey1 && !st.HaveKey1 {
			return t.Pos, "chìa khóa 1", true
		}
		if t.Type == dhTileKey2 && !st.HaveKey2 {
			return t.Pos, "chìa khóa 2", true
		}
		if t.Type != dhTileFog && t.Type != dhTileObstacle {
			revealed[t.Pos] = true
		}
	}

	isAdjRevealed := func(p dhPos) bool {
		if len(revealed) == 0 {
			return true
		}
		return revealed[dhPos{p.X + 1, p.Y}] ||
			revealed[dhPos{p.X - 1, p.Y}] ||
			revealed[dhPos{p.X, p.Y + 1}] ||
			revealed[dhPos{p.X, p.Y - 1}]
	}

	bestAdjDist := math.MaxInt32
	var bestAdj dhPos
	hasAdj := false

	bestAnyDist := math.MaxInt32
	var bestAny dhPos
	hasAny := false

	for _, t := range st.Tiles {
		if t.Type != dhTileFog {
			continue
		}
		d := dhDistToExits(t.Pos, st.Exits)
		if isAdjRevealed(t.Pos) && (!hasAdj || d < bestAdjDist) {
			bestAdjDist = d
			bestAdj = t.Pos
			hasAdj = true
		}
		if !hasAny || d < bestAnyDist {
			bestAnyDist = d
			bestAny = t.Pos
			hasAny = true
		}
	}
	if hasAdj {
		return bestAdj, "sương mù hướng cổng ra", true
	}
	if hasAny {
		return bestAny, "sương mù", true
	}
	return dhPos{}, "", false
}

// hubDragonHelp scans DragonHomeLogList (210840) tabs 1..3 and performs ALL free teammate assists:
//   - Rescue trapped teammates (210851)
//   - Assist-attack teammates' monsters (210852)
//   - Claim rewards from teammate-assisted monsters (210853)
func (p *EventPlayer) hubDragonHelp(ctx context.Context, k hubKey) (string, error) {
	rescued, assisted, claimed := 0, 0, 0
	seenTrap := map[int64]bool{}
	seenMon := map[int64]bool{}
	seenRwd := map[int64]bool{}

	for _, tab := range []int64{1, 2, 3} {
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		fields, err := p.hubSend(ctx, k, dhCmdLogList, hubBody(k.ID, tab))
		if err != nil {
			continue
		}
		for _, f := range fields {
			if f.n != 3 || len(f.b) == 0 {
				continue
			}
			for _, lf := range tmFields(f.b) {
				switch lf.n {
				case 3: // trapInfo
					var pid int64
					for _, tf := range tmFields(lf.b) {
						if tf.n == 1 && tf.b == nil {
							pid = tf.i
						}
					}
					if pid > 0 && uint64(pid) != p.UID && !seenTrap[pid] {
						seenTrap[pid] = true
						if _, rerr := p.hubSend(ctx, k, dhCmdRescueTrap, hubBody(k.ID, pid)); rerr == nil {
							rescued++
						}
						time.Sleep(120 * time.Millisecond)
					}
				case 4: // assistMonsterInfo
					var muid int64
					for _, mf := range tmFields(lf.b) {
						if mf.n == 1 && mf.b == nil {
							muid = mf.i
						}
					}
					if muid > 0 && !seenMon[muid] {
						seenMon[muid] = true
						if _, aerr := p.hubSend(ctx, k, dhCmdAssistAttackMonster, hubBody(k.ID, muid)); aerr == nil {
							assisted++
						}
						time.Sleep(150 * time.Millisecond)
					}
				case 5: // monsterLogInfo
					var muid int64
					for _, mf := range tmFields(lf.b) {
						if mf.n == 1 && mf.b == nil {
							muid = mf.i
						}
					}
					if muid > 0 && !seenRwd[muid] {
						seenRwd[muid] = true
						if _, cerr := p.hubSend(ctx, k, dhCmdReceiveAssistReward, hubBody(k.ID, muid)); cerr == nil {
							claimed++
						}
						time.Sleep(120 * time.Millisecond)
					}
				}
			}
		}
	}
	if rescued == 0 && assisted == 0 && claimed == 0 {
		return "Hang Rồng: chưa có đồng đội cần hỗ trợ", nil
	}
	return fmt.Sprintf("Hang Rồng: cứu bẫy %d · đánh phụ %d · nhận thưởng %d", rescued, assisted, claimed), nil
}

func (p *EventPlayer) hubDragonEnsureTeam(ctx context.Context, k hubKey, createIfSolo bool) (hasTeam bool, curFloor int32, err error) {
	fields, err := p.hubSend(ctx, k, dhCmdEnterActivity, hubBody(k.ID))
	if err != nil {
		return false, 0, err
	}
	var teamID int64
	var createCount int32
	for _, f := range fields {
		switch f.n {
		case 2:
			if len(f.b) > 0 {
				for _, tf := range tmFields(f.b) {
					if tf.n == 1 && tf.b == nil {
						teamID = tf.i
					}
				}
			}
		case 3:
			createCount = int32(f.i)
		case 7:
			curFloor = int32(f.i)
		}
	}
	if teamID > 0 {
		return true, curFloor, nil
	}
	if !createIfSolo {
		return false, curFloor, nil
	}
	name := strings.TrimSpace(p.Username)
	if len(name) > 10 {
		name = name[:10]
	}
	if _, cerr := p.hubSend(ctx, k, dhCmdTeamCreate, dhEncodeTeamCreateReq(k.ID, name, createCount)); cerr != nil {
		return false, curFloor, cerr
	}
	return true, curFloor, nil
}

func (p *EventPlayer) hubDragonExploreLoop(ctx context.Context, k hubKey, maxSteps int) (string, error) {
	if maxSteps < 1 {
		maxSteps = 1
	}
	hasTeam, _, err := p.hubDragonEnsureTeam(ctx, k, true)
	if err != nil {
		return "Vào Hang Rồng", err
	}
	if !hasTeam {
		return "Chưa có đội Hang Rồng", nil
	}

	explored, rewardClaimed, climbed := 0, 0, 0
	var lastFloor int32
	var lastNote string

	for step := 0; step < maxSteps; step++ {
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		fields, derr := p.hubSend(ctx, k, dhCmdExploreData, hubBody(k.ID))
		if derr != nil {
			if explored > 0 || rewardClaimed > 0 || climbed > 0 {
				break
			}
			return "Tải bản đồ Hang Rồng", derr
		}
		st := dhParseExploreData(fields, p.UID)
		lastFloor = st.Floor

		// Reward floor: claim all unreceived chests, then climb!
		if st.IsReward {
			for _, rt := range st.RewardTiles {
				if rt.Received {
					continue
				}
				if _, rerr := p.hubSend(ctx, k, dhCmdReceiveReward, hubBody(k.ID, int64(rt.Index))); rerr == nil {
					rewardClaimed++
				}
				time.Sleep(140 * time.Millisecond)
			}
			if _, gerr := p.hubSend(ctx, k, dhCmdGoNextFloor, hubBody(k.ID)); gerr == nil {
				climbed++
				time.Sleep(180 * time.Millisecond)
				continue
			}
			lastNote = "đã nhận rương tầng thưởng"
			break
		}

		// Both keys found -> climb immediately without wasting extra stamina!
		if st.HaveKey1 && st.HaveKey2 {
			if _, gerr := p.hubSend(ctx, k, dhCmdGoNextFloor, hubBody(k.ID)); gerr == nil {
				climbed++
				time.Sleep(180 * time.Millisecond)
				continue
			}
			lastNote = "đủ 2 chìa nhưng chưa qua tầng được"
			break
		}

		// Trapped -> stop and wait for free teammate rescue (never burn stamina on BreakFree).
		if st.TrapEndMs > time.Now().UnixMilli() {
			lastNote = "đang dính bẫy · chờ đồng đội cứu miễn phí"
			break
		}

		if st.Strength <= 0 {
			lastNote = "hết thể lực tự hồi"
			break
		}

		pos, label, ok := dhPickNextTile(st)
		if !ok {
			lastNote = "không còn ô sương mù"
			break
		}
		if _, eerr := p.hubSend(ctx, k, dhCmdExplore, dhEncodeExploreReq(k.ID, pos)); eerr != nil {
			if explored > 0 || climbed > 0 {
				lastNote = "dừng sau khi mở (" + hubText(eerr.Error()) + ")"
				break
			}
			return fmt.Sprintf("Mở %s tầng %d", label, st.Floor), eerr
		}
		explored++
		time.Sleep(180 * time.Millisecond)
	}

	var parts []string
	if lastFloor > 0 {
		parts = append(parts, fmt.Sprintf("Tầng %d", lastFloor))
	}
	if explored > 0 {
		parts = append(parts, fmt.Sprintf("mở %d ô", explored))
	}
	if rewardClaimed > 0 {
		parts = append(parts, fmt.Sprintf("nhận %d rương thưởng", rewardClaimed))
	}
	if climbed > 0 {
		parts = append(parts, fmt.Sprintf("lên %d tầng", climbed))
	}
	if lastNote != "" {
		parts = append(parts, lastNote)
	}
	if len(parts) == 0 {
		return "Hang Rồng: không có thao tác mới", nil
	}
	return "Hang Rồng: " + strings.Join(parts, " · "), nil
}

type dhOpenTeam struct {
	TeamID    int64
	Captain   *EventPlayer
	CaptainID uint64
	Members   int
	UpdatedAt time.Time
}

var dhTeamCoord = struct {
	mu       sync.Mutex
	openByAct map[int32][]*dhOpenTeam
}{
	openByAct: map[int32][]*dhOpenTeam{},
}

func dhParseTeamMsg(raw []byte) (teamID int64, captainID int64, memberCount int) {
	for _, f := range tmFields(raw) {
		switch f.n {
		case 1:
			if f.b == nil {
				teamID = f.i
			}
		case 3:
			if f.b == nil {
				captainID = f.i
			}
		case 4:
			if len(f.b) > 0 {
				memberCount++
			}
		}
	}
	return teamID, captainID, memberCount
}

func dhEncodeTeamAgreeReq(actID int32, targetUID int64, agree bool) []byte {
	v := int64(0)
	if agree {
		v = 1
	}
	return tmArg(tmArg(tmArg(nil, 1, int64(actID)), 2, targetUID), 3, v)
}

// hubDragonAutoPairTeam automatically forms 2-account teams (Clone + Clone):
//   - If already in a team: if captain with <2 members, registers as open & approves any pending applicants (210811->210805).
//   - If solo: searches for an open team (<2 members) in the same activityId -> applies (210804) -> captain auto-approves (210805).
//   - If no open team exists (or apply fails): creates a new team (210803) and registers it for the next clone!
func (p *EventPlayer) hubDragonAutoPairTeam(ctx context.Context, k hubKey) (string, error) {
	dhTeamCoord.mu.Lock()
	defer dhTeamCoord.mu.Unlock()

	fields, err := p.hubSend(ctx, k, dhCmdEnterActivity, hubBody(k.ID))
	if err != nil {
		return "Vào Hang Rồng", err
	}
	var teamID, captainID int64
	var memCnt int
	var createCount int32
	for _, f := range fields {
		switch f.n {
		case 2:
			if len(f.b) > 0 {
				teamID, captainID, memCnt = dhParseTeamMsg(f.b)
			}
		case 3:
			createCount = int32(f.i)
		}
	}

	// Helper: prune stale/full/offline open teams for this activityId.
	now := time.Now()
	live := dhTeamCoord.openByAct[k.ID][:0]
	for _, ot := range dhTeamCoord.openByAct[k.ID] {
		if ot != nil && ot.Captain != nil && ot.Captain.Running && ot.Members < dhMaxTeamMembers && now.Sub(ot.UpdatedAt) < 15*time.Minute {
			live = append(live, ot)
		}
	}
	dhTeamCoord.openByAct[k.ID] = live

	registerOpen := func(tid int64, cnt int) {
		if tid <= 0 || cnt >= dhMaxTeamMembers {
			return
		}
		for _, ot := range dhTeamCoord.openByAct[k.ID] {
			if ot.TeamID == tid {
				ot.Captain = p
				ot.CaptainID = p.UID
				ot.Members = cnt
				ot.UpdatedAt = time.Now()
				return
			}
		}
		dhTeamCoord.openByAct[k.ID] = append(dhTeamCoord.openByAct[k.ID], &dhOpenTeam{
			TeamID:    tid,
			Captain:   p,
			CaptainID: p.UID,
			Members:   cnt,
			UpdatedAt: time.Now(),
		})
	}

	// Already in a team!
	if teamID > 0 {
		approved := 0
		if uint64(captainID) == p.UID && memCnt < dhMaxTeamMembers {
			// Approve any pending applicants from 210811.
			if af, aerr := p.hubSend(ctx, k, dhCmdTeamApplyList, hubBody(k.ID)); aerr == nil {
				for _, f := range af {
					if f.n != 2 || len(f.b) == 0 || memCnt >= dhMaxTeamMembers {
						continue
					}
					var applicantID int64
					for _, pf := range tmFields(f.b) {
						if pf.n == 1 && len(pf.b) > 0 {
							for _, hf := range tmFields(pf.b) {
								if hf.n == 1 && hf.b == nil {
									applicantID = hf.i
								}
							}
						}
					}
					if applicantID > 0 {
						if _, gerr := p.hubSend(ctx, k, dhCmdTeamJoinAgree, dhEncodeTeamAgreeReq(k.ID, applicantID, true)); gerr == nil {
							approved++
							memCnt++
						}
						time.Sleep(120 * time.Millisecond)
					}
				}
			}
			registerOpen(teamID, memCnt)
		}
		if approved > 0 {
			return fmt.Sprintf("Đội trưởng đã duyệt +%d đồng đội (%d/%d người)", approved, memCnt, dhMaxTeamMembers), nil
		}
		return fmt.Sprintf("Đã ở trong đội (%d/%d người)", memCnt, dhMaxTeamMembers), nil
	}

	// Solo -> try joining an existing open Clone team first!
	for _, ot := range dhTeamCoord.openByAct[k.ID] {
		if ot.CaptainID == p.UID || ot.Members >= dhMaxTeamMembers || !ot.Captain.Running {
			continue
		}
		if _, jerr := p.hubSend(ctx, k, dhCmdTeamJoin, hubBody(k.ID, ot.TeamID)); jerr != nil {
			continue
		}
		time.Sleep(150 * time.Millisecond)
		if _, aerr := ot.Captain.hubSend(ctx, k, dhCmdTeamJoinAgree, dhEncodeTeamAgreeReq(k.ID, int64(p.UID), true)); aerr == nil {
			ot.Members++
			ot.UpdatedAt = time.Now()
			return fmt.Sprintf("Đã xin vào & được duyệt vào đội %s (%d/%d người)", ot.Captain.Username, ot.Members, dhMaxTeamMembers), nil
		}
	}

	// No open team accepted us -> create a new team and register it for the next 2 clones!
	name := strings.TrimSpace(p.Username)
	if len(name) > 10 {
		name = name[:10]
	}
	cf, cerr := p.hubSend(ctx, k, dhCmdTeamCreate, dhEncodeTeamCreateReq(k.ID, name, createCount))
	if cerr != nil {
		return "Tạo đội Hang Rồng", cerr
	}
	var newTeamID int64
	newCnt := 1
	for _, f := range cf {
		if f.n == 2 && len(f.b) > 0 {
			tid, _, cnt := dhParseTeamMsg(f.b)
			if tid > 0 {
				newTeamID = tid
			}
			if cnt > 0 {
				newCnt = cnt
			}
		}
	}
	registerOpen(newTeamID, newCnt)
	return fmt.Sprintf("Đã tạo đội mới (%d/%d người · chờ clone khác tự ghép vào)", newCnt, dhMaxTeamMembers), nil
}

func (p *EventPlayer) hubDragonAction(ctx context.Context, k hubKey, index int) (string, error) {
	switch index {
	case 0:
		return p.hubDragonExploreLoop(ctx, k, 1)
	case 1:
		return p.hubDragonExploreLoop(ctx, k, 15)
	case 2:
		return p.hubDragonHelp(ctx, k)
	case 3:
		return p.hubDragonAutoPairTeam(ctx, k)
	case 4:
		return p.hubDragonExploreLoop(ctx, k, 2)
	case 5:
		return p.hubDragonUseStamina(ctx, k, 1)
	case 6:
		return p.hubDragonUseStamina(ctx, k, 5)
	default:
		return "", fmt.Errorf("Sai thao tác Hang Rồng")
	}
}

// hubDragonUseStamina manually spends useCount stamina items via 210841 (S_DRAGON_HOME_REPLENISH_STRENGTH).
// Only triggered by explicit user button click — NEVER called automatically.
func (p *EventPlayer) hubDragonUseStamina(ctx context.Context, k hubKey, useCount int64) (string, error) {
	if useCount < 1 {
		useCount = 1
	}
	fields, err := p.hubSend(ctx, k, dhCmdReplenishStrength, hubBody(k.ID, useCount))
	if err != nil {
		return fmt.Sprintf("Dùng %d vật phẩm hồi thể lực", useCount), err
	}
	strength := hubNumber(fields, 3)
	if strength > 0 {
		return fmt.Sprintf("Đã dùng %d vật phẩm hồi thể lực · hiện có %d thể lực", useCount, strength), nil
	}
	return fmt.Sprintf("Đã dùng %d vật phẩm hồi thể lực", useCount), nil
}
