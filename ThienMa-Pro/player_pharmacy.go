package tytd_go

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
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
	PHARM_ENTER_CMD        = "00035782" // 219010 -> 4a42 PharmacyEnterReq{activityId=1}
	PHARM_WORSHIP_CMD      = "0003578e" // 219022 -> 4a4e PharmacyWorshipReqMsg{activityId=1, type=2}
	PHARM2_SELF_DISH_CMD   = "00035796" // 219030 -> 4a56 Pharmacy2SelfDishReqMsg{activityId=1}
	PHARM2_COOKER_LIST_CMD = "00035797" // 219031 -> 4a57 Pharmacy2CookerReqMsg{activityId=1, targetServerId=2}
	PHARM2_PICK_DISH_CMD   = "00035798" // 219032 -> 4a58 Pharmacy2MakeDishReqMsg{activityId=1, times=2}
	PHARM2_SERVE_DISH_CMD  = "00035799" // 219033 -> 4a59 Pharmacy2OpenTableReqMsg{activityId=1, repeated dishId=2}
	PHARM2_JOIN_TABLE_CMD  = "0003579a" // 219034 -> 4a5a Pharmacy2JoinTableReqMsg{activityId=1, userId=2, tableId=3, spoonId=4, otherActivityId=5, oneKey=6}
	PHARM2_MERGE_DISH_CMD  = "0003579c" // 219036 -> 4a5c Pharmacy2MergeDishReqMsg{activityId=1}
	PHARM2_SEARCH_ONE_CMD  = "0003579f" // 219039 -> 4a5f Pharmacy2SearchOneReqMsg{activityId=1, searchId=2, serverId=3}
	PHARM2_SEARCH_LIST_CMD = "000357a0" // 219040 -> 4a60 Pharmacy2SearchReqMsg{activityId=1} -> marryList/unionList
	PHARM2_USER_TABLE_CMD  = "000357a1" // 219041 -> 4a61 Pharmacy2UserIdTableReqMsg{activityId=1, userId=2, page=3, num=4}

	// Round 3 (Lễ Hội Đan Đạo — Free Quick Tasting, 0 items required)
	PHARM3_COOKER_RED_CMD   = "0003577e" // 219006 -> 4a3e Pharmacy3CookerRedReqMsg{activityId=1}
	PHARM3_COOKER_LIST_CMD  = "000357aa" // 219050 -> 4a6a Pharmacy3CookerReqMsg{activityId=1, userId=2}
	PHARM3_JOIN_BANQUET_CMD = "000357ac" // 219052 -> 4a6c Pharmacy3JoinBanquetReqMsg{activityId=1, userId=2, banquetId=3}
	PHARM3_USER_BANQUET_CMD = "000357af" // 219055 -> 4a6f Pharmacy3GetUserBanquetReqMsg{activityId=1, userId=2, isSync=3}
	PHARM3_EAT_REWARD_CMD   = "000357b4" // 219060 -> 4a74 Pharmacy3GetEatRewardReqMsg{activityId=1, targetPlayerId=2, conditionId=3}
	PHARM3_EAT_COND_CMD     = "000357b5" // 219061 -> 4a75 Pharmacy3GetEatConditionReqMsg{activityId=1, targetPlayerId=2}

	SERVER_PHARM_ENTER_STAGE  = "4a39"
	SERVER_PHARM_ENTER        = "4a42"
	SERVER_PHARM_WORSHIP      = "4a4e"
	SERVER_PHARM2_SELF_DISH   = "4a56"
	SERVER_PHARM2_COOKER_LIST = "4a57"
	SERVER_PHARM2_PICK_DISH   = "4a58"
	SERVER_PHARM2_SERVE_DISH  = "4a59"
	SERVER_PHARM2_JOIN_TABLE  = "4a5a"
	SERVER_PHARM2_MERGE_DISH  = "4a5c"
	SERVER_PHARM2_SEARCH_ONE  = "4a5f"
	SERVER_PHARM2_SEARCH_LIST = "4a60"
	SERVER_PHARM2_USER_TABLE  = "4a61"

	SERVER_PHARM3_COOKER_RED   = "4a3e"
	SERVER_PHARM3_COOKER_LIST  = "4a6a"
	SERVER_PHARM3_JOIN_BANQUET = "4a6c"
	SERVER_PHARM3_USER_BANQUET = "4a6f"
	SERVER_PHARM3_EAT_REWARD   = "4a74"
	SERVER_PHARM3_EAT_COND     = "4a75"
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
	JoinerUIDs  map[int64]bool
}

func (t PharmacyOpenTable) HasJoined(uid int64) bool {
	return uid > 0 && t.JoinerUIDs != nil && t.JoinerUIDs[uid]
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

func pharmReqSearchOne(aid int32, searchID string, serverID int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendString(b, searchID)
	if serverID > 0 {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(serverID))
	}
	return b
}

