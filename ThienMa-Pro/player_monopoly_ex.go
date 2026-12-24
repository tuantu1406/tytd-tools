package tytd_go

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

// 131 Tứ Thánh Bảo Vực (MONOPOLY) — full protocol suite verified from
// h5_extracted/beautified/remoteMonopolyEx.js & Monopoly.proto.
const (
	MONO_ROB_LIST_CMD      = "00034074" // 213108 -> 3334 (MonopolyRobListReq)
	MONO_ROB_CMD           = "00034076" // 213110 -> 3336 (MonopolyRobReq{activityId, unionId})
	MONO_ENTER_ROB_CMD     = "0003407d" // 213117 -> 333d (MonopolyEnterRobMapReq{activityId, unionId})
	MONO_BLESSING_LIST_CMD = "0003407f" // 213119 -> 333f (MonopolyBlessingListReq)
	MONO_GUESS_DATA_CMD    = "0003409a" // 213146 -> 335a (GetGuessData)
	MONO_GUESS_SELECT_CMD  = "0003409b" // 213147 -> 335b (GuessSelect)
	MONO_GUESS_REWARD_CMD  = "0003409c" // 213148 -> 335c (GuessReward)

	SERVER_MONO_ROB_LIST      = "3334"
	SERVER_MONO_ROB           = "3336"
	SERVER_MONO_ENTER_ROB     = "333d"
	SERVER_MONO_BLESSING_LIST = "333f"
	SERVER_MONO_GUESS_DATA    = "335a"
	SERVER_MONO_GUESS_SELECT  = "335b"
	SERVER_MONO_GUESS_REWARD  = "335c"

	mallTypeMonopoly = int32(78) // MALL_TYPE_MONOPOLY
)

// MonopolyEventType constants from remoteMonopolyEx.js.
const (
	monoEvEnter      int32 = 1
	monoEvSpePath    int32 = 2
	monoEvBuilding   int32 = 3
	monoEvTrap       int32 = 4
	monoEvMoveBuff   int32 = 5
	monoEvDoubleBuff int32 = 6
	monoEvWater      int32 = 7
	monoEvBox        int32 = 8
	monoEvShop       int32 = 9
	monoEvDraw       int32 = 10
	monoEvRandom     int32 = 11
	monoEvBonus      int32 = 12
	monoEvMonster    int32 = 13
)

type MonoRobUnion struct {
	UnionID      int64
	UnionName    string
	MasterName   string
	UnionScore   int32
	LootedPoints int32
	ServerID     int64
}

type monoExCache struct {
	mu         sync.Mutex
	needMove   bool
	robTargets []MonoRobUnion
}

var monoExByPlayer sync.Map // *Player -> *monoExCache

// monoTrapCoordinator coordinates trap rescue across all online accounts without
// spamming 213104 (MONO_ASSIST_LIST_CMD):
//   - When any bot account lands on a trap, it registers its own UID in pending[aid],
//     so another account draining stamina can rescue it directly (0 extra 213104 calls).
//   - For external union teammates (not in this bot), at most ONE account per activity
//     probes 213104 every 60 seconds, and only sends 213107 when an active trap exists.
//   - Recently rescued player IDs are deduplicated for 60s so sibling accounts never
//     spam duplicate rescue commands for the same teammate.
const (
	monoAssistProbeInterval = 60 * time.Second
	monoRescueDedupTTL      = 60 * time.Second
	monoPendingTrapTTL      = 3 * time.Minute
)

var monoTrapCoord = struct {
	mu          sync.Mutex
	pending     map[int32]map[int64]time.Time // aid -> trappedUID -> expiresAt
	rescuedAt   map[int32]map[int64]time.Time // aid -> rescuedUID -> when
	lastProbeAt map[int32]time.Time           // aid -> last 213104 probe time
}{
	pending:     map[int32]map[int64]time.Time{},
	rescuedAt:   map[int32]map[int64]time.Time{},
	lastProbeAt: map[int32]time.Time{},
}

