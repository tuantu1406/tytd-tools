package tytd_go

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"

	"google.golang.org/protobuf/encoding/protowire"
)

// 190 Đại Hội Luyện Đan (PHARMACY — 219001..219062), verified from official Pharmacy.proto.
const (
	pharmacyActivityType = int32(190)

	// Official item IDs verified from live aid=9065869 paramConfig:
	// ALCHEMYMATCH2_TRY_DISH_CONFIG = 105350=1,50,20|105351=1,150,60|105352=1,300,120
	pharmItemSpoon50  int32 = 105350 // +50 điểm / +20 xu
	pharmItemSpoon150 int32 = 105351 // +150 điểm / +60 xu
	pharmItemSpoon300 int32 = 105352 // +300 điểm / +120 xu
	pharmItemHP2      int32 = 105353 // Thể lực Vòng 2
	pharmItemCoin2    int32 = 105359 // Xu đổi shop Vòng 2

	PHARM_ENTER_STAGE_CMD  = "00035779" // 219001 -> 4a39 PharmacyEnterStageReq{activityId=1, type=2}
	PHARM_WORSHIP_CMD      = "0003578e" // 219022 -> 4a4e PharmacyWorshipReqMsg{activityId=1, type=2}
	PHARM2_SELF_DISH_CMD   = "00035796" // 219030 -> 4a56 Pharmacy2SelfDishReqMsg{activityId=1}
	PHARM2_COOKER_LIST_CMD = "00035797" // 219031 -> 4a57 Pharmacy2CookerReqMsg{activityId=1, targetServerId=2}
	PHARM2_PICK_DISH_CMD   = "00035798" // 219032 -> 4a58 Pharmacy2MakeDishReqMsg{activityId=1, times=2}
	PHARM2_SERVE_DISH_CMD  = "00035799" // 219033 -> 4a59 Pharmacy2OpenTableReqMsg{activityId=1, repeated dishId=2}
	PHARM2_JOIN_TABLE_CMD  = "0003579a" // 219034 -> 4a5a Pharmacy2JoinTableReqMsg{activityId=1, userId=2, tableId=3, spoonId=4, otherActivityId=5, oneKey=6}
	PHARM2_MERGE_DISH_CMD  = "0003579c" // 219036 -> 4a5c Pharmacy2MergeDishReqMsg{activityId=1}
	PHARM2_USER_TABLE_CMD  = "000357a1" // 219041 -> 4a61 Pharmacy2UserIdTableReqMsg{activityId=1, userId=2, page=3, num=4}

	SERVER_PHARM_ENTER_STAGE  = "4a39"
	SERVER_PHARM_WORSHIP      = "4a4e"
	SERVER_PHARM2_SELF_DISH   = "4a56"
	SERVER_PHARM2_COOKER_LIST = "4a57"
	SERVER_PHARM2_PICK_DISH   = "4a58"
	SERVER_PHARM2_SERVE_DISH  = "4a59"
	SERVER_PHARM2_JOIN_TABLE  = "4a5a"
	SERVER_PHARM2_MERGE_DISH  = "4a5c"
	SERVER_PHARM2_USER_TABLE  = "4a61"
)

// PharmacyOpenTable represents one active Vòng 2 table on a player's board.
type PharmacyOpenTable struct {
	TableID     int32
	UserDishID  int32
	DishID      int32
	OpenTime    int32
	OverTime    int32
	JoinerCount int
	MaxSeats    int
}

func (t PharmacyOpenTable) SeatsLeft(nowSec int64) int {
	if t.TableID <= 0 {
		return 0
	}
	if t.OverTime > 0 && int64(t.OverTime) <= nowSec {
		return 0
	}
	maxS := t.MaxSeats
	if maxS <= 0 {
		maxS = 5 // conservative minimum seat count from PharmacyActivityDishTemp
	}
	left := maxS - t.JoinerCount
	if left < 0 {
		return 0
	}
	return left
}

type PharmacySnapshot struct {
	Synced         bool
	ActivityID     int32
	ClusterKey     string  // canonical sorted serverId list from 219001 (type=2)
	ClusterServers []int64 // servers in the same Round-2 bracket
	JoinedRound2   bool
	Integral       int64
	Rank           int32
	HP             int32
	ReadyDishIDs   []int32 // dish IDs in selfDish.dishList with status==0 (ready to serve)
	OpenTables     []PharmacyOpenTable
	ForbidSpoons   map[int32]bool
	Spoon300       int // 105352 (+300pt)
	Spoon150       int // 105351 (+150pt)
	Spoon50        int // 105350 (+50pt)
	HPItem2        int // 105353
	Coin2          int // 105359
	LastSyncStr    string
}

func (s PharmacySnapshot) TotalTicketPoints() int {
	return s.Spoon300*300 + s.Spoon150*150 + s.Spoon50*50
}

func (s PharmacySnapshot) ActiveTablesCount() int {
	now := time.Now().Unix()
	n := 0
	for _, tb := range s.OpenTables {
		if tb.SeatsLeft(now) > 0 {
			n++
		}
	}
	return n
}