// parsePharmPlayerBaseData decodes PlayerBaseDataMsg (WatchPlayer.proto):
//
//	playerId=1, nickName=3, unionData=6 (UnionBaseData: name=4), serverId=8
func parsePharmPlayerBaseData(b []byte) (uid int64, nick, unionName string, serverID int64) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			uid = int64(v)
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return
			}
			nick = s
			b = b[m:]
		case num == 6 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 4 && styp == protowire.BytesType {
					un, k := protowire.ConsumeString(sub)
					if k < 0 {
						break
					}
					unionName = un
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
		case num == 8 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			serverID = int64(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	return uid, nick, unionName, serverID
}

// pharmDishInfo returns exact seat count and Vietnamese quality label for Pharmacy2 dishId
// (verified from live aid=9065869 PharmacyActivityDishTemp).
func pharmDishInfo(dishID int32) (maxSeats int, qualityLabel string) {
	switch dishID {
	case 10001, 10002:
		return 10, "Đỏ (10 slot)"
	case 10003, 10004:
		return 7, "Cam (7 slot)"
	case 10005, 10006:
		return 6, "Tím (6 slot)"
	case 10007, 10008:
		return 5, "Lam (5 slot)"
	default:
		return 5, fmt.Sprintf("Đan #%d", dishID)
	}
}

func parsePharmSearchOneResp(raw []byte) (uid int64, nick, unionName string, serverID int64) {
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
				if sn == 1 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					uid = int64(v)
					sub = sub[k:]
				} else if sn == 3 && styp == protowire.BytesType {
					ui, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					pid2, nk, un, sv := parsePharmPlayerBaseData(ui)
					if nk != "" {
						nick = nk
					}
					if un != "" {
						unionName = un
					}
					if sv > 0 {
						serverID = sv
					}
					if uid == 0 && pid2 > 0 {
						uid = pid2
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
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return uid, nick, unionName, serverID
}

// PharmTargetTableView holds display-ready info for one open Round-2 table.
type PharmTargetTableView struct {
	TableID      int32
	DishID       int32
	QualityLabel string
	JoinerCount  int
	MaxSeats     int
	SeatsLeft    int
	RemainStr    string
}

// PharmTargetInfo stores the searched external Main account details (can be online on phone).
type PharmTargetInfo struct {
	UID        int64
	NickName   string
	UnionName  string
	ServerID   int64
	Query      string
	Rank       int32
	Integral   int64
	OpenTables int
	SeatsLeft  int
	Tables     []PharmTargetTableView
	UpdatedAt  string
}

var pharmTargetCache = struct {
	mu     sync.Mutex
	byLead map[string]*PharmTargetInfo
}{byLead: map[string]*PharmTargetInfo{}}

func pharmGetTarget(leaderID string) *PharmTargetInfo {
	pharmTargetCache.mu.Lock()
	defer pharmTargetCache.mu.Unlock()
	if v := pharmTargetCache.byLead[leaderID]; v != nil {
		cp := *v
		return &cp
	}
	return nil
}

func pharmSetTarget(leaderID string, info *PharmTargetInfo) {
	pharmTargetCache.mu.Lock()
	defer pharmTargetCache.mu.Unlock()
	if info == nil {
		delete(pharmTargetCache.byLead, leaderID)
		return
	}
	cp := *info
	pharmTargetCache.byLead[leaderID] = &cp
}

func pharmErrText(ret int32) string {
	switch ret {
	case 0:
		return "OK"
	case 19037:
		return "Bàn này acc đã đánh giá rồi (19037)"
	case 19040:
		return "Bàn thử đan đã kết thúc (19040)"
	case 19041:
		return "Bàn đã đủ người thử đan (19041)"
	case 19042:
		return "Ngoài giờ mở Hội Đan (19042)"
	case 19043:
		return "Không tìm thấy thông tin người chơi (19043)"
	case 19045, 19049:
		return fmt.Sprintf("Acc chưa có tư cách Vòng 2 (ret=%d)", ret)
	case 19046:
		return "Chưa có bàn luyện đan nào mở (19046)"
	case 19047:
		return "Không thể tìm chính mình (19047)"
	case 19048:
		return "Loại vé này bị cấm tại bàn (19048)"
	case 19062:
		return "Số người đánh giá đạt giới hạn (19062)"
	case 19063:
		return "Đạo Hữu mục tiêu chưa thăng cấp Vòng 3 (19063)"
	case 19064:
		return "Không tìm thấy đối phương trong bảng Vòng 3 (19064)"
	case 19065:
		return "Đại hội Luyện Đan đã kết thúc (19065)"
	case 19066:
		return "Không đủ thuốc để mở Đan Hội (19066)"
	case 19067:
		return "Hiện không phải thời gian mở Đan Hội (19067)"
	case 19068:
		return "Mỗi bàn chỉ được tham gia 1 lần (19068)"
	default:
		return fmt.Sprintf("ret=%d", ret)
	}
}

func parsePharmSearchList(raw []byte) []struct {
	UID       int64
	Nick      string
	UnionName string
	ServerID  int64
} {
	var out []struct {
		UID       int64
		Nick      string
		UnionName string
		ServerID  int64
	}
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
			var uid, sv int64
			var nick, un string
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
					uid = int64(v)
					sub = sub[k:]
				} else if sn == 3 && styp == protowire.BytesType {
					ui, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					pid2, nk, uName, srv := parsePharmPlayerBaseData(ui)
					if nk != "" {
						nick = nk
					}
					if uName != "" {
						un = uName
					}
					if srv > 0 {
						sv = srv
					}
					if uid == 0 && pid2 > 0 {
						uid = pid2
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
			if uid > 0 {
				out = append(out, struct {
					UID       int64
					Nick      string
					UnionName string
					ServerID  int64
				}{UID: uid, Nick: nick, UnionName: un, ServerID: sv})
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

func buildPharmTargetTableViews(tbs []PharmacyOpenTable, nowSec int64) (views []PharmTargetTableView, openCnt, seatsLeft int) {
	for _, tb := range tbs {
		sl := tb.SeatsLeft(nowSec)
		if tb.OverTime > 0 && int64(tb.OverTime) <= nowSec {
			continue
		}
		_, qLabel := pharmDishInfo(tb.DishID)
		remStr := "Đang mở"
		if tb.OverTime > 0 {
			rem := int64(tb.OverTime) - nowSec
			if rem > 0 {
				remStr = fmt.Sprintf("%02d:%02d", rem/60, rem%60)
			}
		}
		views = append(views, PharmTargetTableView{
			TableID:      tb.TableID,
			DishID:       tb.DishID,
			QualityLabel: qLabel,
			JoinerCount:  tb.JoinerCount,
			MaxSeats:     tb.MaxSeats,
			SeatsLeft:    sl,
			RemainStr:    remStr,
		})
		openCnt++
		seatsLeft += sl
	}
	return views, openCnt, seatsLeft
}

// PharmacySearchTarget finds a Main account (even if logged in on phone) via:
//  1. 219040 (unionList + marryList — matches by UID or case-insensitive NickName)
//  2. 219039 (S_PHARMACY2_SEARCH_ONE with explicit serverId, trying scout's server and cluster servers)
//  3. Direct numeric UID fallback -> 219041 (S_PHARMACY2_USER_TABLE_INFO_REQ)
func (p *Player) PharmacySearchTarget(query string, serverID int64) (*PharmTargetInfo, string, int32) {
	aid, ok := p.activeIDForType(pharmacyActivityType)
	if !ok || aid <= 0 {
		return nil, "!!Đại Hội Luyện Đan (190) chưa mở", 0
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, "!!Vui lòng nhập UID hoặc tên Acc Chính cần tìm", 0
	}
	qLow := strings.ToLower(q)
	var targetUID int64
	var nick, unionName string
	var lastRet int32

	// Step 1: Try 219040 (marryList + unionList) — works for both Name & UID!
	if r40, err := p.phase2RoundTrip(PHARM2_SEARCH_LIST_CMD, SERVER_PHARM2_SEARCH_LIST, tylooReqActID(aid), 3*time.Second); err == nil {
		if ret40, _ := tylooExtractFieldBytes(r40, 1); ret40 == 0 {
			for _, item := range parsePharmSearchList(r40) {
				if strconv.FormatInt(item.UID, 10) == q || (item.Nick != "" && strings.Contains(strings.ToLower(item.Nick), qLow)) {
					targetUID = item.UID
					nick = item.Nick
					unionName = item.UnionName
					if serverID == 0 && item.ServerID > 0 {
						serverID = item.ServerID
					}
					break
				}
			}
		} else {
			lastRet = ret40
		}
	}

	// Step 2: Try 219039 (S_PHARMACY2_SEARCH_ONE) with explicit serverId (required by game server).
	if targetUID == 0 {
		var tryServers []int64
		if serverID > 0 {
			tryServers = append(tryServers, serverID)
		} else {
			if p.ServerID > 0 {
				tryServers = append(tryServers, int64(p.ServerID))
			}
			// Pull cluster server list from 219001 (type=2)
			if r1, err := p.phase2RoundTrip(PHARM_ENTER_STAGE_CMD, SERVER_PHARM_ENTER_STAGE, pharmReqActType(aid, 2), 3*time.Second); err == nil {
				for _, sv := range parsePharmEnterStageServers(r1) {
					dup := false
					for _, e := range tryServers {
						if e == sv {
							dup = true
							break
						}
					}
					if !dup {
						tryServers = append(tryServers, sv)
					}
				}
			}
		}
		for i, sv := range tryServers {
			if i >= 12 {
				break
			}
			raw, err := p.phase2RoundTrip(PHARM2_SEARCH_ONE_CMD, SERVER_PHARM2_SEARCH_ONE, pharmReqSearchOne(aid, q, sv), 3*time.Second)
			if err != nil {
				continue
			}
			ret, _ := tylooExtractFieldBytes(raw, 1)
			lastRet = ret
			if ret == 19045 || ret == 19049 {
				// This scout account itself lacks Round-2 qualification; let caller try another scout!
				break
			}
			if ret == 0 {
				u, nk, un, srv := parsePharmSearchOneResp(raw)
				if u > 0 {
					targetUID = u
					nick = nk
					unionName = un
					if srv > 0 {
						serverID = srv
					} else if serverID == 0 {
						serverID = sv
					}
					break
				}
			}
		}
	}

	// Step 3: Fallback — if user typed a numeric UID directly, query 219041 directly.
	if targetUID == 0 {
		if parsed, err := strconv.ParseInt(q, 10, 64); err == nil && parsed > 0 {
			targetUID = parsed
		}
	}
	if targetUID <= 0 {
		return nil, fmt.Sprintf("!!Không tìm thấy Acc Chính '%s' (%s)", q, pharmErrText(lastRet)), lastRet
	}

	var rank int32
	var integral int64
	var openCnt, seatsLeft int
	var tableViews []PharmTargetTableView
	var tblRet int32
	if r3, err := p.phase2RoundTrip(PHARM2_USER_TABLE_CMD, SERVER_PHARM2_USER_TABLE, pharmReqUserTable(aid, targetUID, 1, 20), 4*time.Second); err == nil {
		tblRet, _ = tylooExtractFieldBytes(r3, 1)
		if tblRet == 0 {
			ig, rk, tbs, _ := parsePharmUserTables(r3, nil)
			integral = ig
			rank = rk
			tableViews, openCnt, seatsLeft = buildPharmTargetTableViews(tbs, time.Now().Unix())
		}
	}
	info := &PharmTargetInfo{
		UID:        targetUID,
		NickName:   nick,
		UnionName:  unionName,
		ServerID:   serverID,
		Query:      q,
		Rank:       rank,
		Integral:   integral,
		OpenTables: openCnt,
		SeatsLeft:  seatsLeft,
		Tables:     tableViews,
		UpdatedAt:  time.Now().In(ictZone).Format("15:04:05"),
	}
	lbl := fmt.Sprintf("UID %d", targetUID)
	if nick != "" {
		lbl = fmt.Sprintf("%s (UID %d)", nick, targetUID)
	}
	if unionName != "" {
		lbl += " · Bang " + unionName
	}
	if tblRet != 0 {
		return info, fmt.Sprintf("Đã ghi nhận Acc Chính %s (cảnh báo khi đọc bàn: %s)", lbl, pharmErrText(tblRet)), tblRet
	}
	return info, fmt.Sprintf("Đã tìm thấy Acc Chính: %s · Hạng #%d · %dđ · %d bàn mở (%d slot trống)", lbl, rank, integral, openCnt, seatsLeft), 0
}

func pharmDecLocalBag(p *Player, spoonID int32) {
	st := p.pharmState()
	st.mu.Lock()
	if st.bag[spoonID] > 0 {
		st.bag[spoonID]--
	}
	st.snap.Spoon300 = st.bag[pharmItemSpoon300]
	st.snap.Spoon150 = st.bag[pharmItemSpoon150]
	st.snap.Spoon50 = st.bag[pharmItemSpoon50]
	st.mu.Unlock()
}

// startPharmacyDirectGift sends tickets from user-selected Clone accounts to a single
// target Main UID (which can be online on the user's phone).
// spoonChoice: "105352" | "105351" | "105350" | "all" (300 -> 150 -> 50).
// qtyPerClone: <=0 means drain all tickets of the chosen type on each selected clone.
func (t *TeleBot) startPharmacyDirectGift(chatID int64, leaderID string, accs []model.User, selectedIDs []string, targetUID int64, targetLabel, spoonChoice string, qtyPerClone int) string {
	if targetUID <= 0 {
		return "!!Chưa có UID Acc Chính — hãy tìm hoặc nhập UID Acc Chính trước"
	}
	if len(selectedIDs) == 0 {
		return "!!Chưa tick chọn acc Clone nào"
	}
	selSet := map[string]bool{}
	for _, id := range selectedIDs {
		selSet[id] = true
	}
	type cloneJob struct {
		accID string
		pl    *Player
		name  string
	}
	var jobs []cloneJob
	for _, a := range accs {
		if !selSet[a.ID] {
			continue
		}
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		if v, ok := t.session.Load(id); ok {
			if pl, ok := v.(*Player); ok && pl.Running {
				jobs = append(jobs, cloneJob{accID: a.ID, pl: pl, name: a.Username})
			}
		}
	}
	if len(jobs) == 0 {
		return "!!Các acc Clone đã chọn hiện không online"
	}

	var tiers []struct {
		id  int32
		pts int
	}
	switch spoonChoice {
	case "105352":
		tiers = append(tiers, struct{ id int32; pts int }{pharmItemSpoon300, 300})
	case "105351":
		tiers = append(tiers, struct{ id int32; pts int }{pharmItemSpoon150, 150})
	case "105350":
		tiers = append(tiers, struct{ id int32; pts int }{pharmItemSpoon50, 50})
	default:
		tiers = append(tiers,
			struct{ id int32; pts int }{pharmItemSpoon300, 300},
			struct{ id int32; pts int }{pharmItemSpoon150, 150},
			struct{ id int32; pts int }{pharmItemSpoon50, 50},
		)
	}

	// Build concrete send queue based on each clone's live bag counts and qtyPerClone cap.
	type giftStep struct {
		pl      *Player
		spoonID int32
		pts     int
	}
	var steps []giftStep
	for _, j := range jobs {
		snap := j.pl.PharmacySnapshotOf()
		leftCap := qtyPerClone // <=0 means unlimited
		for _, tr := range tiers {
			have := 0
			switch tr.id {
			case pharmItemSpoon300:
				have = snap.Spoon300
			case pharmItemSpoon150:
				have = snap.Spoon150
			case pharmItemSpoon50:
				have = snap.Spoon50
			}
			// If bag hasn't synced yet (have==0) and user explicitly requested a finite qtyPerClone > 0
			// on a single tier, still allow attempting up to qtyPerClone (server stops if out of tickets).
			sendN := have
			if sendN == 0 && qtyPerClone > 0 && len(tiers) == 1 {
				sendN = qtyPerClone
			}
			if qtyPerClone > 0 {
				if sendN > leftCap {
					sendN = leftCap
				}
				leftCap -= sendN
			}
			for k := 0; k < sendN; k++ {
				steps = append(steps, giftStep{pl: j.pl, spoonID: tr.id, pts: tr.pts})
			}
			if qtyPerClone > 0 && leftCap <= 0 {
				break
			}
		}
	}
	if len(steps) == 0 {
		return "!!Các acc Clone đã chọn hiện không còn vé loại này (hãy bấm 🔄 Đồng bộ hoặc 🎁 Nhận Quà FREE trước)"
	}

	pharmRunner.mu.Lock()
	if pharmRunner.running {
		pharmRunner.mu.Unlock()
		return "!!Đang có tiến trình tặng vé chạy, hãy bấm ⏹ Dừng trước"
	}
	ctx, cancel := context.WithCancel(context.Background())
	pharmRunner.running = true
	pharmRunner.cancel = cancel
	pharmRunner.sent = 0
	pharmRunner.total = len(steps)
	pharmRunner.ptsSent = 0
	pharmRunner.status = fmt.Sprintf("Đang tặng 0/%d vé cho %s…", len(steps), targetLabel)
	pharmRunner.mu.Unlock()

	go func() {
		defer func() {
			pharmRunner.mu.Lock()
			pharmRunner.running = false
			pharmRunner.cancel = nil
			pharmRunner.mu.Unlock()
		}()

		var cachedTables []PharmacyOpenTable
		var cachedForbid map[int32]bool
		var lastFetch time.Time

		// Build scout list (prefer Round-2 qualified online accounts first) so 219041
		// table refresh never fails just because one clone lacks Round-2 qualification.
		var scouts []*Player
		var fallbackScouts []*Player
		for _, a := range accs {
			id, err := strconv.ParseInt(a.ID, 10, 64)
			if err != nil {
				continue
			}
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					if pl.PharmacySnapshotOf().JoinedRound2 {
						scouts = append(scouts, pl)
					} else {
						fallbackScouts = append(fallbackScouts, pl)
					}
				}
			}
		}
		scouts = append(scouts, fallbackScouts...)

		refreshTables := func(preferred *Player) bool {
			tryList := make([]*Player, 0, len(scouts)+1)
			if preferred != nil && preferred.Running && preferred.PharmacySnapshotOf().JoinedRound2 {
				tryList = append(tryList, preferred)
			}
			tryList = append(tryList, scouts...)
			seen := map[*Player]bool{}
			for _, sc := range tryList {
				if sc == nil || !sc.Running || seen[sc] {
					continue
				}
				seen[sc] = true
				aid := sc.PharmacySnapshotOf().ActivityID
				if aid == 0 {
					aid, _ = sc.activeIDForType(pharmacyActivityType)
				}
				if aid == 0 {
					continue
				}
				raw, err := sc.phase2RoundTrip(PHARM2_USER_TABLE_CMD, SERVER_PHARM2_USER_TABLE, pharmReqUserTable(aid, targetUID, 1, 20), 4*time.Second)
				if err != nil {
					continue
				}
				ret, _ := tylooExtractFieldBytes(raw, 1)
				if ret == 19045 || ret == 19049 {
					continue
				}
				if ret != 0 {
					continue
				}
				now := time.Now()
				ig, rk, tbs, fb := parsePharmUserTables(raw, nil)
				cachedTables = tbs
				cachedForbid = fb
				lastFetch = now
				// Update target card cache live
				if prev := pharmGetTarget(leaderID); prev != nil && prev.UID == targetUID {
					views, oc, sl := buildPharmTargetTableViews(tbs, now.Unix())
					prev.Integral = ig
					prev.Rank = rk
					prev.OpenTables = oc
					prev.SeatsLeft = sl
					prev.Tables = views
					prev.UpdatedAt = now.In(ictZone).Format("15:04:05")
					pharmSetTarget(leaderID, prev)
				}
				return true
			}
			return false
		}

		// pickTable chooses an open table on targetUID that has >=1 seat left AND
		// has NOT already been evaluated by cloneUID (game forbids evaluating the same table twice: ret=19037).
		pickTable := func(clone *Player, spoonID int32) (int32, string) {
			now := time.Now()
			if len(cachedTables) == 0 || now.Sub(lastFetch) > 10*time.Second {
				if !refreshTables(clone) {
					return 0, "Không đọc được DS bàn Acc Chính (kiểm tra tư cách V2)"
				}
			}
			if cachedForbid[spoonID] {
				return 0, pharmErrText(19048)
			}
			nowSec := now.Unix()
			cloneUID := int64(clone.UID)
			anyOpen := false
			anySeats := false
			for i := range cachedTables {
				if cachedTables[i].OverTime > 0 && int64(cachedTables[i].OverTime) <= nowSec {
					continue
				}
				anyOpen = true
				if cachedTables[i].SeatsLeft(nowSec) <= 0 {
					continue
				}
				anySeats = true
				if cachedTables[i].HasJoined(cloneUID) {
					continue
				}
				return cachedTables[i].TableID, ""
			}
			if !anyOpen {
				return 0, "Acc Chính chưa mở bàn nào"
			}
			if !anySeats {
				return 0, "Tất cả bàn đã đầy (0 slot)"
			}
			return 0, "Acc clone đã tặng hết các bàn đang mở (mỗi bàn tối đa 1 vé/acc)"
		}

		markTableJoined := func(tableID int32, cloneUID int64, incSeat bool) {
			for i := range cachedTables {
				if cachedTables[i].TableID == tableID {
					if cachedTables[i].JoinerUIDs == nil {
						cachedTables[i].JoinerUIDs = map[int64]bool{}
					}
					if !cachedTables[i].JoinerUIDs[cloneUID] {
						cachedTables[i].JoinerUIDs[cloneUID] = true
						if incSeat {
							cachedTables[i].JoinerCount++
						}
					}
					break
				}
			}
		}

		markTableFull := func(tableID int32) {
			for i := range cachedTables {
				if cachedTables[i].TableID == tableID {
					cachedTables[i].JoinerCount = cachedTables[i].MaxSeats
					break
				}
			}
		}

		var tableMu sync.Mutex
		var resMu sync.Mutex
		sent, skipped, pts := 0, 0, 0
		errReasons := map[string]int{}
		addReason := func(r string) {
			if r == "" {
				r = "lỗi không xác định"
			}
			resMu.Lock()
			errReasons[r]++
			resMu.Unlock()
		}

		// Group steps by clone so each clone gifts sequentially on its own connection
		// while up to 32 clones run in parallel (15-20x faster for last-second V2 races!).
		type cloneStepList struct {
			pl    *Player
			steps []giftStep
		}
		cloneIdx := map[*Player]int{}
		var groups []cloneStepList
		for _, stp := range steps {
			if idx, ok := cloneIdx[stp.pl]; ok {
				groups[idx].steps = append(groups[idx].steps, stp)
			} else {
				cloneIdx[stp.pl] = len(groups)
				groups = append(groups, cloneStepList{pl: stp.pl, steps: []giftStep{stp}})
			}
		}

		sem := make(chan struct{}, 32)
		var wg sync.WaitGroup
		for _, grp := range groups {
			if ctx.Err() != nil {
				break
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(list []giftStep) {
				defer wg.Done()
				defer func() { <-sem }()
				for _, stp := range list {
					if ctx.Err() != nil {
						break
					}
					if stp.pl == nil || !stp.pl.Running {
						resMu.Lock()
						skipped++
						resMu.Unlock()
						addReason("acc offline")
						continue
					}
					aid := stp.pl.PharmacySnapshotOf().ActivityID
					if aid == 0 {
						aid, _ = stp.pl.activeIDForType(pharmacyActivityType)
					}
					if aid == 0 {
						resMu.Lock()
						skipped++
						resMu.Unlock()
						addReason("chưa mở sự kiện 190")
						continue
					}
					cloneUID := int64(stp.pl.UID)
					stepOK := false
					var lastReason string
					for attempt := 0; attempt < 3; attempt++ {
						tableMu.Lock()
						tableID, reason := pickTable(stp.pl, stp.spoonID)
						tableMu.Unlock()
						if tableID <= 0 {
							lastReason = reason
							break
						}
						req := pharmReqJoinTable(aid, targetUID, tableID, stp.spoonID, 0, false)
						raw, err := stp.pl.phase2RoundTrip(PHARM2_JOIN_TABLE_CMD, SERVER_PHARM2_JOIN_TABLE, req, 3*time.Second)
						if err != nil {
							lastReason = "timeout/mất kết nối"
							break
						}
						ret, _ := tylooExtractFieldBytes(raw, 1)
						if ret == 0 {
							resMu.Lock()
							sent++
							pts += stp.pts
							resMu.Unlock()
							pharmDecLocalBag(stp.pl, stp.spoonID)
							tableMu.Lock()
							markTableJoined(tableID, cloneUID, true)
							tableMu.Unlock()
							stepOK = true
							break
						}
						lastReason = pharmErrText(ret)
						log.Printf("[pharmacy] gift failed acc=%s uid=%d target=%d table=%d spoon=%d ret=%d (%s)",
							stp.pl.Username, cloneUID, targetUID, tableID, stp.spoonID, ret, lastReason)
						if ret == 19037 || ret == 19068 {
							tableMu.Lock()
							markTableJoined(tableID, cloneUID, false)
							tableMu.Unlock()
							continue // try next open table on targetUID!
						}
						if ret == 19040 || ret == 19041 || ret == 19062 {
							tableMu.Lock()
							markTableFull(tableID)
							tableMu.Unlock()
							continue // try next open table!
						}
						if ret == 19048 {
							tableMu.Lock()
							if cachedForbid == nil {
								cachedForbid = map[int32]bool{}
							}
							cachedForbid[stp.spoonID] = true
							tableMu.Unlock()
						}
						break
					}
					if !stepOK {
						resMu.Lock()
						skipped++
						resMu.Unlock()
						addReason(lastReason)
					}
					resMu.Lock()
					sCur, pCur, skCur := sent, pts, skipped
					resMu.Unlock()
					pharmRunner.mu.Lock()
					pharmRunner.sent = sCur
					pharmRunner.ptsSent = pCur
					pharmRunner.status = fmt.Sprintf("Đang tặng song song %d/%d vé (+%dđ, bỏ qua %d) cho %s…", sCur, len(steps), pCur, skCur, targetLabel)
					pharmRunner.mu.Unlock()

					select {
					case <-ctx.Done():
					case <-time.After(80 * time.Millisecond):
					}
				}
			}(grp.steps)
		}
		wg.Wait()

		reasonSummary := ""
		if len(errReasons) > 0 {
			parts := make([]string, 0, len(errReasons))
			for k, v := range errReasons {
				parts = append(parts, fmt.Sprintf("%s ×%d", k, v))
			}
			sort.Strings(parts)
			reasonSummary = " [" + strings.Join(parts, "; ") + "]"
		}
		finalMsg := fmt.Sprintf("Đã tặng %d/%d vé (+%d điểm) cho %s (bỏ qua %d)%s", sent, len(steps), pts, targetLabel, skipped, reasonSummary)
		pharmRunner.mu.Lock()
		pharmRunner.status = finalMsg
		pharmRunner.mu.Unlock()
		t.pushNotify(chatID, "🧪 Đại Hội Luyện Đan: "+finalMsg)
	}()

	return fmt.Sprintf("Đang tặng %d vé từ %d acc Clone cho %s…", len(steps), len(jobs), targetLabel)
}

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
					jb, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					tb.JoinerCount++
					// Pharmacy2TableJoinerTempMsg: f1=serverId, f2=userId
					for len(jb) > 0 {
						jn, jtyp, jnn := protowire.ConsumeTag(jb)
						if jnn < 0 {
							break
						}
						jb = jb[jnn:]
						if jn == 2 && jtyp == protowire.VarintType {
							uidV, jk := protowire.ConsumeVarint(jb)
							if jk < 0 {
								break
							}
							if uidV > 0 {
								if tb.JoinerUIDs == nil {
									tb.JoinerUIDs = map[int64]bool{}
								}
								tb.JoinerUIDs[int64(uidV)] = true
							}
							jb = jb[jk:]
						} else {
							jk := protowire.ConsumeFieldValue(jn, jtyp, jb)
							if jk < 0 {
								break
							}
							jb = jb[jk:]
						}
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
			if tb.TableID > 0 {
				if seatByDish != nil && seatByDish[tb.DishID] > 0 {
					tb.MaxSeats = seatByDish[tb.DishID]
				} else {
					tb.MaxSeats, _ = pharmDishInfo(tb.DishID)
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
		time.Sleep(60 * time.Millisecond)
	}
	st := p.phase2Ensure()
	st.mu.Lock()
	c := st.cfgByTy[pharmacyActivityType]
	st.mu.Unlock()
	if c == nil || time.Since(c.updatedAt) > 30*time.Minute {
		p.activityPull(aid)
		time.Sleep(400 * time.Millisecond)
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
				time.Sleep(100 * time.Millisecond)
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
			case <-time.After(100 * time.Millisecond):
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
	hiddenN := 0
	var tot300, tot150, tot50, totPts int
	for _, a := range accs {
		var pl *Player
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					pl = p
				}
			}
		}
		if pl == nil {
			hiddenN++
			continue
		}
		onN++
		snap := pl.PharmacySnapshotOf()
		aid := snap.ActivityID
		if aid == 0 {
			aid, _ = pl.activeIDForType(pharmacyActivityType)
		}
		// Only display accounts that are online AND qualified:
		// must have event 190 active, and if already synced, must have JoinedRound2 == true.
		if aid <= 0 || (snap.Synced && !snap.JoinedRound2) {
			hiddenN++
			continue
		}
		tot300 += snap.Spoon300
		tot150 += snap.Spoon150
		tot50 += snap.Spoon50
		totPts += snap.TotalTicketPoints()
		role := cfg.Roles[a.ID]
		if role.Weight < 1 {
			role.Weight = 1
		}
		rows = append(rows, row{U: a, Online: true, Role: role, Snap: snap})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Snap.JoinedRound2 != rows[j].Snap.JoinedRound2 {
			return rows[i].Snap.JoinedRound2
		}
		return rows[i].Snap.TotalTicketPoints() > rows[j].Snap.TotalTicketPoints()
	})
	target := pharmGetTarget(leaderID)
	running, runStatus, sent, total, pts := pharmRunnerStatus()
	v3Cookers, v3Updated := pharm3GetCookers(leaderID)
	v3Running, v3Status := pharm3RunnerStatus()
	v3MultiText, v3MultiRows, v3MultiUpdated := pharm3GetMulti(leaderID)
	wCfg := t.loadPharm3WatchCfg(leaderID)
	if v3MultiText == "" && strings.TrimSpace(wCfg.RawUIDs) != "" {
		v3MultiText = strings.TrimSpace(wCfg.RawUIDs)
	}
	v3WatchOn, v3WatchStatus := pharm3WatchStatus(leaderID)
	if wCfg.Enabled && !v3WatchOn && strings.TrimSpace(wCfg.RawUIDs) != "" {
		_ = t.startPharmacy3AutoWatch(chatID, leaderID, wCfg.RawUIDs)
		v3WatchOn, v3WatchStatus = pharm3WatchStatus(leaderID)
	}

	t.webRender(w, r, "ev_luyendan", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Cfg": cfg, "Rows": rows,
		"OnlineN": onN, "ShownN": len(rows), "HiddenN": hiddenN, "TotalN": len(accs), "Target": target,
		"Tot300": tot300, "Tot150": tot150, "Tot50": tot50, "TotPts": totPts,
		"Running": running, "RunStatus": runStatus, "Sent": sent, "Total": total, "PtsSent": pts,
		"V3Cookers": v3Cookers, "V3Updated": v3Updated, "V3Running": v3Running, "V3Status": v3Status,
		"V3MultiText": v3MultiText, "V3MultiRows": v3MultiRows, "V3MultiUpdated": v3MultiUpdated,
		"V3WatchOn": v3WatchOn, "V3WatchStatus": v3WatchStatus,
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
		return forAll("đồng bộ Vé + Cụm Vòng 2", func(p *Player) string { return p.PharmacySync() })
	case "welfare_free_all":
		return forAll("nhận Quà FREE 0 Ngọc (Bái lạy + 3 gói 0đ + Mốc nạp + NV)", func(p *Player) string { return p.PharmacySafeWelfare() })
	case "search_target":
		q := strings.TrimSpace(r.FormValue("search_query"))
		sv, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("search_server")), 10, 64)
		// Collect all online accounts; prioritize accounts already known to have Round-2
		// qualification (JoinedRound2 == true) and matching serverID.
		var scouts []*Player
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				scouts = append(scouts, pl)
			}
		}
		if len(scouts) == 0 {
			return "!!Cần ít nhất 1 acc đang online để tìm Acc Chính"
		}
		sort.SliceStable(scouts, func(i, j int) bool {
			si, sj := scouts[i].PharmacySnapshotOf(), scouts[j].PharmacySnapshotOf()
			// 1. Already synced & qualified for Round 2 comes first!
			if si.JoinedRound2 != sj.JoinedRound2 {
				return si.JoinedRound2
			}
			// 2. Unsynced accounts before accounts already known NOT qualified
			unsyncI, unsyncJ := !si.Synced, !sj.Synced
			if unsyncI != unsyncJ {
				return unsyncI
			}
			// 3. Matching requested serverID
			mi := sv > 0 && int64(scouts[i].ServerID) == sv
			mj := sv > 0 && int64(scouts[j].ServerID) == sv
			if mi != mj {
				return mi
			}
			return false
		})
		var lastMsg string
		qualifiedTried := 0
		unqualifiedCount := 0
		for _, sc := range scouts {
			snap := sc.PharmacySnapshotOf()
			if snap.Synced && !snap.JoinedRound2 {
				unqualifiedCount++
				continue
			}
			info, msg, ret := sc.PharmacySearchTarget(q, sv)
			lastMsg = msg
			if ret == 19045 || ret == 19049 {
				// Mark this scout as not qualified for Round 2 so future searches skip it instantly
				st := sc.pharmState()
				st.mu.Lock()
				st.snap.Synced = true
				st.snap.JoinedRound2 = false
				st.mu.Unlock()
				unqualifiedCount++
				continue
			}
			qualifiedTried++
			if info != nil && ret == 0 {
				pharmSetTarget(leaderID, info)
				return msg
			}
			// Stop after trying up to 3 qualified scouts on different clusters
			if qualifiedTried >= 3 {
				break
			}
		}
		if qualifiedTried == 0 {
			return fmt.Sprintf("!!Không tìm được: cả %d acc online trong bot đều chưa có tư cách Vòng 2 (ret=19045 — chỉ acc lọt Top 500 Vòng 1 mới vào được Vòng 2 để tìm bàn & tặng vé!)", unqualifiedCount)
		}
		return lastMsg
	case "gift_selected":
		_ = r.ParseForm()
		targetUID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_uid")), 10, 64)
		targetLabel := strings.TrimSpace(r.FormValue("target_label"))
		if targetUID == 0 {
			if prev := pharmGetTarget(leaderID); prev != nil {
				targetUID = prev.UID
				if prev.NickName != "" {
					targetLabel = fmt.Sprintf("%s (UID %d)", prev.NickName, prev.UID)
				}
			}
		}
		if targetLabel == "" && targetUID > 0 {
			targetLabel = fmt.Sprintf("UID %d", targetUID)
		}
		spoonChoice := strings.TrimSpace(r.FormValue("spoon_id"))
		qty, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("qty_per_clone")))
		selectedIDs := r.Form["clone_ids"]
		return t.startPharmacyDirectGift(chatID, leaderID, accs, selectedIDs, targetUID, targetLabel, spoonChoice, qty)
	case "stop_drain":
		pharmRunner.mu.Lock()
		if pharmRunner.cancel != nil {
			pharmRunner.cancel()
		}
		pharmRunner.mu.Unlock()
		return "Đã gửi lệnh dừng tặng vé Đại Hội Luyện Đan"
	case "v3_list_cookers":
		return t.pharmacy3RefreshCookers(leaderID, accs)
	case "v3_taste_all":
		return t.startPharmacy3QuickTaste(chatID, leaderID, accs, 0, "Tất cả bàn Vòng 3 đang mở")
	case "v3_taste_target":
		tuid, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("v3_target_uid")), 10, 64)
		tlbl := strings.TrimSpace(r.FormValue("v3_target_label"))
		if tuid <= 0 {
			return "!!Vui lòng nhập UID Acc Chính Vòng 3 cần thẩm định"
		}
		if tlbl == "" {
			tlbl = fmt.Sprintf("UID %d", tuid)
		}
		return t.startPharmacy3QuickTaste(chatID, leaderID, accs, tuid, tlbl)
	case "v3_stop":
		pharm3Runner.mu.Lock()
		if pharm3Runner.cancel != nil {
			pharm3Runner.cancel()
		}
		pharm3Runner.mu.Unlock()
		return "Đã gửi lệnh dừng Thẩm định nhanh Vòng 3"
	case "v3_preview_multi":
		rawUIDs := r.FormValue("v3_multi_uids")
		msg := t.pharmacy3PreviewMulti(leaderID, accs, rawUIDs)
		// Auto-save UID list and immediately start/refresh background Auto-Watch when valid UIDs exist!
		if len(parsePharm3MultiUIDs(rawUIDs)) > 0 {
			wMsg := t.startPharmacy3AutoWatch(chatID, leaderID, rawUIDs)
			msg += " · " + wMsg
		}
		return msg
	case "v3_watch_start":
		rawUIDs := r.FormValue("v3_multi_uids")
		return t.startPharmacy3AutoWatch(chatID, leaderID, rawUIDs)
	case "v3_watch_stop":
		return t.stopPharmacy3AutoWatch(leaderID)
	case "v3_taste_multi":
		rawUIDs := r.FormValue("v3_multi_uids")
		return t.startPharmacy3MultiTaste(chatID, leaderID, accs, rawUIDs, false)
	case "v3_race_multi":
		rawUIDs := r.FormValue("v3_multi_uids")
		return t.startPharmacy3MultiTaste(chatID, leaderID, accs, rawUIDs, true)
	case "v3_race_target":
		tuid, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("v3_target_uid")), 10, 64)
		tlbl := strings.TrimSpace(r.FormValue("v3_target_label"))
		if tuid <= 0 {
			return "!!Vui lòng chọn UID cần đua xả Vòng 3"
		}
		if tlbl == "" {
			tlbl = fmt.Sprintf("UID %d", tuid)
		}
		return t.startPharmacy3QuickTasteMode(chatID, leaderID, accs, tuid, tlbl, true)
	}
	_ = d
	return "!!thao tác không hợp lệ"
}