func monoTrapNotify(aid int32, trappedUID int64) {
	if aid <= 0 || trappedUID <= 0 {
		return
	}
	now := time.Now()
	monoTrapCoord.mu.Lock()
	defer monoTrapCoord.mu.Unlock()
	if monoTrapCoord.pending[aid] == nil {
		monoTrapCoord.pending[aid] = map[int64]time.Time{}
	}
	monoTrapCoord.pending[aid][trappedUID] = now.Add(monoPendingTrapTTL)
	// Clear any stale rescue dedup for this UID so a teammate can rescue the new trap immediately.
	if m := monoTrapCoord.rescuedAt[aid]; m != nil {
		delete(m, trappedUID)
	}
}

func monoTrapTakePending(aid int32, selfUID int64, now time.Time) []int64 {
	monoTrapCoord.mu.Lock()
	defer monoTrapCoord.mu.Unlock()
	m := monoTrapCoord.pending[aid]
	if len(m) == 0 {
		return nil
	}
	var out []int64
	for uid, exp := range m {
		if now.After(exp) {
			delete(m, uid)
			continue
		}
		if uid == selfUID {
			continue
		}
		if r := monoTrapCoord.rescuedAt[aid]; r != nil && now.Sub(r[uid]) < monoRescueDedupTTL {
			delete(m, uid)
			continue
		}
		out = append(out, uid)
		delete(m, uid)
		if monoTrapCoord.rescuedAt[aid] == nil {
			monoTrapCoord.rescuedAt[aid] = map[int64]time.Time{}
		}
		monoTrapCoord.rescuedAt[aid][uid] = now
	}
	return out
}

func monoTrapShouldProbe(aid int32, now time.Time) bool {
	monoTrapCoord.mu.Lock()
	defer monoTrapCoord.mu.Unlock()
	if last, ok := monoTrapCoord.lastProbeAt[aid]; ok && now.Sub(last) < monoAssistProbeInterval {
		return false
	}
	monoTrapCoord.lastProbeAt[aid] = now
	return true
}

func monoTrapClaimRescueSlot(aid int32, targetUID int64, now time.Time) bool {
	monoTrapCoord.mu.Lock()
	defer monoTrapCoord.mu.Unlock()
	if monoTrapCoord.rescuedAt[aid] == nil {
		monoTrapCoord.rescuedAt[aid] = map[int64]time.Time{}
	}
	if prev, ok := monoTrapCoord.rescuedAt[aid][targetUID]; ok && now.Sub(prev) < monoRescueDedupTTL {
		return false
	}
	monoTrapCoord.rescuedAt[aid][targetUID] = now
	if m := monoTrapCoord.pending[aid]; m != nil {
		delete(m, targetUID)
	}
	return true
}

// parseMonoTrappedIDs extracts active trapped teammate IDs from a 213104 (SERVER_MONO_ASSIST)
// payload, excluding selfUID and expired traps.
func parseMonoTrappedIDs(raw []byte, selfUID int64, nowMs int64) []int64 {
	var out []int64
	seen := map[int64]bool{}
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
			var pid, endTime int64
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
					if sn == 1 {
						pid = int64(v)
					} else if sn == 4 {
						endTime = int64(v)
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
			if endTime > 0 && endTime < 100000000000 {
				endTime *= 1000
			}
			if pid > 0 && pid != selfUID && !seen[pid] && (endTime == 0 || endTime > nowMs) {
				seen[pid] = true
				out = append(out, pid)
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

// monoRescueTrappedOnDemand rescues trapped teammates without spamming 213104:
//  1. Rescues any bot teammate registered via monoTrapNotify immediately (0 list calls).
//  2. At most once per 60s across all accounts, probes 213104 once to catch external
//     union teammates, and only sends 213107 if someone is actually trapped.
func (p *Player) monoRescueTrappedOnDemand(aid int32) int {
	if aid <= 0 {
		return 0
	}
	now := time.Now()
	selfUID := int64(p.UID)
	rescued := 0
	for _, pid := range monoTrapTakePending(aid, selfUID, now) {
		p.write(pack.Pack(MONO_RESCUE_TRAP_CMD, tylooReqRecordID(aid, pid), p.UID))
		rescued++
		time.Sleep(120 * time.Millisecond)
	}
	if !monoTrapShouldProbe(aid, now) {
		return rescued
	}
	raw, err := p.phase2RoundTrip(MONO_ASSIST_LIST_CMD, SERVER_MONO_ASSIST, tylooReqActID(aid), 3*time.Second)
	if err != nil {
		return rescued
	}
	for _, pid := range parseMonoTrappedIDs(raw, selfUID, now.UnixMilli()) {
		if !monoTrapClaimRescueSlot(aid, pid, now) {
			continue
		}
		p.write(pack.Pack(MONO_RESCUE_TRAP_CMD, tylooReqRecordID(aid, pid), p.UID))
		rescued++
		time.Sleep(120 * time.Millisecond)
	}
	return rescued
}

func (p *Player) monoEx() *monoExCache {
	if v, ok := monoExByPlayer.Load(p); ok {
		return v.(*monoExCache)
	}
	c := &monoExCache{}
	v, _ := monoExByPlayer.LoadOrStore(p, c)
	return v.(*monoExCache)
}

func monoReqActUnion(aid int32, uid int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(uid))
	return b
}

func monoReqActRecordID(aid int32, recID int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(recID))
	return b
}

func monoReqDarkGrid(aid, diceNum int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	if diceNum > 0 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(diceNum))
	}
	return b
}