type pharmPlayerState struct {
	mu       sync.Mutex
	snap     PharmacySnapshot
	bag      map[int32]int
	dishSeat map[int32]int // dishId -> seat count from 21003 uniqueConfig
}

var pharmByPlayer sync.Map // *Player -> *pharmPlayerState

func (p *Player) pharmState() *pharmPlayerState {
	if v, ok := pharmByPlayer.Load(p); ok {
		return v.(*pharmPlayerState)
	}
	st := &pharmPlayerState{
		bag:      map[int32]int{},
		dishSeat: map[int32]int{},
	}
	v, _ := pharmByPlayer.LoadOrStore(p, st)
	return v.(*pharmPlayerState)
}

// pharmMergeBagSync parses 012d (S_BAG_DATA_SYNC_MSG) and caches Pharmacy item counts.
// SyncBagMsg { f1: repeated BagDataMsg { f1: int32 propId, f2: string num } }
func (p *Player) pharmMergeBagSync(data []byte) {
	st := p.pharmState()
	updates := map[int32]int{}
	b := data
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
			var propID int32
			var numStr string
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					propID = int32(v)
					sub = sub[k:]
				} else if sn == 2 && styp == protowire.BytesType {
					s, k := protowire.ConsumeString(sub)
					if k < 0 {
						break
					}
					numStr = s
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			switch propID {
			case pharmItemSpoon50, pharmItemSpoon150, pharmItemSpoon300, pharmItemHP2, pharmItemCoin2:
				if cnt, err := strconv.Atoi(strings.TrimSpace(numStr)); err == nil && cnt >= 0 {
					updates[propID] = cnt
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
	if len(updates) == 0 {
		return
	}
	st.mu.Lock()
	for k, v := range updates {
		st.bag[k] = v
	}
	st.snap.Spoon300 = st.bag[pharmItemSpoon300]
	st.snap.Spoon150 = st.bag[pharmItemSpoon150]
	st.snap.Spoon50 = st.bag[pharmItemSpoon50]
	st.snap.HPItem2 = st.bag[pharmItemHP2]
	st.snap.Coin2 = st.bag[pharmItemCoin2]
	st.mu.Unlock()
}

func (p *Player) PharmacySnapshotOf() PharmacySnapshot {
	st := p.pharmState()
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.snap
	cp.Spoon300 = st.bag[pharmItemSpoon300]
	cp.Spoon150 = st.bag[pharmItemSpoon150]
	cp.Spoon50 = st.bag[pharmItemSpoon50]
	cp.HPItem2 = st.bag[pharmItemHP2]
	cp.Coin2 = st.bag[pharmItemCoin2]
	return cp
}

// ---- Wire builders (verified against Pharmacy.proto) -----------------------

func pharmReqActType(aid, typ int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(typ))
	return b
}

func pharmReqUserTable(aid int32, userID int64, page, num int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(userID))
	if page > 0 {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(page))
	}
	if num > 0 {
		b = protowire.AppendTag(b, 4, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(num))
	}
	return b
}

func pharmReqOpenTable(aid int32, dishIDs []int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	for _, id := range dishIDs {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(id))
	}
	return b
}

// pharmReqJoinTable encodes Pharmacy2JoinTableReqMsg:
//
//	activityId=1, userId=2, tableId=3, spoonId=4, otherActivityId=5, oneKey=6
func pharmReqJoinTable(aid int32, targetUserID int64, tableID, spoonID, otherAid int32, oneKey bool) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(targetUserID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(tableID))
	b = protowire.AppendTag(b, 4, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(spoonID))
	if otherAid > 0 {
		b = protowire.AppendTag(b, 5, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(otherAid))
	}
	b = protowire.AppendTag(b, 6, protowire.VarintType)
	if oneKey {
		b = protowire.AppendVarint(b, 1)
	} else {
		b = protowire.AppendVarint(b, 0)
	}
	return b
}