// ─── Vòng 3: Lễ Hội Đan Đạo (Thẩm Định Nhanh — 0 Đạo Cụ) ────────────────────

type Pharm3Cooker struct {
	Rank         int32
	UserID       int64
	NickName     string
	UnionName    string
	ServerID     int64
	OpenItemID   int32
	BanquetID    int32
	OpenTime     int32
	CanEat       bool
	UserNum      int32
	BanquetCount int32
}

type Pharm3Banquet struct {
	BanquetID  int32
	OpenItemID int32
	OpenTime   int32
	UserCount  int32
	Integral   int64
	SelfJoin   bool
}

var pharm3CookerCache = struct {
	mu        sync.Mutex
	byLead    map[string][]Pharm3Cooker
	updatedAt map[string]string
}{
	byLead:    map[string][]Pharm3Cooker{},
	updatedAt: map[string]string{},
}

func pharm3GetCookers(leaderID string) ([]Pharm3Cooker, string) {
	pharm3CookerCache.mu.Lock()
	defer pharm3CookerCache.mu.Unlock()
	list := append([]Pharm3Cooker(nil), pharm3CookerCache.byLead[leaderID]...)
	return list, pharm3CookerCache.updatedAt[leaderID]
}

func pharm3SetCookers(leaderID string, list []Pharm3Cooker) {
	pharm3CookerCache.mu.Lock()
	pharm3CookerCache.byLead[leaderID] = append([]Pharm3Cooker(nil), list...)
	pharm3CookerCache.updatedAt[leaderID] = time.Now().In(ictZone).Format("15:04:05")
	pharm3CookerCache.mu.Unlock()
}