// MonopolyRobTargetsOf returns the cached enemy union list from 213108.
func (p *Player) MonopolyRobTargetsOf() []MonoRobUnion {
	c := p.monoEx()
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]MonoRobUnion(nil), c.robTargets...)
}

// MonopolySyncRobList refreshes the enemy union list (213108) for multi-account Rob coordination.
func (p *Player) MonopolySyncRobList() []MonoRobUnion {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok || aid <= 0 {
		return nil
	}
	raw, err := p.phase2RoundTrip(MONO_ROB_LIST_CMD, SERVER_MONO_ROB_LIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return nil
	}
	var list []MonoRobUnion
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
			var u MonoRobUnion
			for len(sub) > 0 {
				sn, st, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				switch {
				case st == protowire.VarintType:
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					switch sn {
					case 1:
						u.UnionID = int64(v)
					case 6:
						u.UnionScore = int32(v)
					case 7:
						u.LootedPoints = int32(v)
					case 8:
						u.ServerID = int64(v)
					}
				case st == protowire.BytesType:
					s, k := protowire.ConsumeString(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					if sn == 2 {
						u.UnionName = s
					} else if sn == 3 {
						u.MasterName = s
					}
				default:
					k := protowire.ConsumeFieldValue(sn, st, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if u.UnionID > 0 {
				list = append(list, u)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].UnionScore > list[j].UnionScore })
	c := p.monoEx()
	c.mu.Lock()
	c.robTargets = list
	c.mu.Unlock()
	return list
}

// MonopolyRobEnemy enters the target enemy union's map (213117) and robs points once (213110).
func (p *Player) MonopolyRobEnemy(targetUnionID int64) string {
	return p.MonopolyRobEnemyCount(targetUnionID, 1)
}

// MonopolyRobEnemyCount enters the target enemy union's map (213117) and robs points (213110)
// up to maxTimes (or drains all available Túi Càn Khôn when maxTimes <= 0, capped at 60).
func (p *Player) MonopolyRobEnemyCount(targetUnionID int64, maxTimes int) string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok || aid <= 0 {
		return "Tứ Thánh Bảo Vực chưa mở"
	}
	targetName := ""
	if targetUnionID <= 0 {
		list := p.MonopolySyncRobList()
		if len(list) == 0 {
			return "Chưa có danh sách bang địch để cướp"
		}
		targetUnionID = list[0].UnionID
		targetName = list[0].UnionName
	} else {
		for _, u := range p.MonopolyRobTargetsOf() {
			if u.UnionID == targetUnionID {
				targetName = u.UnionName
				break
			}
		}
	}
	lbl := fmt.Sprintf("#%d", targetUnionID)
	if targetName != "" {
		lbl = fmt.Sprintf("%s (#%d)", targetName, targetUnionID)
	}
	_, _ = p.phase2RoundTrip(MONO_ENTER_ROB_CMD, SERVER_MONO_ENTER_ROB, monoReqActUnion(aid, targetUnionID), 3*time.Second)

	limit := maxTimes
	if limit <= 0 {
		limit = 60 // drain all Túi Càn Khôn until server refuses
	}
	hits := 0
	var lastRet int32
	for i := 0; i < limit; i++ {
		raw, err := p.phase2RoundTrip(MONO_ROB_CMD, SERVER_MONO_ROB, monoReqActUnion(aid, targetUnionID), 4*time.Second)
		if err != nil {
			if hits == 0 {
				return fmt.Sprintf("Cướp bang %s: timeout", lbl)
			}
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		lastRet = int32(ret)
		if ret != 0 {
			break
		}
		hits++
		if i+1 < limit {
			// QILINGAREA_ROB_CD = 5000ms on server; wait 5.2s between robs so drain never aborts early.
			time.Sleep(5200 * time.Millisecond)
		}
	}
	if hits > 0 {
		return fmt.Sprintf("Đã cướp %d lần thành công từ bang %s!", hits, lbl)
	}
	return fmt.Sprintf("Cướp bang %s: ret=%d (hết Túi Càn Khôn, đang CD hoặc ngoài giờ đoạt bảo)", lbl, lastRet)
}

// MonopolyClaimBlessings fetches 213119 (MonopolyBlessingListReq) and claims every
// unclaimed guild blessing stamina gift via 213120 (MonopolyReceiveBlessingReq).
func (p *Player) MonopolyClaimBlessings() int {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok || aid <= 0 {
		return 0
	}
	raw, err := p.phase2RoundTrip(MONO_BLESSING_LIST_CMD, SERVER_MONO_BLESSING_LIST, tylooReqActID(aid), 3*time.Second)
	if err != nil {
		return 0
	}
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
			var recID int64
			var status int32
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
						recID = int64(v)
					} else if sn == 3 {
						status = int32(v)
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, st, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if recID > 0 && status == 0 {
				ids = append(ids, recID)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	claimed := 0
	for _, rid := range ids {
		r, err := p.phase2RoundTrip(MONO_RECV_BLESSING_CMD, SERVER_MONO_RECV_BLESS, monoReqActRecordID(aid, rid), 2*time.Second)
		if err == nil {
			ret, _ := tylooExtractFieldBytes(r, 1)
			if ret == 0 {
				claimed++
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return claimed
}

// MonopolyDailyWelfare runs Tế lễ (213142) + Phúc Duyên thể lực (213119->213120) +
// Quà quái hỗ trợ (213114) + Mua gói Free & Tiên Ngọc (21005 + Mall #78).
func (p *Player) MonopolyDailyWelfare() string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok || aid <= 0 {
		return "Tứ Thánh Bảo Vực (131) chưa mở"
	}
	_, _ = p.phase2RoundTrip(MONO_ENTER_ACT_CMD, SERVER_MONO_ENTER_ACT, tylooReqActID(aid), 3*time.Second)
	_, _ = p.phase2RoundTrip(MONO_WORSHIP_CMD, SERVER_MONO_WORSHIP, tylooReqActID(aid), 3*time.Second)
	_, _ = p.phase2RoundTrip(MONO_MONSTER_REWARD, SERVER_MONO_MONSTER_RWD, tylooReqActID(aid), 3*time.Second)
	bless := p.MonopolyClaimBlessings()
	shopB, condC := p.phase2RunGeneric21003(monoActivityType, aid)
	msg := fmt.Sprintf("Tế lễ + %d Phúc Duyên thể lực + shop/Mall#78 (%d gói, %d mốc)", bless, shopB, condC)
	p.phase2SetStatus(monoActivityType, msg)
	return msg
}

// MonopolyGuessClaim claims championship guess reward (213148) and optionally submits a guess (213147).
func (p *Player) MonopolyGuessClaim(targetUnionID int64) string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok || aid <= 0 {
		return "Tứ Thánh Bảo Vực (131) chưa mở"
	}
	_, _ = p.phase2RoundTrip(MONO_GUESS_REWARD_CMD, SERVER_MONO_GUESS_REWARD, tylooReqActID(aid), 3*time.Second)
	if targetUnionID > 0 {
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(aid))
		req = protowire.AppendTag(req, 2, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(targetUnionID))
		raw, err := p.phase2RoundTrip(MONO_GUESS_SELECT_CMD, SERVER_MONO_GUESS_SELECT, req, 3*time.Second)
		if err == nil {
			ret, _ := tylooExtractFieldBytes(raw, 1)
			return fmt.Sprintf("Đặt cược bang #%d (ret=%d) + đã kiểm tra nhận thưởng cược", targetUnionID, ret)
		}
	}
	return "Đã kiểm tra & nhận thưởng Đặt cược Quán quân (213148)"
}

// monoResolveActiveEvents clears any blocking event on the current tile (QuickMove 213121,
// Tiên Thú Ban Phước 12-tile Match-3, Monster, Trap break-free + ask help, or DarkGrid 213122)
// WITHOUT consuming any stamina item.
func (p *Player) monoResolveActiveEvents(aid int32) (eventsHandled int, trappedStill bool) {
	c := p.monoEx()
	c.mu.Lock()
	needMove := c.needMove
	c.mu.Unlock()
	snap := p.MonopolySnapshotOf()
	st := p.mpEnsure()
	st.mu.Lock()
	moveBuffEvID := int32(0)
	speEvID := int32(0)
	if st.monoEventIDByType != nil {
		moveBuffEvID = st.monoEventIDByType[monoEvMoveBuff]
		speEvID = st.monoEventIDByType[monoEvSpePath]
	}
	if st.monoMapEvents != nil && st.monoMapEvents[snap.Position] > 0 {
		if speEvID == 0 {
			speEvID = st.monoMapEvents[snap.Position]
		}
	}
	st.mu.Unlock()

	if needMove {
		// remoteMonopolyEx.js: MonopolyQuickMoveReq is wrapped in 213123 (S_MONOPOLY_EVENT_HANDLE).
		if raw, err := p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE,
			monoReqEventHandle(aid, moveBuffEvID, snap.Position, tylooReqActID(aid)), 3*time.Second); err == nil {
			_ = raw
			c.mu.Lock()
			c.needMove = false
			c.mu.Unlock()
			eventsHandled++
			time.Sleep(250 * time.Millisecond)
		}
	}
	if snap.HasDarkGrid {
		// remoteMonopolyEx.js: MonopolyDarkGridMoveReq is wrapped in 213123 (S_MONOPOLY_EVENT_HANDLE).
		// Automatically uses Như Ý Bàn (diceNum 1..6) if SpePathMinCount > 0 and a Red Fragment tile qualifies;
		// falls back to free random move (diceNum=0) if out of Như Ý Bàn or disabled.
		_ = p.monoDoDarkGridMove(aid, speEvID, snap.Position, snap)
		eventsHandled++
		time.Sleep(250 * time.Millisecond)
	}
	if snap.HasMatch3 || snap.HasMonster || snap.Trapped {
		_ = p.MonopolyPlayMatch3()
		eventsHandled++
		time.Sleep(250 * time.Millisecond)
		_ = p.MonopolySync()
		snap = p.MonopolySnapshotOf()
	}
	return eventsHandled, snap.Trapped
}

// MonopolyDrainStamina spends ONLY currently available stamina (strength > 0),
// automatically handling QuickMove (213121), DarkGrid/SpePath (213122), Tiên Thú Ban Phước
// (12-tile Match-3), Monster, and Trap — STRICTLY NEVER consuming stamina items (213105).
func (p *Player) MonopolyDrainStamina() string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok || aid <= 0 {
		return "Tứ Thánh Bảo Vực (131) chưa mở"
	}
	_ = p.MonopolySync()
	rescued := p.monoRescueTrappedOnDemand(aid)
	rolls, events := 0, 0
	for step := 0; step < 80; step++ {
		handled, trapped := p.monoResolveActiveEvents(aid)
		events += handled
		if trapped {
			monoTrapNotify(aid, int64(p.UID))
			break
		}
		snap := p.MonopolySnapshotOf()
		if snap.Strength <= 0 {
			break
		}
		raw, err := p.phase2RoundTrip(MONO_ROLL_DICE_CMD, SERVER_MONO_ROLL_DICE, tylooReqActID(aid), 4*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		rolls++
		// Inspect moveResult (f3) for needMove / strength update.
		if _, mr := tylooExtractFieldBytes(raw, 3); len(mr) > 0 {
			b := mr
			for len(b) > 0 {
				num, typ, n := protowire.ConsumeTag(b)
				if n < 0 {
					break
				}
				b = b[n:]
				if typ == protowire.VarintType {
					v, m := protowire.ConsumeVarint(b)
					if m < 0 {
						break
					}
					b = b[m:]
					if num == 2 {
						st := p.mpEnsure()
						st.mu.Lock()
						st.monoSnap.Strength = int32(v)
						st.mu.Unlock()
					} else if num == 6 && v != 0 {
						c := p.monoEx()
						c.mu.Lock()
						c.needMove = true
						c.mu.Unlock()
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
		time.Sleep(320 * time.Millisecond)
		_ = p.MonopolySync()
	}
	snap := p.MonopolySnapshotOf()
	// After draining stamina, automatically claim any newly unlocked Four-Beasts/Guardian
	// rewards (213114), guild stamina blessings (213119->213120), and free condition/achievement
	// milestones (21045 union recharge + 21033 stamina milestones + 21022 achievements for Túi Càn Khôn).
	claimed := 0
	if rolls > 0 || events > 0 {
		_, _ = p.phase2RoundTrip(MONO_MONSTER_REWARD, SERVER_MONO_MONSTER_RWD, tylooReqActID(aid), 3*time.Second)
		_ = p.MonopolyClaimBlessings()
		st := p.phase2Ensure()
		st.mu.Lock()
		c := st.cfgByTy[monoActivityType]
		st.mu.Unlock()
		if c == nil || time.Since(c.updatedAt) > 30*time.Minute {
			p.activityPull(aid)
			time.Sleep(1000 * time.Millisecond)
			st.mu.Lock()
			c = st.cfgByTy[monoActivityType]
			st.mu.Unlock()
		}
		if c != nil {
			claimed = p.BlindSweepAchievementsAndRanks(aid, c.condCfgs)
		}
	}
	rescueNote := ""
	if rescued > 0 {
		rescueNote = fmt.Sprintf(", cứu %d bẫy", rescued)
	}
	msg := fmt.Sprintf("Đã xả %d xúc xắc (xử lý %d sự kiện%s, nhận %d mốc/thành tựu, KHÔNG tiêu item) · Còn %d lực · Ô #%d",
		rolls, events, rescueNote, claimed, snap.Strength, snap.Position)
	p.phase2SetStatus(monoActivityType, msg)
	return msg
}

func (p *Player) SetMonopolySpePathMinCount(minCnt int) {
	if minCnt < 0 {
		minCnt = 0
	}
	st := p.mpEnsure()
	st.mu.Lock()
	st.monoSpePathMinCount = minCnt
	st.mu.Unlock()
}

// parseMonoRewardPair parses "itemId=count" or "itemId|count" reward strings.
func parseMonoRewardPair(s string) (itemID int32, count int) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0
	}
	sep := "="
	if !strings.Contains(s, "=") && strings.Contains(s, "|") {
		sep = "|"
	}
	parts := strings.SplitN(s, sep, 2)
	if len(parts) != 2 {
		return 0, 0
	}
	id, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	cnt, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || id <= 0 || cnt <= 0 {
		return 0, 0
	}
	return int32(id), cnt
}

// decodeMonoDarkGridMsg decodes MonopolyDarkGridRewardMsg{playerOn=1, repeated string reward=2}.
func decodeMonoDarkGridMsg(b []byte) (playerOn int32, rewards []string) {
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
			playerOn = int32(v)
			b = b[m:]
		} else if num == 2 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				break
			}
			rewards = append(rewards, s)
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return playerOn, rewards
}

// monoPickSpePathRemoteDice mirrors RemoteMonopolyUtil.findAutoRemoteDiceForSpePath:
// given the secret-path reward tiles ("itemId=count"), current 0-based offset playerOn
// (0 at entrance, 1..5 inside), rare item IDs from QILINGAREA_SECRET_BIG_REWARD_POOL,
// and user threshold minCount (1..3), returns the best reachable diceNum (1..6) that
// lands on a rare tile with count >= minCount (preferring highest count), or 0 if none.
func monoPickSpePathRemoteDice(rewards []string, playerOn int32, rareIDs map[int32]bool, minCount int) (diceNum int32, matchedItem int32, matchedCount int) {
	if minCount <= 0 || len(rewards) == 0 || len(rareIDs) == 0 {
		return 0, 0, 0
	}
	offset := playerOn
	if offset < 0 || int(offset) >= len(rewards) {
		offset = 0
	}
	for i, rw := range rewards {
		id, cnt := parseMonoRewardPair(rw)
		if id <= 0 || cnt < minCount || !rareIDs[id] {
			continue
		}
		steps := int32(i+1) - offset
		if steps < 1 || steps > 6 {
			continue
		}
		if cnt > matchedCount {
			matchedCount = cnt
			matchedItem = id
			diceNum = steps
		}
	}
	return diceNum, matchedItem, matchedCount
}

// monoDoDarkGridMove executes MonopolyDarkGridMoveReq via 213123 (S_MONOPOLY_EVENT_HANDLE).
// If the user configured SpePathMinCount > 0 and a reachable Red Fragment tile meets the threshold,
// tries Như Ý Bàn (diceNum 1..6) first; if rejected (out of Như Ý Bàn), falls back cleanly to diceNum=0.
func (p *Player) monoDoDarkGridMove(aid, speEvID, mapPos int32, snap MonopolySnapshot) (usedRemoteDice int32) {
	st := p.mpEnsure()
	st.mu.Lock()
	minCnt := st.monoSpePathMinCount
	rareIDs := st.monoSpePathRareIDs
	st.mu.Unlock()

	if diceNum, _, _ := monoPickSpePathRemoteDice(snap.DarkGridRewards, snap.DarkGridPlayerOn, rareIDs, minCnt); diceNum >= 1 && diceNum <= 6 {
		if raw, err := p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE,
			monoReqEventHandle(aid, speEvID, mapPos, monoReqDarkGrid(aid, diceNum)), 3*time.Second); err == nil {
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
				return diceNum
			}
		}
	}
	_, _ = p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE,
		monoReqEventHandle(aid, speEvID, mapPos, monoReqDarkGrid(aid, 0)), 3*time.Second)
	return 0
}