func pharmClusterKeyFromServers(servers []int64, fallbackServer int64) string {
	if len(servers) == 0 {
		return fmt.Sprintf("sv-%d", fallbackServer)
	}
	cp := append([]int64(nil), servers...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	parts := make([]string, 0, len(cp))
	for _, sv := range cp {
		if len(parts) == 0 || parts[len(parts)-1] != strconv.FormatInt(sv, 10) {
			parts = append(parts, strconv.FormatInt(sv, 10))
		}
	}
	if len(parts) > 4 {
		return fmt.Sprintf("Cụm %s..%s (%d sv)", parts[0], parts[len(parts)-1], len(parts))
	}
	return "Cụm " + strings.Join(parts, ",")
}

func parsePharmEnterStageServers(raw []byte) []int64 {
	var out []int64
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 2 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			b = b[m:]
			if int64(v) > 0 {
				out = append(out, int64(v))
			}
		} else if num == 2 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			for len(sub) > 0 {
				v, k := protowire.ConsumeVarint(sub)
				if k < 0 {
					break
				}
				sub = sub[k:]
				if int64(v) > 0 {
					out = append(out, int64(v))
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

func parsePharmUserTables(raw []byte, seatByDish map[int32]int) (integral int64, rank int32, tables []PharmacyOpenTable, forbid map[int32]bool) {
	forbid = map[int32]bool{}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			integral = int64(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			rank = int32(v)
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			var tb PharmacyOpenTable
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
					case 1:
						tb.TableID = int32(v)
					case 2:
						tb.UserDishID = int32(v)
					case 3:
						tb.DishID = int32(v)
					case 4:
						tb.OpenTime = int32(v)
					case 5:
						tb.OverTime = int32(v)
					}
					sub = sub[k:]
				} else if sn == 6 && styp == protowire.BytesType {
					_, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					tb.JoinerCount++
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if tb.TableID > 0 {
				if seatByDish != nil && seatByDish[tb.DishID] > 0 {
					tb.MaxSeats = seatByDish[tb.DishID]
				} else {
					tb.MaxSeats = 5
				}
				tables = append(tables, tb)
			}
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			forbid[int32(v)] = true
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	return integral, rank, tables, forbid
}

func parsePharmSelfDish(raw []byte) (joined bool, integral int64, hp int32, readyDishes []int32) {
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
					case 1:
						joined = v != 0
					case 4:
						integral = int64(v)
					case 5:
						hp = int32(v)
					}
					sub = sub[k:]
				} else if sn == 9 && styp == protowire.BytesType {
					dm, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					var uid, status int32
					for len(dm) > 0 {
						dn, dtyp, dnn := protowire.ConsumeTag(dm)
						if dnn < 0 {
							break
						}
						dm = dm[dnn:]
						if dtyp == protowire.VarintType {
							dv, dk := protowire.ConsumeVarint(dm)
							if dk < 0 {
								break
							}
							if dn == 1 {
								uid = int32(dv)
							} else if dn == 3 {
								status = int32(dv)
							}
							dm = dm[dk:]
						} else {
							dk := protowire.ConsumeFieldValue(dn, dtyp, dm)
							if dk < 0 {
								break
							}
							dm = dm[dk:]
						}
					}
					if uid > 0 && status == 0 {
						readyDishes = append(readyDishes, uid)
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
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
	return joined, integral, hp, readyDishes
}

// PharmacySync refreshes cluster servers (219001), self dish/HP (219030), and open tables/rank (219041).
func (p *Player) PharmacySync() string {
	aid, ok := p.activeIDForType(pharmacyActivityType)
	if !ok || aid <= 0 {
		return "Đại Hội Luyện Đan (190) chưa mở"
	}
	st := p.pharmState()
	var servers []int64
	if r1, err := p.phase2RoundTrip(PHARM_ENTER_STAGE_CMD, SERVER_PHARM_ENTER_STAGE, pharmReqActType(aid, 2), 4*time.Second); err == nil {
		servers = parsePharmEnterStageServers(r1)
	}
	var joined bool
	var integral int64
	var hp int32
	var readyDishes []int32
	if r2, err := p.phase2RoundTrip(PHARM2_SELF_DISH_CMD, SERVER_PHARM2_SELF_DISH, tylooReqActID(aid), 4*time.Second); err == nil {
		joined, integral, hp, readyDishes = parsePharmSelfDish(r2)
	}
	var rank int32
	var tables []PharmacyOpenTable
	var forbid map[int32]bool
	if r3, err := p.phase2RoundTrip(PHARM2_USER_TABLE_CMD, SERVER_PHARM2_USER_TABLE, pharmReqUserTable(aid, int64(p.UID), 1, 20), 4*time.Second); err == nil {
		st.mu.Lock()
		seatMap := st.dishSeat
		st.mu.Unlock()
		ig2, rk, tbs, fb := parsePharmUserTables(r3, seatMap)
		if ig2 > 0 {
			integral = ig2
		}
		rank = rk
		tables = tbs
		forbid = fb
	}

	st.mu.Lock()
	st.snap.Synced = true
	st.snap.ActivityID = aid
	st.snap.ClusterServers = servers
	st.snap.ClusterKey = pharmClusterKeyFromServers(servers, int64(p.ServerID))
	st.snap.JoinedRound2 = joined
	st.snap.Integral = integral
	st.snap.Rank = rank
	st.snap.HP = hp
	st.snap.ReadyDishIDs = readyDishes
	st.snap.OpenTables = tables
	st.snap.ForbidSpoons = forbid
	st.snap.Spoon300 = st.bag[pharmItemSpoon300]
	st.snap.Spoon150 = st.bag[pharmItemSpoon150]
	st.snap.Spoon50 = st.bag[pharmItemSpoon50]
	st.snap.HPItem2 = st.bag[pharmItemHP2]
	st.snap.Coin2 = st.bag[pharmItemCoin2]
	st.snap.LastSyncStr = time.Now().In(ictZone).Format("15:04:05")
	snap := st.snap
	st.mu.Unlock()

	return fmt.Sprintf("%s · Hạng #%d · %dđ · %d bàn mở · Vé %d/%d/%d",
		snap.ClusterKey, snap.Rank, snap.Integral, snap.ActiveTablesCount(), snap.Spoon300, snap.Spoon150, snap.Spoon50)
}

// PharmacySafeWelfare claims ONLY 0-Jade rewards:
//   - Worship for all 3 rounds (219022, type 1..3 -> 50 Jade each)
//   - Free 0đ packs ONLY (allowJade=false -> NEVER buys 388/588/988/2488 Jade packs!)
//   - Union recharge milestones (21045 type=84 -> 105350/105351/105352),
//     8 daily missions (21033 -> 105353 + 105350), and achievements (21022).
func (p *Player) PharmacySafeWelfare() string {
	aid, ok := p.activeIDForType(pharmacyActivityType)
	if !ok || aid <= 0 {
		return "Đại Hội Luyện Đan (190) chưa mở"
	}
	for _, stg := range []int32{1, 2, 3} {
		_, _ = p.phase2RoundTrip(PHARM_WORSHIP_CMD, SERVER_PHARM_WORSHIP, pharmReqActType(aid, stg), 2*time.Second)
		time.Sleep(120 * time.Millisecond)
	}
	st := p.phase2Ensure()
	st.mu.Lock()
	c := st.cfgByTy[pharmacyActivityType]
	st.mu.Unlock()
	if c == nil || time.Since(c.updatedAt) > 30*time.Minute {
		p.activityPull(aid)
		time.Sleep(1200 * time.Millisecond)
		st.mu.Lock()
		c = st.cfgByTy[pharmacyActivityType]
		st.mu.Unlock()
	}
	bought, claimed := 0, 0
	if c != nil {
		// STRICTLY allowJade = false so clones NEVER spend Jade on 388/588/988/2488 packs!
		bought, claimed = p.genericWelfareCore(aid, c.mallCfgs, c.condCfgs, false)
	}
	_ = p.PharmacySync()
	snap := p.PharmacySnapshotOf()
	return fmt.Sprintf("Bái lạy + %d gói 0đ + %d mốc/NV (0 Ngọc) · Vé hiện có: %d(300đ) / %d(150đ) / %d(50đ)",
		bought, claimed, snap.Spoon300, snap.Spoon150, snap.Spoon50)
}

// PharmacyMainOpenTables serves any ready (unserved) Round-2 dishes on a Main account's board.
func (p *Player) PharmacyMainOpenTables() string {
	aid, ok := p.activeIDForType(pharmacyActivityType)
	if !ok || aid <= 0 {
		return "Đại Hội Luyện Đan (190) chưa mở"
	}
	_ = p.PharmacySync()
	snap := p.PharmacySnapshotOf()
	if len(snap.ReadyDishIDs) == 0 {
		return fmt.Sprintf("Không có đan sẵn để mở bàn (đang có %d bàn mở)", snap.ActiveTablesCount())
	}
	raw, err := p.phase2RoundTrip(PHARM2_SERVE_DISH_CMD, SERVER_PHARM2_SERVE_DISH, pharmReqOpenTable(aid, snap.ReadyDishIDs), 4*time.Second)
	if err != nil {
		return "Mở bàn Vòng 2: timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	_ = p.PharmacySync()
	if ret != 0 {
		return fmt.Sprintf("Mở bàn Vòng 2: server trả ret=%d", ret)
	}
	return fmt.Sprintf("Đã mở %d bàn mới (tổng %d bàn đang mở)", len(snap.ReadyDishIDs), p.PharmacySnapshotOf().ActiveTablesCount())
}

// ---- Multi-Main / Multi-Clone Equal-Tier Quota Planner ---------------------

type PharmacyRoleCfg struct {
	IsMain bool `json:"is_main"`
	Weight int  `json:"weight"` // >=1, default 1
	Locked bool `json:"locked"` // true = skip receiving tickets
}

type PharmacyGlobalCfg struct {
	Mode  string                     `json:"mode"`  // "round_robin" | "target_first"
	Roles map[string]PharmacyRoleCfg `json:"roles"` // accID -> role config
}

type PharmMainInput struct {
	AccID      string
	Username   string
	IngameName string
	GameUID    int64
	ServerID   int64
	ActivityID int32
	ClusterKey string
	Weight     int
	Locked     bool
	Rank       int32
	Integral   int64
}

type PharmCloneInput struct {
	AccID      string
	Username   string
	ServerID   int64
	ActivityID int32
	ClusterKey string
	Spoon300   int
	Spoon150   int
	Spoon50    int
}

type PharmMainAllocation struct {
	Main     PharmMainInput
	Quota300 int
	Quota150 int
	Quota50  int
	EstPts   int
}

type PharmDrainStep struct {
	CloneAccID string
	MainAccID  string
	MainUID    int64
	MainActID  int32
	SpoonID    int32 // 105352 | 105351 | 105350
	Points     int
}

type PharmClusterPlan struct {
	ClusterKey  string
	CloneCount  int
	Total300    int
	Total150    int
	Total50     int
	TotalPts    int
	Allocations []PharmMainAllocation
	Steps       []PharmDrainStep
}

// pharmSplitTier splits total tickets across weights proportionally, awarding remainder
// tickets one-by-one in slice order (caller pre-sorts mains by priority).
func pharmSplitTier(total int, weights []int) []int {
	n := len(weights)
	out := make([]int, n)
	if n == 0 || total <= 0 {
		return out
	}
	sumW := 0
	for _, w := range weights {
		if w < 1 {
			w = 1
		}
		sumW += w
	}
	assigned := 0
	for i, w := range weights {
		if w < 1 {
			w = 1
		}
		q := (total * w) / sumW
		out[i] = q
		assigned += q
	}
	rem := total - assigned
	for i := 0; i < rem; i++ {
		out[i%n]++
	}
	return out
}

// PlanPharmacyDistribution groups Mains and Clones by ClusterKey, splits EACH ticket tier
// (105352 / 105351 / 105350) fairly by weight across unlocked Mains in that cluster, and
// builds an interleaved step list (round_robin or target_first, big tickets first).
func PlanPharmacyDistribution(mains []PharmMainInput, clones []PharmCloneInput, mode string) []PharmClusterPlan {
	if mode != "target_first" {
		mode = "round_robin"
	}
	mainsByCluster := map[string][]PharmMainInput{}
	clonesByCluster := map[string][]PharmCloneInput{}
	clusterSet := map[string]bool{}

	for _, m := range mains {
		if m.Locked {
			continue
		}
		if m.Weight < 1 {
			m.Weight = 1
		}
		ck := m.ClusterKey
		if ck == "" {
			ck = fmt.Sprintf("sv-%d", m.ServerID)
		}
		m.ClusterKey = ck
		mainsByCluster[ck] = append(mainsByCluster[ck], m)
		clusterSet[ck] = true
	}
	for _, c := range clones {
		if c.Spoon300 <= 0 && c.Spoon150 <= 0 && c.Spoon50 <= 0 {
			continue
		}
		ck := c.ClusterKey
		if ck == "" {
			ck = fmt.Sprintf("sv-%d", c.ServerID)
		}
		c.ClusterKey = ck
		clonesByCluster[ck] = append(clonesByCluster[ck], c)
	}

	var keys []string
	for k := range clusterSet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var plans []PharmClusterPlan
	for _, ck := range keys {
		cMains := append([]PharmMainInput(nil), mainsByCluster[ck]...)
		cClones := append([]PharmCloneInput(nil), clonesByCluster[ck]...)
		if mode == "target_first" {
			// Prioritize Mains closest to Top 10: ranks > 10 sorted ascending (11, 12, ...),
			// then already-in-Top-10 sorted descending (10, 9, ...), then unranked (0) by highest score.
			sort.Slice(cMains, func(i, j int) bool {
				ri, rj := cMains[i].Rank, cMains[j].Rank
				inI := ri > 0 && ri <= 10
				inJ := rj > 0 && rj <= 10
				if !inI && inJ {
					return true
				}
				if inI && !inJ {
					return false
				}
				if !inI && !inJ {
					if ri > 0 && rj > 0 && ri != rj {
						return ri < rj
					}
					if cMains[i].Integral != cMains[j].Integral {
						return cMains[i].Integral > cMains[j].Integral
					}
					return cMains[i].AccID < cMains[j].AccID
				}
				return ri > rj
			})
		} else {
			sort.Slice(cMains, func(i, j int) bool {
				if cMains[i].Weight != cMains[j].Weight {
					return cMains[i].Weight > cMains[j].Weight
				}
				return cMains[i].AccID < cMains[j].AccID
			})
		}

		var tot300, tot150, tot50 int
		for _, c := range cClones {
			tot300 += c.Spoon300
			tot150 += c.Spoon150
			tot50 += c.Spoon50
		}
		weights := make([]int, len(cMains))
		for i, m := range cMains {
			weights[i] = m.Weight
		}
		q300 := pharmSplitTier(tot300, weights)
		q150 := pharmSplitTier(tot150, weights)
		q50 := pharmSplitTier(tot50, weights)

		allocs := make([]PharmMainAllocation, len(cMains))
		for i, m := range cMains {
			allocs[i] = PharmMainAllocation{
				Main:     m,
				Quota300: q300[i],
				Quota150: q150[i],
				Quota50:  q50[i],
				EstPts:   q300[i]*300 + q150[i]*150 + q50[i]*50,
			}
		}

		// Build ordered step queue: big tickets first (300 -> 150 -> 50).
		// In round_robin: interleave 1 ticket per Main per pass so every Main receives all tiers evenly.
		// In target_first: finish Main 0's quota across 300->150->50, then Main 1, etc.
		var steps []PharmDrainStep
		rem300 := append([]int(nil), q300...)
		rem150 := append([]int(nil), q150...)
		rem50 := append([]int(nil), q50...)

		// Clone inventories (mutated locally during planning)
		cInv := append([]PharmCloneInput(nil), cClones...)
		takeClone := func(spoonID int32) string {
			for i := range cInv {
				switch spoonID {
				case pharmItemSpoon300:
					if cInv[i].Spoon300 > 0 {
						cInv[i].Spoon300--
						return cInv[i].AccID
					}
				case pharmItemSpoon150:
					if cInv[i].Spoon150 > 0 {
						cInv[i].Spoon150--
						return cInv[i].AccID
					}
				case pharmItemSpoon50:
					if cInv[i].Spoon50 > 0 {
						cInv[i].Spoon50--
						return cInv[i].AccID
					}
				}
			}
			return ""
		}

		if mode == "target_first" {
			for mi, m := range cMains {
				for _, tier := range []struct {
					id  int32
					pts int
					rem *int
				}{
					{pharmItemSpoon300, 300, &rem300[mi]},
					{pharmItemSpoon150, 150, &rem150[mi]},
					{pharmItemSpoon50, 50, &rem50[mi]},
				} {
					for *tier.rem > 0 {
						cid := takeClone(tier.id)
						if cid == "" {
							break
						}
						*tier.rem--
						steps = append(steps, PharmDrainStep{
							CloneAccID: cid,
							MainAccID:  m.AccID,
							MainUID:    m.GameUID,
							MainActID:  m.ActivityID,
							SpoonID:    tier.id,
							Points:     tier.pts,
						})
					}
				}
			}
		} else {
			// round_robin: for each tier (300 -> 150 -> 50), rotate across Mains 1 ticket at a time
			for _, tier := range []struct {
				id  int32
				pts int
				rem []int
			}{
				{pharmItemSpoon300, 300, rem300},
				{pharmItemSpoon150, 150, rem150},
				{pharmItemSpoon50, 50, rem50},
			} {
				for {
					progressed := false
					for mi, m := range cMains {
						if tier.rem[mi] <= 0 {
							continue
						}
						cid := takeClone(tier.id)
						if cid == "" {
							tier.rem[mi] = 0
							continue
						}
						tier.rem[mi]--
						progressed = true
						steps = append(steps, PharmDrainStep{
							CloneAccID: cid,
							MainAccID:  m.AccID,
							MainUID:    m.GameUID,
							MainActID:  m.ActivityID,
							SpoonID:    tier.id,
							Points:     tier.pts,
						})
					}
					if !progressed {
						break
					}
				}
			}
		}

		plans = append(plans, PharmClusterPlan{
			ClusterKey:  ck,
			CloneCount:  len(cClones),
			Total300:    tot300,
			Total150:    tot150,
			Total50:     tot50,
			TotalPts:    tot300*300 + tot150*150 + tot50*50,
			Allocations: allocs,
			Steps:       steps,
		})
	}
	return plans
}

// ---- Live Drain Runner & Web UI (/ev/luyendan) -----------------------------

var pharmRunner = struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	status  string
	sent    int
	total   int
	ptsSent int
}{}

func pharmRunnerStatus() (running bool, status string, sent, total, pts int) {
	pharmRunner.mu.Lock()
	defer pharmRunner.mu.Unlock()
	return pharmRunner.running, pharmRunner.status, pharmRunner.sent, pharmRunner.total, pharmRunner.ptsSent
}

func (t *TeleBot) loadPharmacyCfg(accs []model.User) PharmacyGlobalCfg {
	cfg := PharmacyGlobalCfg{Mode: "round_robin", Roles: map[string]PharmacyRoleCfg{}}
	if len(accs) > 0 {
		accs[0].LoadEventConfig("luyendan", &cfg)
	}
	if cfg.Mode != "target_first" {
		cfg.Mode = "round_robin"
	}
	if cfg.Roles == nil {
		cfg.Roles = map[string]PharmacyRoleCfg{}
	}
	return cfg
}

func (t *TeleBot) buildPharmacyInputs(accs []model.User, cfg PharmacyGlobalCfg) (mains []PharmMainInput, clones []PharmCloneInput, onlineMap map[string]*Player) {
	onlineMap = map[string]*Player{}
	for _, a := range accs {
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		v, ok := t.session.Load(id)
		if !ok {
			continue
		}
		pl, ok := v.(*Player)
		if !ok || !pl.Running {
			continue
		}
		onlineMap[a.ID] = pl
		snap := pl.PharmacySnapshotOf()
		aid := snap.ActivityID
		if aid == 0 {
			aid, _ = pl.activeIDForType(pharmacyActivityType)
		}
		ck := snap.ClusterKey
		if ck == "" {
			ck = fmt.Sprintf("sv-%d", a.ServerID)
		}
		role := cfg.Roles[a.ID]
		if role.IsMain {
			w := role.Weight
			if w < 1 {
				w = 1
			}
			mains = append(mains, PharmMainInput{
				AccID:      a.ID,
				Username:   a.Username,
				IngameName: a.IngameName,
				GameUID:    int64(pl.UID),
				ServerID:   int64(a.ServerID),
				ActivityID: aid,
				ClusterKey: ck,
				Weight:     w,
				Locked:     role.Locked,
				Rank:       snap.Rank,
				Integral:   snap.Integral,
			})
		} else {
			clones = append(clones, PharmCloneInput{
				AccID:      a.ID,
				Username:   a.Username,
				ServerID:   int64(a.ServerID),
				ActivityID: aid,
				ClusterKey: ck,
				Spoon300:   snap.Spoon300,
				Spoon150:   snap.Spoon150,
				Spoon50:    snap.Spoon50,
			})
		}
	}
	return mains, clones, onlineMap
}

func (t *TeleBot) startPharmacyDrain(chatID int64, accs []model.User, cfg PharmacyGlobalCfg) string {
	mains, clones, onlineMap := t.buildPharmacyInputs(accs, cfg)
	plans := PlanPharmacyDistribution(mains, clones, cfg.Mode)
	var allSteps []PharmDrainStep
	for _, pl := range plans {
		allSteps = append(allSteps, pl.Steps...)
	}
	if len(allSteps) == 0 {
		return "!!Chưa có bước xả vé nào (hãy chọn ít nhất 1 Acc Chính, bấm Đồng bộ & Nhận Quà FREE trước)"
	}

	pharmRunner.mu.Lock()
	if pharmRunner.running {
		pharmRunner.mu.Unlock()
		return "!!Đang có tiến trình xả vé chạy, hãy bấm Dừng trước"
	}
	ctx, cancel := context.WithCancel(context.Background())
	pharmRunner.running = true
	pharmRunner.cancel = cancel
	pharmRunner.sent = 0
	pharmRunner.total = len(allSteps)
	pharmRunner.ptsSent = 0
	pharmRunner.status = fmt.Sprintf("Đang xả 0/%d vé…", len(allSteps))
	pharmRunner.mu.Unlock()

	go func() {
		defer func() {
			pharmRunner.mu.Lock()
			pharmRunner.running = false
			pharmRunner.cancel = nil
			pharmRunner.mu.Unlock()
		}()

		// Track open table cache per Main to avoid spamming 219041 on every single ticket
		type tableCache struct {
			tables   []PharmacyOpenTable
			fetched  time.Time
			forbid   map[int32]bool
			noTables bool
		}
		mainTables := map[string]*tableCache{}

		pickOpenTable := func(clone *Player, step PharmDrainStep) (int32, bool) {
			tc := mainTables[step.MainAccID]
			now := time.Now()
			if tc == nil || now.Sub(tc.fetched) > 15*time.Second {
				aid := clone.PharmacySnapshotOf().ActivityID
				if aid == 0 {
					aid, _ = clone.activeIDForType(pharmacyActivityType)
				}
				if aid == 0 {
					return 0, false
				}
				raw, err := clone.phase2RoundTrip(PHARM2_USER_TABLE_CMD, SERVER_PHARM2_USER_TABLE, pharmReqUserTable(aid, step.MainUID, 1, 20), 4*time.Second)
				if err != nil {
					return 0, false
				}
				_, _, tbs, fb := parsePharmUserTables(raw, nil)
				tc = &tableCache{tables: tbs, fetched: now, forbid: fb}
				mainTables[step.MainAccID] = tc
			}
			if tc.forbid[step.SpoonID] {
				return 0, false
			}
			nowSec := now.Unix()
			for i := range tc.tables {
				if tc.tables[i].SeatsLeft(nowSec) > 0 {
					tc.tables[i].JoinerCount++ // optimistic seat decrement
					return tc.tables[i].TableID, true
				}
			}
			// If Main is online in this bot and has ready dishes, auto-open a table once!
			if mainPl := onlineMap[step.MainAccID]; mainPl != nil && !tc.noTables {
				_ = mainPl.PharmacyMainOpenTables()
				time.Sleep(350 * time.Millisecond)
				aid := clone.PharmacySnapshotOf().ActivityID
				if aid == 0 {
					aid, _ = clone.activeIDForType(pharmacyActivityType)
				}
				if raw, err := clone.phase2RoundTrip(PHARM2_USER_TABLE_CMD, SERVER_PHARM2_USER_TABLE, pharmReqUserTable(aid, step.MainUID, 1, 20), 4*time.Second); err == nil {
					_, _, tbs, fb := parsePharmUserTables(raw, nil)
					tc = &tableCache{tables: tbs, fetched: time.Now(), forbid: fb}
					mainTables[step.MainAccID] = tc
					for i := range tc.tables {
						if tc.tables[i].SeatsLeft(time.Now().Unix()) > 0 {
							tc.tables[i].JoinerCount++
							return tc.tables[i].TableID, true
						}
					}
				}
				tc.noTables = true
			}
			return 0, false
		}

		sent, skipped, pts := 0, 0, 0
		for _, step := range allSteps {
			if ctx.Err() != nil {
				break
			}
			clone := onlineMap[step.CloneAccID]
			if clone == nil || !clone.Running {
				skipped++
				continue
			}
			aid := clone.PharmacySnapshotOf().ActivityID
			if aid == 0 {
				aid, _ = clone.activeIDForType(pharmacyActivityType)
			}
			if aid == 0 {
				skipped++
				continue
			}
			tableID, ok := pickOpenTable(clone, step)
			if !ok || tableID <= 0 {
				skipped++
				continue
			}
			req := pharmReqJoinTable(aid, step.MainUID, tableID, step.SpoonID, step.MainActID, false)
			raw, err := clone.phase2RoundTrip(PHARM2_JOIN_TABLE_CMD, SERVER_PHARM2_JOIN_TABLE, req, 4*time.Second)
			if err == nil {
				ret, _ := tylooExtractFieldBytes(raw, 1)
				if ret == 0 {
					sent++
					pts += step.Points
				} else {
					// Table might have just filled up; force refresh next time
					delete(mainTables, step.MainAccID)
					skipped++
				}
			} else {
				skipped++
			}
			pharmRunner.mu.Lock()
			pharmRunner.sent = sent
			pharmRunner.ptsSent = pts
			pharmRunner.status = fmt.Sprintf("Đang xả %d/%d vé (+%dđ, bỏ qua %d)…", sent, len(allSteps), pts, skipped)
			pharmRunner.mu.Unlock()

			select {
			case <-ctx.Done():
			case <-time.After(350 * time.Millisecond):
			}
		}

		finalMsg := fmt.Sprintf("Hoàn tất xả %d/%d vé (+%d điểm, bỏ qua %d — do bàn đầy/hết vé/dừng)", sent, len(allSteps), pts, skipped)
		pharmRunner.mu.Lock()
		pharmRunner.status = finalMsg
		pharmRunner.mu.Unlock()
		t.pushNotify(chatID, "🧪 Đại Hội Luyện Đan: "+finalMsg)
	}()

	return fmt.Sprintf("Đã bắt đầu xả %d vé theo kế hoạch (%s)…", len(allSteps), cfg.Mode)
}

func (t *TeleBot) webPharmacyPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webPharmacyAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/luyendan", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, pharmacyActivityType, 0)
	cfg := t.loadPharmacyCfg(accs)

	type row struct {
		U      model.User
		Online bool
		Role   PharmacyRoleCfg
		Snap   PharmacySnapshot
	}
	var rows []row
	onN := 0
	for _, a := range accs {
		var snap PharmacySnapshot
		online := false
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					online = true
					onN++
					snap = pl.PharmacySnapshotOf()
				}
			}
		}
		role := cfg.Roles[a.ID]
		if role.Weight < 1 {
			role.Weight = 1
		}
		rows = append(rows, row{U: a, Online: online, Role: role, Snap: snap})
	}
	mains, clones, _ := t.buildPharmacyInputs(accs, cfg)
	plans := PlanPharmacyDistribution(mains, clones, cfg.Mode)
	running, runStatus, sent, total, pts := pharmRunnerStatus()

	t.webRender(w, r, "ev_luyendan", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Cfg": cfg, "Rows": rows,
		"OnlineN": onN, "TotalN": len(rows), "Plans": plans,
		"Running": running, "RunStatus": runStatus, "Sent": sent, "Total": total, "PtsSent": pts,
	})
}