var pharm3Runner = struct {
	mu      sync.Mutex
	running bool
	status  string
	cancel  context.CancelFunc
}{}

func pharm3RunnerStatus() (bool, string) {
	pharm3Runner.mu.Lock()
	defer pharm3Runner.mu.Unlock()
	return pharm3Runner.running, pharm3Runner.status
}

func pharm3ReqCookerList(aid int32, selfUID int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(selfUID))
	return b
}

func pharm3ReqUserBanquet(aid int32, userID int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(userID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, 0) // isSync=false
	return b
}

func pharm3ReqJoinBanquet(aid int32, userID int64, banquetID int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(userID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(banquetID))
	return b
}

func pharm3ReqEatCond(aid int32, targetPlayerID int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(targetPlayerID))
	return b
}

func pharm3ReqEatReward(aid int32, targetPlayerID int64, condID int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(targetPlayerID))
	if condID > 0 {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(condID))
	}
	return b
}

// parsePharm3Cookers decodes Pharmacy3CookerRespMsg (219050 -> 4a6a).
func parsePharm3Cookers(raw []byte) (int32, []Pharm3Cooker) {
	var ret int32
	var out []Pharm3Cooker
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
			var c Pharm3Cooker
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
						c.Rank = int32(v)
					case 2:
						c.UserID = int64(v)
					case 3:
						c.OpenItemID = int32(v)
					case 4:
						c.BanquetID = int32(v)
					case 5:
						c.OpenTime = int32(v)
					case 6:
						c.CanEat = v != 0
					case 7:
						c.UserNum = int32(v)
					case 8:
						c.BanquetCount = int32(v)
					}
					sub = sub[k:]
				} else if sn == 9 && styp == protowire.BytesType {
					ui, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					pid2, nk, un, sv := parsePharmPlayerBaseData(ui)
					if c.UserID == 0 && pid2 > 0 {
						c.UserID = pid2
					}
					c.NickName = nk
					c.UnionName = un
					c.ServerID = sv
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if c.UserID > 0 {
				out = append(out, c)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CanEat != out[j].CanEat {
			return out[i].CanEat
		}
		return out[i].Rank < out[j].Rank
	})
	return ret, out
}