// MonopolySmartRemoteDice picks the best 1..6 dice step when steps==0 (preferring
// DoubleBuff > Draw > Building > Box > Water > Bonus, avoiding Trap) or uses exact steps.
func (p *Player) MonopolySmartRemoteDice(steps int32) string {
	if steps >= 1 && steps <= 6 {
		return p.MonopolyRemoteDice(steps)
	}
	st := p.mpEnsure()
	st.mu.Lock()
	pos := st.monoSnap.Position
	evMap := st.monoMapEvents
	st.mu.Unlock()

	bestStep := int32(6)
	bestScore := -999
	scoreOf := func(ev int32) int {
		switch ev {
		case monoEvDoubleBuff:
			return 100
		case monoEvDraw:
			return 90
		case monoEvBuilding:
			return 85
		case monoEvBox:
			return 75
		case monoEvMoveBuff:
			return 70
		case monoEvWater:
			return 60
		case monoEvBonus:
			return 55
		case monoEvMonster:
			return 40
		case monoEvTrap:
			return -100
		default:
			return 10
		}
	}
	for d := int32(1); d <= 6; d++ {
		sc := scoreOf(evMap[pos+d])
		if sc > bestScore {
			bestScore = sc
			bestStep = d
		}
	}
	return p.MonopolyRemoteDice(bestStep)
}