func (t *TeleBot) webPharmacyAction(r *http.Request, chatID int64, leaderID string) string {
	d := t.ydb.GetDB()
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Luyện Đan): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}

	switch act {
	case "sync_all":
		return forAll("đồng bộ Cụm + Bàn + Vé Vòng 2", func(p *Player) string { return p.PharmacySync() })
	case "welfare_free_all":
		return forAll("nhận Quà FREE 0 Ngọc (Bái lạy + 3 gói 0đ + Mốc nạp + NV)", func(p *Player) string { return p.PharmacySafeWelfare() })
	case "open_main_tables":
		cfg := t.loadPharmacyCfg(accs)
		n := 0
		for _, a := range accs {
			if !cfg.Roles[a.ID].IsMain {
				continue
			}
			if pl, _ := getOnline(a.ID); pl != nil {
				n++
				go func(p *Player, un string) { t.pushNotify(chatID, un+" (Luyện Đan): "+p.PharmacyMainOpenTables()) }(pl, a.Username)
			}
		}
		if n == 0 {
			return "!!chưa có Acc Chính nào đang online"
		}
		return fmt.Sprintf("Đang mở bàn sẵn cho %d Acc Chính online…", n)
	case "save_plan":
		_ = r.ParseForm()
		mode := r.FormValue("mode")
		if mode != "target_first" {
			mode = "round_robin"
		}
		cfg := PharmacyGlobalCfg{Mode: mode, Roles: map[string]PharmacyRoleCfg{}}
		mainCount := 0
		for _, a := range accs {
			isMain := r.FormValue("main_"+a.ID) == "on"
			locked := r.FormValue("lock_"+a.ID) == "on"
			w, _ := strconv.Atoi(r.FormValue("weight_" + a.ID))
			if w < 1 {
				w = 1
			}
			if w > 20 {
				w = 20
			}
			if isMain {
				mainCount++
			}
			cfg.Roles[a.ID] = PharmacyRoleCfg{IsMain: isMain, Weight: w, Locked: locked}
		}
		if len(accs) > 0 {
			accs[0].SaveEventConfig("luyendan", cfg)
			_ = model.CreateUser(d, &accs[0])
		}
		return fmt.Sprintf("Đã lưu cấu hình chia vé (%d Acc Chính · chế độ %s)", mainCount, mode)
	case "start_drain":
		cfg := t.loadPharmacyCfg(accs)
		return t.startPharmacyDrain(chatID, accs, cfg)
	case "stop_drain":
		pharmRunner.mu.Lock()
		if pharmRunner.cancel != nil {
			pharmRunner.cancel()
		}
		pharmRunner.mu.Unlock()
		return "Đã gửi lệnh dừng xả vé Đại Hội Luyện Đan"
	}
	return "!!thao tác không hợp lệ"
}