// parsePharm3UserBanquets decodes Pharmacy3GetUserBanquetRespMsg (219055 -> 4a6f).
func parsePharm3UserBanquets(raw []byte) (int32, []Pharm3Banquet) {
	var ret int32
	var out []Pharm3Banquet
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
			var bq Pharm3Banquet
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
						bq.BanquetID = int32(v)
					case 2:
						bq.OpenItemID = int32(v)
					case 3:
						bq.OpenTime = int32(v)
					case 4:
						bq.UserCount = int32(v)
					case 5:
						bq.Integral = int64(v)
					case 6:
						bq.SelfJoin = v != 0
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
			if bq.BanquetID > 0 {
				out = append(out, bq)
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

// parsePharm3EatConds decodes Pharmacy3GetEatConditionRespMsg (219061 -> 4a75).
func parsePharm3EatConds(raw []byte) (eatNum int32, unclaimed []int32) {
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
			eatNum = int32(v)
			b = b[m:]
		} else if num == 3 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var cid int32
			var got bool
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
						cid = int32(v)
					} else if sn == 2 {
						got = v != 0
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
			if cid > 0 && !got {
				unclaimed = append(unclaimed, cid)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return eatNum, unclaimed
}

// parsePharm3JoinBanquetResp decodes Pharmacy3JoinBanquetRespMsg (219052 -> 4a6c):
// f1=ret, f2=reward, f3=repeated Pharmacy3BanquetJoinSize (count of banquets evaluated).
// Note: when banquetId=0 ("Thẩm định nhanh") is sent to a cooker with no uneaten open
// banquets, the server still returns ret=0 with reward="" and joinSize=[] (0 eaten).
func parsePharm3JoinBanquetResp(raw []byte) (ret int32, joinedCount int, hasReward bool) {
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
			s, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			if len(s) > 0 {
				hasReward = true
			}
			b = b[m:]
		} else if num == 3 && typ == protowire.BytesType {
			_, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			joinedCount++
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return ret, joinedCount, hasReward
}

// pharm3IsTerminalJoinErr reports whether a 219052 ret code is a definitive
// non-retryable game-logic rejection (as opposed to a short server-side cooldown/rate-limit).
func pharm3IsTerminalJoinErr(ret int32) bool {
	switch ret {
	case 19053, 19062, 19063, 19064, 19065, 19067, 19068, 19070, 19071:
		return true
	}
	return false
}

// Pharmacy3QuickTaste performs Round 3 (Lễ Hội Đan Đạo) native one-key quick tasting
// (0 items / 0 Jade) using official game protocol:
//   - 219050 with userId=0 to list all Round 3 contenders in this bracket (if targetUID==0)
//   - 219052 with banquetId=0 (official "Thẩm định nhanh" one-key batch join for all open banquets of targetUID!)
//   - 219061 -> 219060 to claim any unlocked eat milestone rewards on targetUID.
// Pharmacy3TurboTasteOnly fires 219052 (banquetId=0) across targets with adaptive
// multi-target cooldown handling so multiple UIDs in the same server/bracket all succeed.
func (p *Player) Pharmacy3TurboTasteOnly(ctx context.Context, targets []int64) (eaten int, eatenByUID map[int64]int) {
	eaten, eatenByUID, _ = p.pharmacy3TurboTasteDetailed(ctx, targets)
	return eaten, eatenByUID
}

func (p *Player) pharmacy3TurboTasteDetailed(ctx context.Context, targets []int64) (eaten int, eatenByUID map[int64]int, errCounts map[int32]int) {
	aid, ok := p.activeIDForType(pharmacyActivityType)
	if !ok || aid <= 0 {
		return 0, nil, nil
	}
	if len(targets) == 0 {
		raw, err := p.phase2RoundTrip(PHARM3_COOKER_LIST_CMD, SERVER_PHARM3_COOKER_LIST, pharm3ReqCookerList(aid, 0), 2500*time.Millisecond)
		if err != nil {
			return 0, nil, nil
		}
		ret, cookers := parsePharm3Cookers(raw)
		if ret != 0 {
			return 0, nil, nil
		}
		for _, c := range cookers {
			if c.CanEat || c.BanquetID > 0 {
				targets = append(targets, c.UserID)
			}
		}
	}
	eatenByUID = map[int64]int{}
	errCounts = map[int32]int{}
	for idx, uid := range targets {
		if ctx.Err() != nil || !p.Running {
			break
		}
		// When evaluating multiple UIDs on the same account/bracket, space requests
		// slightly and auto-retry once if the server enforces a ~1s per-player cooldown.
		if idx > 0 {
			select {
			case <-ctx.Done():
				return eaten, eatenByUID, errCounts
			case <-time.After(150 * time.Millisecond):
			}
		}
		for attempt := 0; attempt < 2; attempt++ {
			if ctx.Err() != nil || !p.Running {
				break
			}
			rawJ, err := p.phase2RoundTrip(PHARM3_JOIN_BANQUET_CMD, SERVER_PHARM3_JOIN_BANQUET, pharm3ReqJoinBanquet(aid, uid, 0), 2500*time.Millisecond)
			if err != nil {
				errCounts[-1]++
				break
			}
			retJ, cnt, hasReward := parsePharm3JoinBanquetResp(rawJ)
			if retJ == 0 {
				if cnt == 0 && hasReward {
					cnt = 1
				}
				if cnt > 0 {
					eaten += cnt
					eatenByUID[uid] += cnt
				}
				break
			}
			if attempt == 0 && !pharm3IsTerminalJoinErr(retJ) && len(targets) > 1 {
				select {
				case <-ctx.Done():
					return eaten, eatenByUID, errCounts
				case <-time.After(950 * time.Millisecond):
				}
				continue
			}
			errCounts[retJ]++
			break
		}
	}
	return eaten, eatenByUID, errCounts
}

// Pharmacy3ClaimMilestones claims any unlocked 219061 -> 219060 eat milestone rewards
// AFTER tasting finishes so milestone round-trips never slow down the tasting burst.
func (p *Player) Pharmacy3ClaimMilestones(ctx context.Context, targets []int64) int {
	aid, ok := p.activeIDForType(pharmacyActivityType)
	if !ok || aid <= 0 {
		return 0
	}
	claimed := 0
	for _, uid := range targets {
		if ctx.Err() != nil || !p.Running {
			break
		}
		rawC, err := p.phase2RoundTrip(PHARM3_EAT_COND_CMD, SERVER_PHARM3_EAT_COND, pharm3ReqEatCond(aid, uid), 2500*time.Millisecond)
		if err != nil {
			continue
		}
		eatNum, unclaimed := parsePharm3EatConds(rawC)
		if eatNum <= 0 {
			continue
		}
		for _, cid := range unclaimed {
			if ctx.Err() != nil || !p.Running {
				break
			}
			if rawR, err := p.phase2RoundTrip(PHARM3_EAT_REWARD_CMD, SERVER_PHARM3_EAT_REWARD, pharm3ReqEatReward(aid, uid, cid), 2500*time.Millisecond); err == nil {
				if rRet, _ := tylooExtractFieldBytes(rawR, 1); rRet == 0 {
					claimed++
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	return claimed
}

// Pharmacy3QuickTaste runs Turbo Phase 1 (0ms 219052 burst) then Phase 2 (milestone claims).
func (p *Player) Pharmacy3QuickTaste(ctx context.Context, targetUID int64) (eaten, claimed int) {
	var targets []int64
	if targetUID > 0 {
		targets = []int64{targetUID}
	}
	eaten, byUID := p.Pharmacy3TurboTasteOnly(ctx, targets)
	var claimTargets []int64
	if targetUID > 0 {
		claimTargets = []int64{targetUID}
	} else {
		for uid := range byUID {
			claimTargets = append(claimTargets, uid)
		}
	}
	if len(claimTargets) > 0 && ctx.Err() == nil {
		claimed = p.Pharmacy3ClaimMilestones(ctx, claimTargets)
	}
	return eaten, claimed
}

func (t *TeleBot) pharmacy3RefreshCookers(leaderID string, accs []model.User) string {
	var scout *Player
	for _, a := range accs {
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		if v, ok := t.session.Load(id); ok {
			if pl, ok := v.(*Player); ok && pl.Running {
				if aid, ok2 := pl.activeIDForType(pharmacyActivityType); ok2 && aid > 0 {
					scout = pl
					break
				}
			}
		}
	}
	if scout == nil {
		return "!!Chưa có acc online nào mở Đại Hội Luyện Đan (190)"
	}
	aid, _ := scout.activeIDForType(pharmacyActivityType)
	// Official client passes userId=0 to fetch ALL Round 3 contenders in the bracket!
	raw, err := scout.phase2RoundTrip(PHARM3_COOKER_LIST_CMD, SERVER_PHARM3_COOKER_LIST, pharm3ReqCookerList(aid, 0), 5*time.Second)
	if err != nil {
		return "!!Lỗi tải danh sách Vòng 3: " + err.Error()
	}
	ret, list := parsePharm3Cookers(raw)
	if ret != 0 {
		return fmt.Sprintf("!!Không tải được Vòng 3 (%s)", pharmErrText(ret))
	}
	pharm3SetCookers(leaderID, list)
	canEatN := 0
	for _, c := range list {
		if c.CanEat {
			canEatN++
		}
	}
	return fmt.Sprintf("Đã tải %d chủ bàn Vòng 3 (%d người đang mở bàn có thể thẩm định)", len(list), canEatN)
}

func (t *TeleBot) startPharmacy3QuickTaste(chatID int64, leaderID string, accs []model.User, targetUID int64, targetLabel string) string {
	return t.startPharmacy3QuickTasteMode(chatID, leaderID, accs, targetUID, targetLabel, false)
}

func (t *TeleBot) startPharmacy3QuickTasteMode(chatID int64, leaderID string, accs []model.User, targetUID int64, targetLabel string, raceMode bool) string {
	var players []*Player
	for _, a := range accs {
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		if v, ok := t.session.Load(id); ok {
			if pl, ok := v.(*Player); ok && pl.Running {
				players = append(players, pl)
			}
		}
	}
	if len(players) == 0 {
		return "!!Chưa có tài khoản nào online để Thẩm định nhanh Vòng 3"
	}

	pharm3Runner.mu.Lock()
	if pharm3Runner.running {
		pharm3Runner.mu.Unlock()
		return "!!Đang chạy Thẩm định nhanh Vòng 3, hãy bấm ⏹ Dừng trước"
	}
	ctx, cancel := context.WithCancel(context.Background())
	pharm3Runner.running = true
	pharm3Runner.cancel = cancel
	modeLbl := "Thẩm định TURBO V3"
	if raceMode {
		modeLbl = "🔥 ĐUA XẢ LIÊN TỤC V3"
	}
	pharm3Runner.status = fmt.Sprintf("%s (%s) với %d acc song song…", modeLbl, targetLabel, len(players))
	pharm3Runner.mu.Unlock()

	go func() {
		defer func() {
			pharm3Runner.mu.Lock()
			pharm3Runner.running = false
			pharm3Runner.cancel = nil
			pharm3Runner.mu.Unlock()
		}()

		const maxConc = 64
		sem := make(chan struct{}, maxConc)
		var mu sync.Mutex
		totEaten, totClaimed := 0, 0
		var targets []int64
		if targetUID > 0 {
			targets = []int64{targetUID}
		}

		runWave := func() (waveEaten int) {
			var wg sync.WaitGroup
			for _, pl := range players {
				if ctx.Err() != nil {
					break
				}
				sem <- struct{}{}
				wg.Add(1)
				go func(p *Player) {
					defer wg.Done()
					defer func() { <-sem }()
					e, _ := p.Pharmacy3TurboTasteOnly(ctx, targets)
					if e > 0 {
						mu.Lock()
						waveEaten += e
						totEaten += e
						mu.Unlock()
					}
				}(pl)
			}
			wg.Wait()
			return waveEaten
		}

		waves := 0
		if raceMode {
			deadline := time.Now().Add(120 * time.Second)
			for ctx.Err() == nil && time.Now().Before(deadline) {
				waves++
				_ = runWave()
				mu.Lock()
				te := totEaten
				mu.Unlock()
				pharm3Runner.mu.Lock()
				pharm3Runner.status = fmt.Sprintf("🔥 ĐUA XẢ V3 (%s): đợt #%d · %d acc song song · tổng +%d lượt (bấm ⏹ Dừng khi xong)", targetLabel, waves, len(players), te)
				pharm3Runner.mu.Unlock()
				select {
				case <-ctx.Done():
				case <-time.After(350 * time.Millisecond):
				}
			}
		} else {
			waves = 1
			_ = runWave()
		}

		// Phase 2: Claim unlocked milestones in parallel after tasting burst
		if targetUID > 0 {
			claimCtx, claimCancel := context.WithTimeout(context.Background(), 8*time.Second)
			var wg sync.WaitGroup
			for _, pl := range players {
				sem <- struct{}{}
				wg.Add(1)
				go func(p *Player) {
					defer wg.Done()
					defer func() { <-sem }()
					c := p.Pharmacy3ClaimMilestones(claimCtx, targets)
					if c > 0 {
						mu.Lock()
						totClaimed += c
						mu.Unlock()
					}
				}(pl)
			}
			wg.Wait()
			claimCancel()
		}

		finalMsg := fmt.Sprintf("Xong %s (%s): %d acc · %d đợt · tổng +%d lượt thẩm định · %d quà mốc", modeLbl, targetLabel, len(players), waves, totEaten, totClaimed)
		pharm3Runner.mu.Lock()
		pharm3Runner.status = finalMsg
		pharm3Runner.mu.Unlock()
		t.pushNotify(chatID, "🔥 Lễ Hội Đan Đạo (V3): "+finalMsg)
	}()

	return fmt.Sprintf("Đang chạy %s (%s) với %d acc song song…", modeLbl, targetLabel, len(players))
}

// ─── Vòng 3 Multi-UID Auto-Bracket Matching ─────────────────────────────────

type Pharm3MultiTargetRow struct {
	UID          int64
	NickName     string
	UnionName    string
	ServerID     int64
	Rank         int32
	CanEat       bool
	UserNum      int32
	BanquetCount int32
	MatchedAccs  int // number of online accounts in the SAME Round-3 bracket
	Found        bool
}

var pharm3MultiCache = struct {
	mu        sync.Mutex
	textByL   map[string]string
	rowsByL   map[string][]Pharm3MultiTargetRow
	updatedBy map[string]string
}{
	textByL:   map[string]string{},
	rowsByL:   map[string][]Pharm3MultiTargetRow{},
	updatedBy: map[string]string{},
}

func pharm3GetMulti(leaderID string) (string, []Pharm3MultiTargetRow, string) {
	pharm3MultiCache.mu.Lock()
	defer pharm3MultiCache.mu.Unlock()
	return pharm3MultiCache.textByL[leaderID], append([]Pharm3MultiTargetRow(nil), pharm3MultiCache.rowsByL[leaderID]...), pharm3MultiCache.updatedBy[leaderID]
}

func pharm3SetMulti(leaderID, rawText string, rows []Pharm3MultiTargetRow) {
	pharm3MultiCache.mu.Lock()
	pharm3MultiCache.textByL[leaderID] = rawText
	pharm3MultiCache.rowsByL[leaderID] = append([]Pharm3MultiTargetRow(nil), rows...)
	pharm3MultiCache.updatedBy[leaderID] = time.Now().In(ictZone).Format("15:04:05")
	pharm3MultiCache.mu.Unlock()
}

// parsePharm3MultiUIDs extracts unique positive 64-bit UIDs from newline/comma/space-separated text.
func parsePharm3MultiUIDs(raw string) []int64 {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == ' ' || r == '\t' || r == '|'
	})
	var out []int64
	seen := map[int64]bool{}
	for _, f := range fields {
		s := strings.TrimSpace(f)
		if s == "" {
			continue
		}
		if v, err := strconv.ParseInt(s, 10, 64); err == nil && v > 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

var pharm3BracketCache = struct {
	mu      sync.Mutex
	cookers map[int][]Pharm3Cooker
	at      time.Time
}{}

// pharmacy3BuildBracketMap queries 219050 ONCE per unique online ServerID to discover
// which online accounts share the exact same Round 3 bracket (cùng bảng) as each target UID.
// If allowCache is true and a fresh cache (<3m) exists, it returns in 0ms for instant racing!
func (t *TeleBot) pharmacy3BuildBracketMap(accs []model.User) (cookersByServer map[int][]Pharm3Cooker, playersByServer map[int][]*Player) {
	return t.pharmacy3BuildBracketMapOpt(accs, false)
}

func (t *TeleBot) pharmacy3BuildBracketMapOpt(accs []model.User, allowCache bool) (cookersByServer map[int][]Pharm3Cooker, playersByServer map[int][]*Player) {
	cookersByServer = map[int][]Pharm3Cooker{}
	playersByServer = map[int][]*Player{}
	for _, a := range accs {
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		if v, ok := t.session.Load(id); ok {
			if pl, ok := v.(*Player); ok && pl.Running {
				if aid, ok2 := pl.activeIDForType(pharmacyActivityType); ok2 && aid > 0 {
					playersByServer[pl.ServerID] = append(playersByServer[pl.ServerID], pl)
				}
			}
		}
	}
	if allowCache {
		pharm3BracketCache.mu.Lock()
		if time.Since(pharm3BracketCache.at) < 3*time.Minute && len(pharm3BracketCache.cookers) > 0 {
			allCovered := true
			for sv := range playersByServer {
				if _, ok := pharm3BracketCache.cookers[sv]; !ok {
					allCovered = false
					break
				}
			}
			if allCovered {
				for sv, list := range pharm3BracketCache.cookers {
					cookersByServer[sv] = append([]Pharm3Cooker(nil), list...)
				}
				pharm3BracketCache.mu.Unlock()
				return cookersByServer, playersByServer
			}
		}
		pharm3BracketCache.mu.Unlock()
	}
	// Probe up to 3 scouts per unique ServerID concurrently so a single ineligible
	// or slow clone never drops an entire server from the bracket map.
	var wg sync.WaitGroup
	var mu sync.Mutex
	for sv, list := range playersByServer {
		if len(list) == 0 {
			continue
		}
		wg.Add(1)
		go func(serverID int, scouts []*Player) {
			defer wg.Done()
			maxTry := len(scouts)
			if maxTry > 3 {
				maxTry = 3
			}
			for i := 0; i < maxTry; i++ {
				scout := scouts[i]
				aid, _ := scout.activeIDForType(pharmacyActivityType)
				if aid <= 0 {
					continue
				}
				raw, err := scout.phase2RoundTrip(PHARM3_COOKER_LIST_CMD, SERVER_PHARM3_COOKER_LIST, pharm3ReqCookerList(aid, 0), 3500*time.Millisecond)
				if err != nil {
					continue
				}
				ret, cookers := parsePharm3Cookers(raw)
				if ret == 0 && len(cookers) > 0 {
					mu.Lock()
					cookersByServer[serverID] = cookers
					mu.Unlock()
					return
				}
			}
		}(sv, list)
	}
	wg.Wait()
	if len(cookersByServer) > 0 {
		pharm3BracketCache.mu.Lock()
		pharm3BracketCache.cookers = map[int][]Pharm3Cooker{}
		for sv, list := range cookersByServer {
			pharm3BracketCache.cookers[sv] = append([]Pharm3Cooker(nil), list...)
		}
		pharm3BracketCache.at = time.Now()
		pharm3BracketCache.mu.Unlock()
	}
	return cookersByServer, playersByServer
}

func matchPharm3TargetsToBrackets(uids []int64, cookersByServer map[int][]Pharm3Cooker, playersByServer map[int][]*Player) (rows []Pharm3MultiTargetRow, playersByTarget map[int64][]*Player) {
	playersByTarget = map[int64][]*Player{}
	// Index cooker info per server: sv -> uid -> Pharm3Cooker
	idxBySv := map[int]map[int64]Pharm3Cooker{}
	for sv, list := range cookersByServer {
		m := map[int64]Pharm3Cooker{}
		for _, c := range list {
			m[c.UserID] = c
		}
		idxBySv[sv] = m
	}
	for _, uid := range uids {
		row := Pharm3MultiTargetRow{UID: uid}
		var matched []*Player
		seenPl := map[*Player]bool{}
		for sv, cmap := range idxBySv {
			if c, ok := cmap[uid]; ok {
				if !row.Found {
					row.Found = true
					row.NickName = c.NickName
					row.UnionName = c.UnionName
					row.ServerID = c.ServerID
					row.Rank = c.Rank
					row.CanEat = c.CanEat
					row.UserNum = c.UserNum
					row.BanquetCount = c.BanquetCount
				} else if c.CanEat {
					row.CanEat = true
				}
				for _, pl := range playersByServer[sv] {
					if !seenPl[pl] {
						seenPl[pl] = true
						matched = append(matched, pl)
					}
				}
			}
		}
		row.MatchedAccs = len(matched)
		rows = append(rows, row)
		if len(matched) > 0 {
			playersByTarget[uid] = matched
		}
	}
	return rows, playersByTarget
}

func (t *TeleBot) pharmacy3PreviewMulti(leaderID string, accs []model.User, rawUIDs string) string {
	uids := parsePharm3MultiUIDs(rawUIDs)
	if len(uids) == 0 {
		return "!!Vui lòng nhập ít nhất 1 UID cần kiểm tra (mỗi dòng 1 UID)"
	}
	cookersBySv, playersBySv := t.pharmacy3BuildBracketMap(accs)
	if len(playersBySv) == 0 {
		return "!!Chưa có acc online nào mở Đại Hội Luyện Đan (190)"
	}
	rows, _ := matchPharm3TargetsToBrackets(uids, cookersBySv, playersBySv)
	pharm3SetMulti(leaderID, strings.TrimSpace(rawUIDs), rows)

	foundN, openN := 0, 0
	for _, r := range rows {
		if r.Found {
			foundN++
		}
		if r.CanEat {
			openN++
		}
	}
	return fmt.Sprintf("Đã dò %d UID qua %d server: tìm thấy %d/%d UID cùng bảng (%d người đang mở bàn)",
		len(uids), len(playersBySv), foundN, len(uids), openN)
}

func (t *TeleBot) startPharmacy3MultiTaste(chatID int64, leaderID string, accs []model.User, rawUIDs string, raceMode bool) string {
	uids := parsePharm3MultiUIDs(rawUIDs)
	if len(uids) == 0 {
		return "!!Vui lòng nhập danh sách UID cần thẩm định (mỗi dòng 1 UID)"
	}
	// Use cached bracket map (0ms!) when already previewed within 3 minutes
	cookersBySv, playersBySv := t.pharmacy3BuildBracketMapOpt(accs, true)
	if len(playersBySv) == 0 {
		return "!!Chưa có acc online nào mở Đại Hội Luyện Đan (190)"
	}
	rows, playersByTarget := matchPharm3TargetsToBrackets(uids, cookersBySv, playersBySv)
	pharm3SetMulti(leaderID, strings.TrimSpace(rawUIDs), rows)

	// Invert: for each online Player, build the exact list of target UIDs in THEIR bracket!
	// Prioritize UIDs that currently have open banquets (CanEat == true) first so they
	// are hit at t=0ms before any closed/already-eaten targets.
	targetsByPlayer := map[*Player][]int64{}
	labelByUID := map[int64]string{}
	canEatByUID := map[int64]bool{}
	for _, r := range rows {
		canEatByUID[r.UID] = r.CanEat
		if r.NickName != "" {
			labelByUID[r.UID] = r.NickName
		} else {
			labelByUID[r.UID] = fmt.Sprintf("UID %d", r.UID)
		}
		for _, pl := range playersByTarget[r.UID] {
			targetsByPlayer[pl] = append(targetsByPlayer[pl], r.UID)
		}
	}
	for pl, list := range targetsByPlayer {
		if len(list) > 1 {
			sort.SliceStable(list, func(i, j int) bool {
				return canEatByUID[list[i]] && !canEatByUID[list[j]]
			})
			targetsByPlayer[pl] = list
		}
	}
	if len(targetsByPlayer) == 0 {
		return "!!Không tìm thấy acc online nào cùng bảng Vòng 3 với các UID đã nhập"
	}

	pharm3Runner.mu.Lock()
	if pharm3Runner.running {
		pharm3Runner.mu.Unlock()
		return "!!Đang chạy Thẩm định nhanh Vòng 3, hãy bấm ⏹ Dừng trước"
	}
	ctx, cancel := context.WithCancel(context.Background())
	pharm3Runner.running = true
	pharm3Runner.cancel = cancel
	modeLbl := "Thẩm định TURBO"
	if raceMode {
		modeLbl = "🔥 ĐUA XẢ LIÊN TỤC"
	}
	pharm3Runner.status = fmt.Sprintf("%s %d UID bằng %d acc song song…", modeLbl, len(uids), len(targetsByPlayer))
	pharm3Runner.mu.Unlock()

	go func() {
		defer func() {
			pharm3Runner.mu.Lock()
			pharm3Runner.running = false
			pharm3Runner.cancel = nil
			pharm3Runner.mu.Unlock()
		}()

		const maxConc = 64
		sem := make(chan struct{}, maxConc)
		var mu sync.Mutex
		totEaten, totClaimed := 0, 0
		eatenByUID := map[int64]int{}
		allErrs := map[int32]int{}
		totalPlayers := len(targetsByPlayer)

		runWave := func(waveIdx int) {
			var wg sync.WaitGroup
			for pl, tUIDs := range targetsByPlayer {
				if ctx.Err() != nil {
					break
				}
				// Round-robin rotate multi-UID lists across waves in Race Mode so
				// no UID in the same bracket ever starves under server cooldowns.
				ordered := tUIDs
				if len(tUIDs) > 1 && waveIdx > 1 {
					off := (waveIdx - 1) % len(tUIDs)
					ordered = make([]int64, len(tUIDs))
					copy(ordered, tUIDs[off:])
					copy(ordered[len(tUIDs)-off:], tUIDs[:off])
				}
				sem <- struct{}{}
				wg.Add(1)
				go func(p *Player, list []int64) {
					defer wg.Done()
					defer func() { <-sem }()
					e, byUID, errs := p.pharmacy3TurboTasteDetailed(ctx, list)
					if e > 0 || len(errs) > 0 {
						mu.Lock()
						totEaten += e
						for tid, cnt := range byUID {
							eatenByUID[tid] += cnt
						}
						for code, c := range errs {
							allErrs[code] += c
						}
						mu.Unlock()
					}
				}(pl, ordered)
			}
			wg.Wait()
		}

		waves := 0
		if raceMode {
			deadline := time.Now().Add(120 * time.Second)
			for ctx.Err() == nil && time.Now().Before(deadline) {
				waves++
				runWave(waves)
				mu.Lock()
				te := totEaten
				var pParts []string
				for _, r := range rows {
					if n := eatenByUID[r.UID]; n > 0 {
						pParts = append(pParts, fmt.Sprintf("%s:+%d", labelByUID[r.UID], n))
					}
				}
				mu.Unlock()
				dStr := ""
				if len(pParts) > 0 {
					dStr = " [" + strings.Join(pParts, " · ") + "]"
				}
				pharm3Runner.mu.Lock()
				pharm3Runner.status = fmt.Sprintf("🔥 ĐUA XẢ V3 (%d UID · %d acc): đợt #%d · tổng +%d lượt%s (bấm ⏹ Dừng khi xong)", len(uids), totalPlayers, waves, te, dStr)
				pharm3Runner.mu.Unlock()
				select {
				case <-ctx.Done():
				case <-time.After(350 * time.Millisecond):
				}
			}
		} else {
			waves = 1
			runWave(1)
		}

		if len(allErrs) > 0 {
			var eParts []string
			for code, c := range allErrs {
				eParts = append(eParts, fmt.Sprintf("ret=%d×%d", code, c))
			}
			sort.Strings(eParts)
			log.Printf("[Pharm3] MultiTaste ret summary (%d UID · %d acc · %d đợt): %s", len(uids), totalPlayers, waves, strings.Join(eParts, ", "))
		}

		// Phase 2: Claim unlocked milestones AFTER the tasting burst finishes
		claimCtx, claimCancel := context.WithTimeout(context.Background(), 8*time.Second)
		var wg sync.WaitGroup
		for pl, tUIDs := range targetsByPlayer {
			sem <- struct{}{}
			wg.Add(1)
			go func(p *Player, list []int64) {
				defer wg.Done()
				defer func() { <-sem }()
				c := p.Pharmacy3ClaimMilestones(claimCtx, list)
				if c > 0 {
					mu.Lock()
					totClaimed += c
					mu.Unlock()
				}
			}(pl, tUIDs)
		}
		wg.Wait()
		claimCancel()

		var parts []string
		for _, r := range rows {
			if n := eatenByUID[r.UID]; n > 0 {
				parts = append(parts, fmt.Sprintf("%s:+%d", labelByUID[r.UID], n))
			}
		}
		detail := ""
		if len(parts) > 0 {
			detail = " [" + strings.Join(parts, " · ") + "]"
		}
		finalMsg := fmt.Sprintf("Xong %s %d UID (%d acc · %d đợt): tổng +%d lượt · %d quà mốc%s",
			modeLbl, len(uids), totalPlayers, waves, totEaten, totClaimed, detail)
		pharm3Runner.mu.Lock()
		pharm3Runner.status = finalMsg
		pharm3Runner.mu.Unlock()
		t.pushNotify(chatID, "🔥 Lễ Hội Đan Đạo (V3): "+finalMsg)
	}()

	return fmt.Sprintf("Đang chạy %s %d UID với %d acc song song…", modeLbl, len(uids), len(targetsByPlayer))
}

// ─── Vòng 3 Auto-Watch / Auto-Snipe Daemon (Chạy ngầm tự canh mở đan) ───────

type pharm3WatchCfg struct {
	Enabled bool   `json:"enabled"`
	RawUIDs string `json:"raw_uids"`
}

var pharm3Watcher = struct {
	mu      sync.Mutex
	running map[string]bool
	cancels map[string]context.CancelFunc
	status  map[string]string
	eaten   map[string]int
}{
	running: map[string]bool{},
	cancels: map[string]context.CancelFunc{},
	status:  map[string]string{},
	eaten:   map[string]int{},
}

func pharm3WatchStatus(leaderID string) (bool, string) {
	pharm3Watcher.mu.Lock()
	defer pharm3Watcher.mu.Unlock()
	return pharm3Watcher.running[leaderID], pharm3Watcher.status[leaderID]
}

func (t *TeleBot) loadPharm3WatchCfg(leaderID string) pharm3WatchCfg {
	var cfg pharm3WatchCfg
	if c, err := model.GetConfig(t.ydb.GetDB(), "pharm3.watch."+leaderID); err == nil && c.Value != "" {
		_ = json.Unmarshal([]byte(c.Value), &cfg)
	}
	return cfg
}

func (t *TeleBot) savePharm3WatchCfg(leaderID string, cfg pharm3WatchCfg) {
	if buf, err := json.Marshal(cfg); err == nil {
		_ = model.SetConfig(t.ydb.GetDB(), "pharm3.watch."+leaderID, string(buf))
	}
}

// pickOpenPharm3Targets filters target rows down to UIDs that currently have open banquets
// (CanEat == true) and builds the inverted Player -> []UID map for instant parallel tasting.
func pickOpenPharm3Targets(rows []Pharm3MultiTargetRow, playersByTarget map[int64][]*Player) (openUIDs []int64, targetsByPlayer map[*Player][]int64, labelByUID map[int64]string) {
	targetsByPlayer = map[*Player][]int64{}
	labelByUID = map[int64]string{}
	for _, r := range rows {
		if !r.Found || !r.CanEat {
			continue
		}
		pls := playersByTarget[r.UID]
		if len(pls) == 0 {
			continue
		}
		openUIDs = append(openUIDs, r.UID)
		if r.NickName != "" {
			labelByUID[r.UID] = r.NickName
		} else {
			labelByUID[r.UID] = fmt.Sprintf("UID %d", r.UID)
		}
		for _, pl := range pls {
			targetsByPlayer[pl] = append(targetsByPlayer[pl], r.UID)
		}
	}
	return openUIDs, targetsByPlayer, labelByUID
}

func (t *TeleBot) stopPharmacy3AutoWatch(leaderID string) string {
	pharm3Watcher.mu.Lock()
	if c := pharm3Watcher.cancels[leaderID]; c != nil {
		c()
	}
	delete(pharm3Watcher.cancels, leaderID)
	pharm3Watcher.running[leaderID] = false
	pharm3Watcher.status[leaderID] = "Đã tắt tự động canh mở đan Vòng 3"
	pharm3Watcher.mu.Unlock()

	cfg := t.loadPharm3WatchCfg(leaderID)
	cfg.Enabled = false
	t.savePharm3WatchCfg(leaderID, cfg)
	return "Đã tắt chế độ Tự Động Canh & Đánh Giá Ngầm Vòng 3"
}

func (t *TeleBot) startPharmacy3AutoWatch(chatID int64, leaderID, rawUIDs string) string {
	trimmed := strings.TrimSpace(rawUIDs)
	uids := parsePharm3MultiUIDs(trimmed)
	if len(uids) == 0 {
		return "!!Vui lòng nhập ít nhất 1 UID cần canh mở đan Vòng 3"
	}
	t.savePharm3WatchCfg(leaderID, pharm3WatchCfg{Enabled: true, RawUIDs: trimmed})

	// Restart cleanly if already running (so updated UID list takes effect immediately)
	pharm3Watcher.mu.Lock()
	if prev := pharm3Watcher.cancels[leaderID]; prev != nil {
		prev()
	}
	ctx, cancel := context.WithCancel(context.Background())
	pharm3Watcher.running[leaderID] = true
	pharm3Watcher.cancels[leaderID] = cancel
	pharm3Watcher.status[leaderID] = fmt.Sprintf("🤖 Đang canh ngầm %d UID (kiểm tra mỗi 2 giây)…", len(uids))
	pharm3Watcher.mu.Unlock()

	go func() {
		defer func() {
			pharm3Watcher.mu.Lock()
			if pharm3Watcher.cancels[leaderID] != nil {
				// Only clear if we're still the active watcher
				pharm3Watcher.running[leaderID] = false
			}
			pharm3Watcher.mu.Unlock()
		}()

		const maxConc = 64
		sem := make(chan struct{}, maxConc)
		lastFullScan := time.Time{}
		var cachedPlayersBySv map[int][]*Player
		var matchedServers []int

		probeTick := func() {
			accs := t.allManagedAccounts(leaderID)
			needFull := lastFullScan.IsZero() || time.Since(lastFullScan) >= 30*time.Second || len(matchedServers) == 0

			var cookersBySv map[int][]Pharm3Cooker
			var playersBySv map[int][]*Player
			if needFull {
				cookersBySv, playersBySv = t.pharmacy3BuildBracketMapOpt(accs, false)
				lastFullScan = time.Now()
				cachedPlayersBySv = playersBySv
			} else {
				// Fast 2-second lightweight poll: ONLY 1 scout per matched server!
				playersBySv = cachedPlayersBySv
				cookersBySv = map[int][]Pharm3Cooker{}
				var wg sync.WaitGroup
				var mu sync.Mutex
				for _, sv := range matchedServers {
					list := playersBySv[sv]
					if len(list) == 0 {
						continue
					}
					wg.Add(1)
					go func(serverID int, scouts []*Player) {
						defer wg.Done()
						maxTry := len(scouts)
						if maxTry > 2 {
							maxTry = 2
						}
						for i := 0; i < maxTry; i++ {
							sc := scouts[i]
							if !sc.Running {
								continue
							}
							aid, _ := sc.activeIDForType(pharmacyActivityType)
							if aid <= 0 {
								continue
							}
							raw, err := sc.phase2RoundTrip(PHARM3_COOKER_LIST_CMD, SERVER_PHARM3_COOKER_LIST, pharm3ReqCookerList(aid, 0), 2000*time.Millisecond)
							if err != nil {
								continue
							}
							ret, cookers := parsePharm3Cookers(raw)
							if ret == 0 && len(cookers) > 0 {
								mu.Lock()
								cookersBySv[serverID] = cookers
								mu.Unlock()
								return
							}
						}
					}(sv, list)
				}
				wg.Wait()
			}

			if len(playersBySv) == 0 {
				pharm3Watcher.mu.Lock()
				pharm3Watcher.status[leaderID] = fmt.Sprintf("🤖 Đang canh %d UID · chờ acc online mở Luyện Đan (%s)", len(uids), time.Now().In(ictZone).Format("15:04:05"))
				pharm3Watcher.mu.Unlock()
				return
			}

			rows, playersByTarget := matchPharm3TargetsToBrackets(uids, cookersBySv, playersBySv)
			pharm3SetMulti(leaderID, trimmed, rows)

			// Remember which servers actually belong to our target UIDs' brackets
			svSet := map[int]bool{}
			totalMatchedAccs := map[*Player]bool{}
			for _, pls := range playersByTarget {
				for _, pl := range pls {
					totalMatchedAccs[pl] = true
					svSet[pl.ServerID] = true
				}
			}
			if len(svSet) > 0 {
				matchedServers = matchedServers[:0]
				for sv := range svSet {
					matchedServers = append(matchedServers, sv)
				}
			}

			openUIDs, targetsByPlayer, labelByUID := pickOpenPharm3Targets(rows, playersByTarget)
			nowStr := time.Now().In(ictZone).Format("15:04:05")
			if len(openUIDs) == 0 || len(targetsByPlayer) == 0 {
				pharm3Watcher.mu.Lock()
				tot := pharm3Watcher.eaten[leaderID]
				pharm3Watcher.status[leaderID] = fmt.Sprintf("🤖 Đang canh %d UID (%d acc cùng bảng) · chưa ai mở đan · tổng tự đánh giá +%d lượt · check %s",
					len(uids), len(totalMatchedAccs), tot, nowStr)
				pharm3Watcher.mu.Unlock()
				return
			}

			// INSTANT PARALLEL TURBO TASTE for every open UID!
			var wg sync.WaitGroup
			var mu sync.Mutex
			waveEaten := 0
			byUIDTot := map[int64]int{}
			for pl, tList := range targetsByPlayer {
				if ctx.Err() != nil {
					break
				}
				sem <- struct{}{}
				wg.Add(1)
				go func(p *Player, list []int64) {
					defer wg.Done()
					defer func() { <-sem }()
					e, byUID, _ := p.pharmacy3TurboTasteDetailed(ctx, list)
					if e > 0 {
						mu.Lock()
						waveEaten += e
						for tid, cnt := range byUID {
							byUIDTot[tid] += cnt
						}
						mu.Unlock()
					}
				}(pl, tList)
			}
			wg.Wait()

			if waveEaten > 0 {
				pharm3Watcher.mu.Lock()
				pharm3Watcher.eaten[leaderID] += waveEaten
				tot := pharm3Watcher.eaten[leaderID]
				var parts []string
				for _, tid := range openUIDs {
					if n := byUIDTot[tid]; n > 0 {
						parts = append(parts, fmt.Sprintf("%s:+%d", labelByUID[tid], n))
					}
				}
				detail := strings.Join(parts, " · ")
				pharm3Watcher.status[leaderID] = fmt.Sprintf("⚡ Auto-V3 vừa đánh giá +%d lượt [%s] · tổng +%d lượt (%s)",
					waveEaten, detail, tot, nowStr)
				pharm3Watcher.mu.Unlock()

				t.pushNotify(chatID, fmt.Sprintf("🤖 [Auto-V3] Phát hiện mở đan → đã tự thẩm định +%d lượt [%s]!", waveEaten, detail))
				log.Printf("[Pharm3-AutoWatch] leader=%s auto-tasted +%d [%s]", leaderID, waveEaten, detail)

				// Claim unlocked milestones asynchronously so we NEVER slow down the 2s watcher!
				claimMap := make(map[*Player][]int64, len(targetsByPlayer))
				for pl, list := range targetsByPlayer {
					claimMap[pl] = append([]int64(nil), list...)
				}
				go func() {
					cCtx, cCancel := context.WithTimeout(context.Background(), 6*time.Second)
					defer cCancel()
					var cwg sync.WaitGroup
					for pl, list := range claimMap {
						cwg.Add(1)
						go func(p *Player, l []int64) {
							defer cwg.Done()
							_ = p.Pharmacy3ClaimMilestones(cCtx, l)
						}(pl, list)
					}
					cwg.Wait()
				}()
			} else {
				pharm3Watcher.mu.Lock()
				tot := pharm3Watcher.eaten[leaderID]
				pharm3Watcher.status[leaderID] = fmt.Sprintf("🤖 Đang canh %d UID (%d acc cùng bảng) · %d bàn mở (đã ăn hết) · tổng +%d lượt · check %s",
					len(uids), len(totalMatchedAccs), len(openUIDs), tot, nowStr)
				pharm3Watcher.mu.Unlock()
			}
		}

		// Immediate first check & taste right away!
		probeTick()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				probeTick()
			}
		}
	}()

	return fmt.Sprintf("🤖 Đã bật Tự Động Canh & Đánh Giá Ngầm %d UID (quét mỗi 2 giây — cứ mở đan là tự xả tốc độ ngay!)", len(uids))
}
