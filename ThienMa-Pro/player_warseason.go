package tytd_go

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

// 175 Chiến Trường Thượng Cổ / Chiến Trường U Minh (WAR_SEASON) — optimized from live inspection on sv 710085.
// Key live findings:
//   - WarSeason is NOT advertised in 21001 ActList; its live groupId comes from 20040 (S_GET_GROUP_INFO, systemId=175, field 6)
//     and 217501 (WarSeasonEnterActivityResp) confirms active season (ret=0, unionId, model, strategyData, seasonExp, unionExp).
//   - 3 clones: Nguyên Thể (0), Dương Thần (1), Âm Thần (2) — sync stats via 217576 (S_WAR_SEASON_UPDATE_LOCK_DATA_REQ).
//   - Auto Revive (217623): daily caps are 3/3 free & 9/9 item (105164), configurable per clone.
//   - Manors (Lãnh Địa, up to 24/24, 24h storage cap): can ONLY attack manors around union-owned cities (217518 dispatchType=2),
//     quick-claim via 217508, abandon low-level manors via 217509.
//   - City dispatch: Relocate (217514) to union-owned cities; Attack/Defend (217518) on commander-marked / declared / owned cities;
//     Central city Điện Diêm La / Tu La Thành (217608).
//   - Guild Stratagems (Mưu Kế, 12:00–18:00, 217601): 1003 Càn Nguyên Tận Nạp, 1005 Một Mạch Tiến Lên, 1006 Diệt Đế Chân Ngôn, 1007 Quỷ Cốc Kỳ Trận.

const (
	WS_GET_GROUP_INFO_CMD  = "00004e48" // 20040 -> 0028 (GetSystemGroupInfoReq{systemId=175})
	WS_ENTER_MAP_CMD       = "0003519f" // 217503 -> 445f
	WS_REVIVE_CMD          = "000351a2" // 217506 -> 4462
	WS_MANOR_LIST_CMD      = "000351a3" // 217507 -> 4463
	WS_GIVE_UP_MANOR_CMD   = "000351a5" // 217509 -> 4465
	WS_CITY_MOVE_CMD       = "000351aa" // 217514 -> 446a
	WS_DECLARE_WAR_CMD     = "000351ab" // 217515 -> 446b
	WS_TO_FIGHT_CMD        = "000351ae" // 217518 -> 446e
	WS_CITY_BELONG_CMD     = "000351fa" // 217594 -> 44ba
	WS_GIFT_INFO_CMD       = "000351bc" // 217532 -> 447c
	WS_SEND_GIFT_CMD       = "000351bd" // 217533 -> 447d
	WS_GET_GIFT_CMD        = "000351be" // 217534 -> 447e
	WS_UNION_INFO_CMD      = "000351bf" // 217535 -> 447f
	WS_CHALLENGE_CMD       = "000351c2" // 217538 -> 4482
	WS_DONATE_CMD          = "000351c3" // 217539 -> 4483
	WS_EXCHANGE_TICKET_CMD = "000351c4" // 217540 -> 4484
	WS_TASK_INFO_CMD       = "000351c8" // 217544 -> 4488
	WS_APPLY_AUTO_CMD      = "000351d2" // 217554 -> 4492
	WS_APPLY_LIST_CMD      = "000351d3" // 217555 -> 4493
	WS_APPLY_SET_CMD       = "000351d4" // 217556 -> 4494
	WS_UPDATE_LOCK_CMD     = "000351e8" // 217576 -> 44a8 (Đồng bộ thuộc tính Phân Thân)
	WS_ACTIVATE_STRAT_CMD  = "00035201" // 217601 -> 44c1 (Phát động Mưu Kế bang)
	WS_FEED_PET_CMD        = "00035206" // 217606 -> 44c6
	WS_ENTER_GHOST_CMD     = "00035208" // 217608 -> 44c8
	WS_ACTIVE_PROG_CMD     = "0003520b" // 217611 -> 44cb
	WS_SET_REVIVE_OPT_CMD     = "00035217" // 217623 -> 44d7
	SYSTEM_BACKEND_MALL_CMD   = "00005148" // 20808 -> 0328 (GetBackendMallConfigReq{shopType, model})
	MALL_BUY_GOODS_CMD        = "00005079" // 20601 -> 0259 (BuyGoodsReq{mallId, count})

	SERVER_WS_BASE_DATA        = "445c" // 217500 WarSeasonBaseDataMsg (pushed on login; field 1 = true int64 groupId)
	SERVER_WS_GET_GROUP_INFO   = "0028"
	SERVER_SYSTEM_BACKEND_MALL = "0328" // 20808 GetBackendMallConfigResp
	SERVER_MALL_BUY_GOODS      = "0259" // 20601 BuyGoodsResp
	mallTypeWarSeason          = int32(97)
	SERVER_WS_ENTER_MAP       = "445f"
	SERVER_WS_REVIVE          = "4462"
	SERVER_WS_MANOR_LIST      = "4463"
	SERVER_WS_GIVE_UP_MANOR   = "4465"
	SERVER_WS_CITY_MOVE       = "446a"
	SERVER_WS_DECLARE_WAR     = "446b"
	SERVER_WS_TO_FIGHT        = "446e"
	SERVER_WS_CITY_BELONG     = "44ba"
	SERVER_WS_GIFT_INFO       = "447c"
	SERVER_WS_SEND_GIFT       = "447d"
	SERVER_WS_GET_GIFT        = "447e"
	SERVER_WS_UNION_INFO      = "447f"
	SERVER_WS_CHALLENGE       = "4482"
	SERVER_WS_DONATE          = "4483"
	SERVER_WS_EXCHANGE_TICKET = "4484"
	SERVER_WS_TASK_INFO       = "4488"
	SERVER_WS_APPLY_AUTO      = "4492"
	SERVER_WS_APPLY_LIST      = "4493"
	SERVER_WS_APPLY_SET       = "4494"
	SERVER_WS_UPDATE_LOCK     = "44a8"
	SERVER_WS_ACTIVATE_STRAT  = "44c1"
	SERVER_WS_FEED_PET        = "44c6"
	SERVER_WS_ENTER_GHOST     = "44c8"
	SERVER_WS_ACTIVE_PROG     = "44cb"
	SERVER_WS_SET_REVIVE_OPT  = "44d7"

	wsItemRevive        int32 = 105164 // Đạo cụ hồi sinh Chiến Trường
	wsItemChallengeBell int32 = 105165 // Chuông Dẫn Hồn / Đạo cụ khiêu chiến PB
	wsItemDonateIron    int32 = 105166 // Nguyên liệu đóng góp
	wsItemGiftNormal    int32 = 105176 // Quà Tặng Hiếm (Thường)
	wsItemGiftHigh      int32 = 105175 // Quà Tặng Chí Tôn (Cao cấp)
)

type WarSeasonConfig struct {
	AutoSignWorship    bool  `json:"auto_sign_worship"`     // Điểm danh cấp bang + tế lễ + phân phong
	AutoManorBonus     bool  `json:"auto_manor_bonus"`      // Nhận nhanh Lãnh địa (24h cap)
	AutoAttackManor    bool  `json:"auto_attack_manor"`     // Tự đánh chiếm Lãnh địa xung quanh thành bang sở hữu
	AutoUnionTasksGift bool  `json:"auto_union_tasks_gift"` // Đặc quyền bang + NV bang + NV năng động + mở hết Rương quà
	AutoChallengeFree  bool  `json:"auto_challenge_free"`   // Quét nhanh Khiêu chiến mùa (10 lượt free -> Linh Khí)
	UseChallengeItem   bool  `json:"use_challenge_item"`    // Dùng Chuông Dẫn Hồn (105165) quét thêm PB
	AutoSyncBodyStats  bool  `json:"auto_sync_body_stats"`  // Tự đồng bộ thuộc tính 3 Phân Thân (217576)
	AutoDonate         bool  `json:"auto_donate"`           // Tự đóng góp nguyên liệu (105166)
	AutoApplyDelegate  bool  `json:"auto_apply_delegate"`   // Tự xin Ủy thác cho Chỉ Huy bang (217554)
	AutoReviveOpen     bool  `json:"auto_revive_open"`      // Bật Tự Hồi Sinh trên server (217623)
	AutoReviveFreeNum  int32 `json:"auto_revive_free_num"`  // Hồi sinh miễn phí/phân thân (0–3)
	AutoRevivePropNum  int32 `json:"auto_revive_prop_num"`  // Hồi sinh đạo cụ 105164/phân thân (0–9)
	TargetCityID       int32 `json:"target_city_id"`        // Thành mục tiêu mặc định
	BuyJadePacks       bool  `json:"buy_jade_packs"`        // Mua gói Tiên Ngọc trong Shop 21005
}

func defaultWarSeasonConfig() WarSeasonConfig {
	return WarSeasonConfig{
		AutoSignWorship:    true,
		AutoManorBonus:     true,
		AutoUnionTasksGift: true,
		AutoChallengeFree:  true,
		AutoSyncBodyStats:  true,
		AutoReviveFreeNum:  3,
		AutoRevivePropNum:  0,
		BuyJadePacks:       true,
	}
}

type WarSeasonSnapshot struct {
	Synced             bool
	Active             bool
	GroupID            int64
	Model              int32 // 0=Thượng Cổ, 1=Chiến Trường U Minh, 2=...
	UnionID            int64
	CurCityID          int32
	MainCityID         int32
	MarkedCityID       int32
	MarkedNote         string
	OwnedCities        []int32
	FightCities        []int32
	ManorIDs           []int32
	SeasonExp          int64
	UnionExp           int64
	StrategyPoints     int32
	ResurrectionTimes  int32
	FightValue         string
	ChallengeTimes     int32
	ItemChallengeTimes int32
	MaxPassStage       int32
	ManorCount         int
	PendingGifts       int
	OwnerCities        int32
	TicketNum          int32
	IsSigned           bool
	IsCommander        bool
	DeadBodies         int
	MapNote            string
	LastSyncStr        string
}

type warSeasonState struct {
	mu      sync.Mutex
	groupID int64
	snap    WarSeasonSnapshot
}

func (p *Player) wsEnsure() *warSeasonState {
	p.WsMu.Lock()
	defer p.WsMu.Unlock()
	if p.Ws == nil {
		p.Ws = &warSeasonState{}
	}
	return p.Ws
}

func (p *Player) WarSeasonSnapshotOf() WarSeasonSnapshot {
	st := p.wsEnsure()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.snap
}

// wsHandleBaseData parses the login-pushed 445c (WarSeasonBaseDataMsg) packet.
// Live-verified on sv 710085: f1 = true 13-digit groupId (e.g. 7100300000088),
// f2..f5 = season timestamps, f6/f7 = status/model.
func (p *Player) wsHandleBaseData(data []byte) {
	b := data
	var gid int64
	var model int32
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
			switch num {
			case 1:
				gid = int64(v)
			case 7:
				model = int32(v)
			}
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	if gid > 0 {
		st := p.wsEnsure()
		st.mu.Lock()
		st.groupID = gid
		st.snap.GroupID = gid
		st.snap.Active = true
		if model > 0 {
			st.snap.Model = model
		}
		st.mu.Unlock()
	}
}

// warSeasonGroupID returns the live WarSeason groupId received from the login push
// 445c (WarSeasonBaseDataMsg), or falls back to ActList if present.
func (p *Player) warSeasonGroupID() (int64, bool) {
	st := p.wsEnsure()
	st.mu.Lock()
	cached := st.groupID
	st.mu.Unlock()
	if cached > 0 {
		return cached, true
	}
	if aid, ok := p.activeIDForType(wsActivityType); ok && aid > 0 {
		st.mu.Lock()
		st.groupID = int64(aid)
		st.mu.Unlock()
		return int64(aid), true
	}
	return 0, false
}

// ---- Wire Encoders ---------------------------------------------------------

func wsReqGroupID(gid int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	return b
}

func wsReqGroupInt32(gid int64, fieldNum protowire.Number, val int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	b = protowire.AppendTag(b, fieldNum, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(val))
	return b
}

func wsReqChallenge(gid int64, level int32, isItemCost, isQuick bool, bodyIndex int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(level))
	if isItemCost {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	}
	if isQuick {
		b = protowire.AppendTag(b, 4, protowire.VarintType)
		b = protowire.AppendVarint(b, 1)
	}
	b = protowire.AppendTag(b, 5, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(bodyIndex))
	return b
}

func wsReqSendGift(gid int64, boxID, sendNum int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(boxID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(sendNum))
	return b
}

func wsReqGetGiftList(gid int64, ids []int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	for _, id := range ids {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(id))
	}
	return b
}

func wsReqToFight(gid, playerID int64, bodyIndex, cityID, dispatchType int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(playerID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(bodyIndex))
	b = protowire.AppendTag(b, 4, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(cityID))
	b = protowire.AppendTag(b, 5, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(dispatchType))
	return b
}

func wsReqRevive(gid, playerID int64, bodyIndex, rType int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(playerID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(bodyIndex))
	b = protowire.AppendTag(b, 4, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(rType))
	return b
}

func wsReqEnterGhostCity(gid int64, bodyIndices []int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	for _, idx := range bodyIndices {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(idx))
	}
	return b
}

func wsReqActivateStrategy(gid int64, strategyID, targetCityID int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(strategyID))
	if targetCityID > 0 {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(targetCityID))
	}
	return b
}

func wsReqSetAutoRevive(gid, targetPlayerID int64, open bool, freeCount, propCount int32) []byte {
	if freeCount < 0 {
		freeCount = 0
	}
	if freeCount > 3 {
		freeCount = 3
	}
	if propCount < 0 {
		propCount = 0
	}
	if propCount > 9 {
		propCount = 9
	}
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(gid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(targetPlayerID))
	for bodyIdx := int32(0); bodyIdx < 3; bodyIdx++ {
		var opt []byte
		opt = protowire.AppendTag(opt, 1, protowire.VarintType)
		opt = protowire.AppendVarint(opt, uint64(bodyIdx))
		opt = protowire.AppendTag(opt, 2, protowire.VarintType)
		opt = protowire.AppendVarint(opt, uint64(freeCount))
		opt = protowire.AppendTag(opt, 3, protowire.VarintType)
		opt = protowire.AppendVarint(opt, uint64(propCount))
		opt = protowire.AppendTag(opt, 4, protowire.VarintType)
		if open {
			opt = protowire.AppendVarint(opt, 1)
		} else {
			opt = protowire.AppendVarint(opt, 0)
		}
		b = protowire.AppendTag(b, 3, protowire.BytesType)
		b = protowire.AppendBytes(b, opt)
	}
	return b
}

// ---- Core Engine Methods ---------------------------------------------------

func (p *Player) WarSeasonSync() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường Thượng Cổ / U Minh (175) chưa mở"
	}
	var snap WarSeasonSnapshot
	snap.Synced = true
	snap.Active = true
	snap.GroupID = gid
	snap.LastSyncStr = time.Now().In(ictZone).Format("15:04:05")

	// 1. EnterActivity (217501)
	if raw, err := p.phase2RoundTrip(WS_ENTER_ACT_CMD, SERVER_WS_ENTER_ACT, wsReqGroupID(gid), 4*time.Second); err == nil {
		b := raw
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
				switch num {
				case 2:
					snap.UnionID = int64(v)
				case 3:
					snap.IsCommander = v != 0
				case 9:
					snap.SeasonExp = int64(v)
				case 10:
					snap.UnionExp = int64(v)
				case 12:
					snap.ResurrectionTimes = int32(v)
				case 17:
					snap.Model = int32(v)
				}
				b = b[m:]
			} else if num == 18 && typ == protowire.BytesType { // strategyData {strategyPoint=1}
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
						snap.StrategyPoints = int32(v)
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
	}

	// 2. EnterMap (217503)
	if raw, err := p.phase2RoundTrip(WS_ENTER_MAP_CMD, SERVER_WS_ENTER_MAP, wsReqGroupID(gid), 5*time.Second); err == nil {
		var ret int32
		b := raw
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			switch {
			case typ == protowire.VarintType:
				v, m := protowire.ConsumeVarint(b)
				if m < 0 {
					break
				}
				switch num {
				case 1:
					ret = int32(v)
				case 2:
					snap.CurCityID = int32(v)
				case 3:
					snap.SeasonExp = int64(v)
				case 14:
					if int32(v) > snap.MaxPassStage {
						snap.MaxPassStage = int32(v)
					}
				case 15:
					snap.ChallengeTimes = int32(v)
				case 16:
					snap.ItemChallengeTimes = int32(v)
				}
				b = b[m:]
			case num == 4 && typ == protowire.BytesType:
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
					if sn == 2 && styp == protowire.VarintType {
						v, k := protowire.ConsumeVarint(sub)
						if k < 0 {
							break
						}
						if v == 2 {
							snap.DeadBodies++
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
			case num == 5 && typ == protowire.BytesType: // markInfo (commander target city + note)
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				if snap.MarkedCityID == 0 {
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
							snap.MarkedCityID = int32(v)
							sub = sub[k:]
						} else if sn == 2 && styp == protowire.BytesType {
							s, k := protowire.ConsumeString(sub)
							if k < 0 {
								break
							}
							snap.MarkedNote = s
							sub = sub[k:]
						} else {
							k := protowire.ConsumeFieldValue(sn, styp, sub)
							if k < 0 {
								break
							}
							sub = sub[k:]
						}
					}
				}
			case num == 6 && typ == protowire.BytesType: // unionData -> WarSeasonMapUnionDataMsg
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				var uid int64
				var cities []int32
				var mainCity int32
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
							uid = int64(v)
						case 2:
							cities = append(cities, int32(v))
						case 4:
							mainCity = int32(v)
						}
						sub = sub[k:]
					} else if sn == 2 && styp == protowire.BytesType {
						pk, k := protowire.ConsumeBytes(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						for len(pk) > 0 {
							v, pn := protowire.ConsumeVarint(pk)
							if pn < 0 {
								break
							}
							cities = append(cities, int32(v))
							pk = pk[pn:]
						}
					} else {
						k := protowire.ConsumeFieldValue(sn, styp, sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
					}
				}
				if uid > 0 && (uid == snap.UnionID || (snap.UnionID == 0 && uid == int64(p.ClanID))) {
					snap.OwnedCities = append(snap.OwnedCities, cities...)
					if mainCity > 0 {
						snap.MainCityID = mainCity
					}
				}
			case num == 9 && typ == protowire.BytesType: // fightData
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
						if v > 0 {
							snap.FightCities = append(snap.FightCities, int32(v))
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
			case num == 11 && typ == protowire.BytesType:
				_, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				snap.ManorCount++
				b = b[m:]
			case num == 19 && typ == protowire.BytesType:
				s, m := protowire.ConsumeString(b)
				if m < 0 {
					break
				}
				snap.FightValue = s
				b = b[m:]
			default:
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
		if ret != 0 {
			snap.MapNote = fmt.Sprintf("Bản đồ trả mã %d (kiểm tra trạng thái khóa bang/khung giờ)", ret)
		}
	}

	// 3. UnionInfo (217535)
	if raw, err := p.phase2RoundTrip(WS_UNION_INFO_CMD, SERVER_WS_UNION_INFO, wsReqGroupID(gid), 4*time.Second); err == nil {
		_, room := tylooExtractFieldBytes(raw, 2)
		for len(room) > 0 {
			sn, styp, snn := protowire.ConsumeTag(room)
			if snn < 0 {
				break
			}
			room = room[snn:]
			if styp == protowire.VarintType {
				v, k := protowire.ConsumeVarint(room)
				if k < 0 {
					break
				}
				switch sn {
				case 2:
					snap.TicketNum = int32(v)
				case 6:
					snap.UnionExp = int64(v)
				case 8:
					snap.IsSigned = v != 0
				case 14:
					snap.MainCityID = int32(v)
				case 15:
					snap.OwnerCities = int32(v)
				}
				room = room[k:]
			} else {
				k := protowire.ConsumeFieldValue(sn, styp, room)
				if k < 0 {
					break
				}
				room = room[k:]
			}
		}
	}

	// 4. GiftInfo (217532)
	if raw, err := p.phase2RoundTrip(WS_GIFT_INFO_CMD, SERVER_WS_GIFT_INFO, wsReqGroupID(gid), 3*time.Second); err == nil {
		b := raw
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if num == 2 && typ == protowire.BytesType {
				_, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				snap.PendingGifts++
				b = b[m:]
			} else {
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
	}

	// 5. ManorList (217507) -> occupied manor IDs (up to 24/24)
	if raw, err := p.phase2RoundTrip(WS_MANOR_LIST_CMD, SERVER_WS_MANOR_LIST, wsReqGroupID(gid), 3*time.Second); err == nil {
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
						if v > 0 {
							snap.ManorIDs = append(snap.ManorIDs, int32(v))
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
		if len(snap.ManorIDs) > 0 {
			snap.ManorCount = len(snap.ManorIDs)
		}
	}

	// 6. CityBelongList (217594) fallback for owned cities
	if len(snap.OwnedCities) == 0 {
		reqBelong := wsReqGroupID(gid)
		uid := snap.UnionID
		if uid == 0 {
			uid = int64(p.ClanID)
		}
		if uid > 0 {
			reqBelong = protowire.AppendTag(reqBelong, 2, protowire.VarintType)
			reqBelong = protowire.AppendVarint(reqBelong, uint64(uid))
		}
		if raw, err := p.phase2RoundTrip(WS_CITY_BELONG_CMD, SERVER_WS_CITY_BELONG, reqBelong, 3*time.Second); err == nil {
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
					var rowUID int64
					var cids []int32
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
								cids = append(cids, int32(v))
							} else if sn == 3 {
								rowUID = int64(v)
							}
							sub = sub[k:]
						} else if sn == 1 && styp == protowire.BytesType {
							pk, k := protowire.ConsumeBytes(sub)
							if k < 0 {
								break
							}
							sub = sub[k:]
							for len(pk) > 0 {
								v, pn := protowire.ConsumeVarint(pk)
								if pn < 0 {
									break
								}
								cids = append(cids, int32(v))
								pk = pk[pn:]
							}
						} else {
							k := protowire.ConsumeFieldValue(sn, styp, sub)
							if k < 0 {
								break
							}
							sub = sub[k:]
						}
					}
					if uid == 0 || rowUID == uid {
						snap.OwnedCities = append(snap.OwnedCities, cids...)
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
	}

	st := p.wsEnsure()
	st.mu.Lock()
	st.snap = snap
	st.mu.Unlock()
	return fmt.Sprintf("Group #%d · Bang giữ %d thành · Lãnh địa %d/24 · Linh Khí EXP %d · Mưu kế %d/10",
		gid, len(snap.OwnedCities), snap.ManorCount, snap.SeasonExp, snap.StrategyPoints)
}

// WarSeasonSignIn signs in for daily union EXP (217537) and verifies server ret.
func (p *Player) WarSeasonSignIn() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	raw, err := p.phase2RoundTrip(WS_SIGN_CMD, SERVER_WS_SIGN, wsReqGroupID(gid), 3*time.Second)
	if err != nil {
		return "Điểm danh Chiến Trường (217537): timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	if ret == 0 {
		return "Đã Điểm danh Cấp Bang Chiến Trường thành công (217537, ret=0)"
	}
	return fmt.Sprintf("Điểm danh Chiến Trường (217537): đã điểm danh hoặc từ chối (ret=%d)", ret)
}

type backendMallItem struct {
	ID         int32
	Name       string
	Price      string
	BuyLimit   int32
	Param      string
	RechargeID string
}

func wsReqBackendMall(shopType, model int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(shopType))
	if model > 0 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(model))
	}
	return b
}

func wsReqMallBuyGoods(mallID, count int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(mallID))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(count))
	return b
}

func parseBackendMallResp(raw []byte) []backendMallItem {
	var out []backendMallItem
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType {
			cfgBytes, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			// BackendMallConfigMsg: f1 = MallTempMsg baseInfo
			_, info := tylooExtractFieldBytes(cfgBytes, 1)
			if len(info) == 0 {
				continue
			}
			var it backendMallItem
			for len(info) > 0 {
				sn, st, snn := protowire.ConsumeTag(info)
				if snn < 0 {
					break
				}
				info = info[snn:]
				switch {
				case st == protowire.VarintType:
					v, k := protowire.ConsumeVarint(info)
					if k < 0 {
						break
					}
					info = info[k:]
					if sn == 1 {
						it.ID = int32(v)
					} else if sn == 11 {
						it.BuyLimit = int32(v)
					}
				case st == protowire.BytesType:
					s, k := protowire.ConsumeString(info)
					if k < 0 {
						break
					}
					info = info[k:]
					switch sn {
					case 2:
						it.Name = s
					case 6:
						it.Price = s
					case 13:
						it.Param = s
					case 15:
						it.RechargeID = s
					}
				default:
					k := protowire.ConsumeFieldValue(sn, st, info)
					if k < 0 {
						break
					}
					info = info[k:]
				}
			}
			if it.ID > 0 {
				out = append(out, it)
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

// BuyBackendMallFreeAndJade queries 20808 (S_SYSTEM_BACKEND_MALL_CONFIG) for a permanent system's
// shopType (e.g. 97 = MALL_TYPE_WAR_SEASON) and buys all Free + Tiên Ngọc (100000=N) rows via
// 20601 (S_MALL_BUY_GOODS), strictly blocking all real-money recharge packs.
func (p *Player) BuyBackendMallFreeAndJade(shopType, model int32) (freeBought, jadeBought, rowsScanned int) {
	seen := map[int32]bool{}
	var items []backendMallItem
	modelsToTry := []int32{model}
	if model != 0 {
		modelsToTry = append(modelsToTry, 0)
	}
	for _, mdl := range modelsToTry {
		raw, err := p.phase2RoundTrip(SYSTEM_BACKEND_MALL_CMD, SERVER_SYSTEM_BACKEND_MALL, wsReqBackendMall(shopType, mdl), 4*time.Second)
		if err != nil {
			continue
		}
		for _, it := range parseBackendMallResp(raw) {
			if !seen[it.ID] {
				seen[it.ID] = true
				items = append(items, it)
			}
		}
	}
	rowsScanned = len(items)
	for _, it := range items {
		// Strictly block real-money recharge rows!
		if strings.TrimSpace(it.RechargeID) != "" && strings.TrimSpace(it.RechargeID) != "0" {
			continue
		}
		if strings.TrimSpace(it.Param)!=""&&strings.TrimSpace(it.Param)!="0" {
			continue
		}
		price := strings.TrimSpace(it.Price)
		isFree := price == "" || price == "0" || strings.HasSuffix(price, "=0")
		isJade := false
		if !isFree && strings.HasPrefix(price, "100000=") {
			if n, err := strconv.Atoi(strings.TrimPrefix(price, "100000=")); err == nil && n > 0 {
				isJade = true
			}
		}
		if !p.policy().allows(price)||(!isFree && !isJade) {
			continue
		}
		lim := int(it.BuyLimit)
		if lim <= 0 {
			lim = 1
		}
		if lim > 20 {
			lim = 20
		}
		for i := 0; i < lim; i++ {
			var ret int32 = -1
			for attempt := 0; attempt < 2; attempt++ {
				raw, err := p.phase2RoundTrip(MALL_BUY_GOODS_CMD, SERVER_MALL_BUY_GOODS, wsReqMallBuyGoods(it.ID, 1), 3*time.Second)
				if err != nil {
					break
				}
				r, _ := tylooExtractFieldBytes(raw, 1)
				ret = int32(r)
				if ret == 30 && attempt == 0 {
					time.Sleep(1300 * time.Millisecond)
					continue
				}
				break
			}
			if ret != 0 {
				break
			}
			if isFree {
				freeBought++
			} else {
				jadeBought++
			}
			time.Sleep(350 * time.Millisecond)
		}
	}
	return freeBought, jadeBought, rowsScanned
}

// WarSeasonBuyJadeAndFreePacks buys all Free & Tiên Ngọc packs in Gói Chiến Trường
// via 20808 (S_SYSTEM_BACKEND_MALL_CONFIG, shopType=97) + 20601 (S_MALL_BUY_GOODS),
// plus 21005 fallback if an ActList entry exists.
func (p *Player) WarSeasonBuyJadeAndFreePacks() string {
	snap := p.WarSeasonSnapshotOf()
	freeB, jadeB, scanned := p.BuyBackendMallFreeAndJade(mallTypeWarSeason, snap.Model)
	extraB, extraC := 0, 0
	if aid, ok := p.activeIDForType(wsActivityType); ok && aid > 0 {
		extraB, extraC = p.phase2RunGeneric21003(wsActivityType, aid)
	}
	return fmt.Sprintf("Gói Chiến Trường (Mall #97 · %d gói): mua %d gói Free + %d gói Tiên Ngọc (20601) · shop21005 %d/mốc %d",
		scanned, freeB, jadeB, extraB, extraC)
}

// WarSeasonClaimManorBonus quick-claims accumulated manor resources (217508).
func (p *Player) WarSeasonClaimManorBonus() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	_, _ = p.phase2RoundTrip(WS_MANOR_BONUS_CMD, SERVER_WS_MANOR_BONUS, wsReqGroupID(gid), 4*time.Second)
	return "Đã Nhận nhanh thưởng Lãnh địa (217508)"
}

// WarSeasonOpenUnionChests fetches all pending union chests (217532) and opens them all (217534).
func (p *Player) WarSeasonOpenUnionChests() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	raw, err := p.phase2RoundTrip(WS_GIFT_INFO_CMD, SERVER_WS_GIFT_INFO, wsReqGroupID(gid), 4*time.Second)
	if err != nil {
		return "Mở Rương Bang: timeout"
	}
	var ids []int32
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
				if sn == 3 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					if v > 0 {
						ids = append(ids, int32(v))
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
	if len(ids) == 0 {
		return "Hiện không có Rương Bang nào chờ mở"
	}
	_, _ = p.phase2RoundTrip(WS_GET_GIFT_CMD, SERVER_WS_GET_GIFT, wsReqGetGiftList(gid, ids), 4*time.Second)
	return fmt.Sprintf("Đã nhận & mở %d Rương Bang (217534)", len(ids))
}

// WarSeasonDispatchBodies sends selected clones (0=Nguyên Thể, 1=Dương Thần, 2=Âm Thần)
// via 217518 with exact H5 client dispatchType values:
//   - 0 = Attack / Board Siege Car (Công thành / Lên Xe Công Thành)
//   - 1 = Recall clone back to home city (Triệu hồi về thành, cityId=0)
//   - 2 = Capture Manor (Chiếm Lãnh Địa, cityId=manorId)
//   - 3 = Assist Defend (Trợ thủ / Hỗ trợ phòng thủ)
func (p *Player) WarSeasonDispatchBodies(cityID, dispatchType int32, bodies []int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường Thượng Cổ chưa mở"
	}
	snap := p.WarSeasonSnapshotOf()
	if dispatchType == 1 {
		// Recall always sends cityId=0 per remoteWarSeason.js backBtn
		cityID = 0
	} else {
		if cityID <= 0 {
			if snap.MarkedCityID > 0 {
				cityID = snap.MarkedCityID
			} else if len(snap.FightCities) > 0 {
				cityID = snap.FightCities[0]
			} else if len(snap.OwnedCities) > 0 {
				cityID = snap.OwnedCities[0]
			}
		}
		if cityID <= 0 {
			return "Chưa chọn thành mục tiêu (hãy bấm 🔄 Đồng bộ trước)"
		}
	}
	if len(bodies) == 0 {
		bodies = []int32{0, 1, 2}
	}
	if dispatchType < 0 || dispatchType > 3 {
		dispatchType = 0
	}
	names := map[int32]string{0: "Nguyên Thể", 1: "Dương Thần", 2: "Âm Thần"}
	modeLbl := map[int32]string{
		0: "Công thành / Lên Xe Công Thành",
		1: "Triệu hồi về thành",
		2: "Chiếm Lãnh Địa",
		3: "Trợ thủ / Hỗ trợ phòng thủ",
	}[dispatchType]
	var picked []string
	for _, bIdx := range bodies {
		if bIdx < 0 || bIdx > 2 {
			continue
		}
		p.write(pack.Pack(WS_TO_FIGHT_CMD, wsReqToFight(gid, int64(p.UID), bIdx, cityID, dispatchType), p.UID))
		picked = append(picked, names[bIdx])
		time.Sleep(130 * time.Millisecond)
	}
	if dispatchType == 1 {
		return fmt.Sprintf("Đã triệu hồi [%s] về thành", strings.Join(picked, ", "))
	}
	return fmt.Sprintf("Đã cử [%s] → %s tại Thành #%d", strings.Join(picked, ", "), modeLbl, cityID)
}

// WarSeasonDeclareWar declares war on an adjacent target city (Commander/Leader only, 217515).
func (p *Player) WarSeasonDeclareWar(cityID int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường Thượng Cổ chưa mở"
	}
	if cityID <= 0 {
		return "Chưa nhập mã Thành cần tuyên chiến"
	}
	raw, err := p.phase2RoundTrip(WS_DECLARE_WAR_CMD, SERVER_WS_DECLARE_WAR, wsReqGroupInt32(gid, 2, cityID), 4*time.Second)
	if err != nil {
		return "Tuyên chiến: timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	if ret != 0 {
		return fmt.Sprintf("Tuyên chiến Thành #%d: từ chối (ret=%d — cần quyền Chỉ Huy, liền kề & đủ Thái Sơ Cổ Lệnh)", cityID, ret)
	}
	return fmt.Sprintf("Đã Tuyên chiến Thành #%d thành công!", cityID)
}

// WarSeasonApproveAllDelegates fetches pending delegate applications (217555) and approves all (217556 status=1).
func (p *Player) WarSeasonApproveAllDelegates() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường Thượng Cổ chưa mở"
	}
	raw, err := p.phase2RoundTrip(WS_APPLY_LIST_CMD, SERVER_WS_APPLY_LIST, wsReqGroupID(gid), 4*time.Second)
	if err != nil {
		return "Tải danh sách Ủy thác: timeout"
	}
	var pids []int64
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
			if pid, _ := tylooExtractFieldBytes(sub, 1); pid > 0 {
				pids = append(pids, int64(pid))
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	if len(pids) == 0 {
		return "Không có đơn xin Ủy thác nào đang chờ duyệt"
	}
	approved := 0
	for _, pid := range pids {
		req := wsReqGroupID(gid)
		req = pwVarintField(req, 2, 1)           // status = 1 (approve)
		req = pwVarintField(req, 3, uint64(pid)) // targetPlayerId
		if sRaw, err := p.phase2RoundTrip(WS_APPLY_SET_CMD, SERVER_WS_APPLY_SET, req, 3*time.Second); err == nil {
			if ret, _ := tylooExtractFieldBytes(sRaw, 1); ret == 0 {
				approved++
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Sprintf("Đã duyệt %d/%d đơn xin Ủy thác", approved, len(pids))
}

// WarSeasonAttackManorLowToHigh iterates union-owned cities from lowest tier to highest tier
// and dispatches selected clones to capture unoccupied manors (217518 dispatchType=2) up to 24/24.
func (p *Player) WarSeasonAttackManorLowToHigh(bodies []int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	_ = p.WarSeasonSync()
	snap := p.WarSeasonSnapshotOf()
	if snap.ManorCount >= 24 {
		return fmt.Sprintf("Đã đủ %d/24 Lãnh địa — không cần đánh thêm", snap.ManorCount)
	}
	cities := append([]int32(nil), snap.OwnedCities...)
	if len(cities) == 0 && snap.CurCityID > 0 {
		cities = []int32{snap.CurCityID}
	}
	if len(cities) == 0 {
		return "Chưa có danh sách thành bang sở hữu để tấn công Lãnh địa"
	}
	// Dedupe & sort ascending so lower-tier outer cities (11xxx, 12xxx...) are attacked first.
	seenCity := map[int32]bool{}
	var uniqCities []int32
	for _, c := range cities {
		if c > 0 && !seenCity[c] {
			seenCity[c] = true
			uniqCities = append(uniqCities, c)
		}
	}
	sort.Slice(uniqCities, func(i, j int) bool { return uniqCities[i] < uniqCities[j] })

	held := map[int32]bool{}
	for _, mid := range snap.ManorIDs {
		held[mid] = true
	}
	if len(bodies) == 0 {
		bodies = []int32{0, 1, 2}
	}

	sent, succeeded := 0, 0
	lastRet := int32(0)
	maxNeed := 24 - snap.ManorCount
	if maxNeed < 1 {
		maxNeed = 1
	}
	bCursor := 0
	for _, cid := range uniqCities {
		if succeeded >= maxNeed || sent >= 24 {
			break
		}
		for slot := int32(0); slot < 3; slot++ {
			if succeeded >= maxNeed || sent >= 24 {
				break
			}
			mid := cid*100 + slot
			if held[mid] {
				continue
			}
			bIdx := bodies[bCursor%len(bodies)]
			bCursor++
			raw, err := p.phase2RoundTrip(WS_TO_FIGHT_CMD, SERVER_WS_TO_FIGHT, wsReqToFight(gid, int64(p.UID), bIdx, mid, 2), 3*time.Second)
			sent++
			if err == nil {
				ret, _ := tylooExtractFieldBytes(raw, 1)
				lastRet = int32(ret)
				if ret == 0 {
					succeeded++
					held[mid] = true
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	// If manorId (cid*100+slot) returned non-zero on all tries, try cid directly once as fallback.
	if succeeded == 0 && len(uniqCities) > 0 {
		for i := 0; i < len(uniqCities) && i < 3; i++ {
			bIdx := bodies[i%len(bodies)]
			raw, err := p.phase2RoundTrip(WS_TO_FIGHT_CMD, SERVER_WS_TO_FIGHT, wsReqToFight(gid, int64(p.UID), bIdx, uniqCities[i], 2), 3*time.Second)
			sent++
			if err == nil {
				ret, _ := tylooExtractFieldBytes(raw, 1)
				lastRet = int32(ret)
				if ret == 0 {
					succeeded++
				}
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	return fmt.Sprintf("Lãnh địa thấp → cao (%d thành bang, đang giữ %d/24): gửi %d lượt, thành công %d (lastRet=%d)",
		len(uniqCities), snap.ManorCount, sent, succeeded, lastRet)
}

// WarSeasonSyncBodyStats syncs all 3 clones (Nguyên Thể, Dương Thần, Âm Thần) via 217576.
func (p *Player) WarSeasonSyncBodyStats() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	for idx := int32(0); idx < 3; idx++ {
		_, _ = p.phase2RoundTrip(WS_UPDATE_LOCK_CMD, SERVER_WS_UPDATE_LOCK, wsReqGroupInt32(gid, 2, idx), 3*time.Second)
		time.Sleep(120 * time.Millisecond)
	}
	return "Đã đồng bộ thuộc tính 3 Phân Thân (Nguyên Thể, Dương Thần, Âm Thần)"
}

func (p *Player) WarSeasonClaimAllWelfare() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	reqG := wsReqGroupID(gid)
	_, _ = p.phase2RoundTrip(WS_SIGN_CMD, SERVER_WS_SIGN, reqG, 3*time.Second)
	_, _ = p.phase2RoundTrip(WS_WORSHIP_CMD, SERVER_WS_WORSHIP, reqG, 3*time.Second)
	_, _ = p.phase2RoundTrip(WS_WORSHIP_TITLE_CMD, SERVER_WS_WORSHIP_TITLE, reqG, 3*time.Second)
	_, _ = p.phase2RoundTrip(WS_MANOR_BONUS_CMD, SERVER_WS_MANOR_BONUS, reqG, 3*time.Second)

	for lv := int32(2); lv <= 15; lv++ {
		p.write(pack.Pack(WS_PRIVILEGE_RWD_CMD, wsReqGroupInt32(gid, 2, lv), p.UID))
	}

	tasksClaimed := 0
	for _, tType := range []int32{1, 2, 3} {
		if raw, err := p.phase2RoundTrip(WS_TASK_INFO_CMD, SERVER_WS_TASK_INFO, wsReqGroupInt32(gid, 2, tType), 3*time.Second); err == nil {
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
							} else if sn == 3 {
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
						p.write(pack.Pack(WS_TASK_REWARD_CMD, wsReqGroupInt32(gid, 2, cid), p.UID))
						tasksClaimed++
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
	}

	_, _ = p.phase2RoundTrip(WS_ACTIVE_TASK_CMD, SERVER_WS_ACTIVE_TASK, reqG, 3*time.Second)

	// Buy all Free & Jade packs (Backend Mall + 21003 Shop) BEFORE opening union chests.
	freeB, jadeB, _ := p.BuyBackendMallFreeAndJade(mallTypeWarSeason, p.WarSeasonSnapshotOf().Model)
	shopB, condC := freeB+jadeB, 0
	if aid, ok := p.activeIDForType(wsActivityType); ok && aid > 0 {
		sb, cc := p.phase2RunGeneric21003(wsActivityType, aid)
		shopB += sb
		condC += cc
	}

	giftsOpened := 0
	if raw, err := p.phase2RoundTrip(WS_GIFT_INFO_CMD, SERVER_WS_GIFT_INFO, reqG, 3*time.Second); err == nil {
		var ids []int32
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
					if sn == 3 && styp == protowire.VarintType {
						v, k := protowire.ConsumeVarint(sub)
						if k < 0 {
							break
						}
						if v > 0 {
							ids = append(ids, int32(v))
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
		if len(ids) > 0 {
			_, _ = p.phase2RoundTrip(WS_GET_GIFT_CMD, SERVER_WS_GET_GIFT, wsReqGetGiftList(gid, ids), 4*time.Second)
			giftsOpened = len(ids)
		}
	}

	msg := fmt.Sprintf("Điểm danh + tế lễ + nhận Lãnh địa + %d NV bang + mua %d gói Free/Ngọc + %d mốc + mở %d rương bang", tasksClaimed, shopB, condC, giftsOpened)
	p.phase2SetStatus(wsActivityType, msg)
	return msg
}

func wsParseChallengeResp(raw []byte) (ret int32, isWin bool, maxPass int32, challengeTimes int32) {
	b := raw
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
			ret = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			isWin = v != 0
			b = b[m:]
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			if int32(v) > maxPass {
				maxPass = int32(v)
			}
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			pk, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			for len(pk) > 0 {
				v, pn := protowire.ConsumeVarint(pk)
				if pn < 0 {
					break
				}
				if int32(v) > maxPass {
					maxPass = int32(v)
				}
				pk = pk[pn:]
			}
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			challengeTimes = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	return
}

func (p *Player) WarSeasonQuickChallenge(useItem bool, maxRuns int) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	snap := p.WarSeasonSnapshotOf()
	stage := snap.MaxPassStage
	if stage <= 0 {
		stage = 1
	}
	if maxRuns <= 0 || maxRuns > 20 {
		maxRuns = 10
	}

	pushed := 0
	// Helper: call 217538 with ret=30 rate-limit pacing & retry (server enforces ~1.1s pacing).
	callChallenge := func(lv int32, itemCost, quick bool) (int32, bool, int32, int32, error) {
		for attempt := 0; attempt < 3; attempt++ {
			raw, err := p.phase2RoundTrip(WS_CHALLENGE_CMD, SERVER_WS_CHALLENGE,
				wsReqChallenge(gid, lv, itemCost, quick, 0), 4*time.Second)
			if err != nil {
				return -1, false, 0, 0, err
			}
			ret, isWin, mp, ct := wsParseChallengeResp(raw)
			if ret == 30 && attempt < 2 {
				time.Sleep(1350 * time.Millisecond)
				continue
			}
			return ret, isWin, mp, ct, nil
		}
		return 30, false, 0, 0, nil
	}

	// When running free mode (!useItem), first push next unpassed Boss stages (stage+1, isQuick=false, isItemCost=false)
	// strictly WITHOUT using Chuông 105165.
	if !useItem {
		nextStage := stage + 1
		if snap.MaxPassStage <= 0 {
			nextStage = 1
		}
		for tries := 0; tries < 10; tries++ {
			ret, isWin, mp, _, err := callChallenge(nextStage, false, false)
			if err != nil {
				break
			}
			if mp > stage {
				stage = mp
			}
			if ret != 0 {
				break
			}
			if isWin {
				pushed++
				if nextStage > stage {
					stage = nextStage
				}
				nextStage = stage + 1
				time.Sleep(1150 * time.Millisecond)
				continue
			}
			// Lost at nextStage -> stop pushing and sweep the highest passed stage.
			break
		}
		time.Sleep(1150 * time.Millisecond)
	}

	done := 0
	lastRet := int32(0)
	for i := 0; i < maxRuns; i++ {
		ret, _, mp, _, err := callChallenge(stage, useItem, true)
		if err != nil {
			break
		}
		lastRet = ret
		if mp > stage {
			stage = mp
		}
		if ret != 0 {
			break
		}
		done++
		time.Sleep(1150 * time.Millisecond)
	}
	st := p.wsEnsure()
	st.mu.Lock()
	if stage > st.snap.MaxPassStage {
		st.snap.MaxPassStage = stage
	}
	st.mu.Unlock()

	kind := "lượt free, KHÔNG dùng Chuông 105165"
	if useItem {
		kind = "Chuông Dẫn Hồn 105165"
	}
	return fmt.Sprintf("Khiêu chiến +%d ải · Quét nhanh %d lượt ải %d (%s, lastRet=%d)", pushed, done, stage, kind, lastRet)
}

func (p *Player) WarSeasonDonate(donateNum int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	if donateNum <= 0 {
		donateNum = 1
	}
	_, _ = p.phase2RoundTrip(WS_DONATE_CMD, SERVER_WS_DONATE, wsReqGroupInt32(gid, 2, donateNum), 3*time.Second)
	return fmt.Sprintf("Đã đóng góp ×%d nguyên liệu (105166) cho Bang", donateNum)
}

func (p *Player) WarSeasonSendGiftBox(boxID, count int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	if count <= 0 {
		count = 1
	}
	_, _ = p.phase2RoundTrip(WS_SEND_GIFT_CMD, SERVER_WS_SEND_GIFT, wsReqSendGift(gid, boxID, count), 3*time.Second)
	lbl := "Quà Tặng Hiếm (105176)"
	if boxID == wsItemGiftHigh {
		lbl = "Quà Tặng Chí Tôn (105175)"
	}
	return fmt.Sprintf("Đã phát ×%d %s (khung 18:30–22:00)", count, lbl)
}

func (p *Player) WarSeasonActivateStrategy(strategyID, targetCityID int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	_, _ = p.phase2RoundTrip(WS_ACTIVATE_STRAT_CMD, SERVER_WS_ACTIVATE_STRAT, wsReqActivateStrategy(gid, strategyID, targetCityID), 4*time.Second)
	return fmt.Sprintf("Đã phát động Mưu Kế #%d (khung 12:00–18:00)", strategyID)
}

func (p *Player) WarSeasonSetDelegate(enable bool) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	isCancel := int32(0)
	if !enable {
		isCancel = 1
	}
	_, _ = p.phase2RoundTrip(WS_APPLY_AUTO_CMD, SERVER_WS_APPLY_AUTO, wsReqGroupInt32(gid, 2, isCancel), 3*time.Second)
	if enable {
		return "Đã gửi Yêu cầu Ủy thác cho Chỉ Huy bang (217554)"
	}
	return "Đã hủy Ủy thác (217554)"
}

func (p *Player) WarSeasonApplyAutoRevive(open bool, freeCount, propCount int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	_, _ = p.phase2RoundTrip(WS_SET_REVIVE_OPT_CMD, SERVER_WS_SET_REVIVE_OPT,
		wsReqSetAutoRevive(gid, int64(p.UID), open, freeCount, propCount), 4*time.Second)
	if open {
		return fmt.Sprintf("Đã bật Tự Hồi Sinh 3 phân thân (free %d/3 + đạo cụ %d/9)", freeCount, propCount)
	}
	return "Đã tắt Tự Hồi Sinh phân thân"
}

func (p *Player) WarSeasonReviveDeadBodies(useItem bool) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	rType := int32(1)
	if useItem {
		rType = 2
	}
	for bIdx := int32(0); bIdx < 3; bIdx++ {
		p.write(pack.Pack(WS_REVIVE_CMD, wsReqRevive(gid, int64(p.UID), bIdx, rType), p.UID))
		time.Sleep(120 * time.Millisecond)
	}
	if useItem {
		return "Đã gửi lệnh hồi sinh phân thân bằng đạo cụ 105164"
	}
	return "Đã gửi lệnh hồi sinh miễn phí phân thân"
}

func (p *Player) WarSeasonMoveOrFight(cityID int32, fight bool, bodyIdx int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	snap := p.WarSeasonSnapshotOf()
	if cityID <= 0 {
		if fight && snap.MarkedCityID > 0 {
			cityID = snap.MarkedCityID
		} else if len(snap.OwnedCities) > 0 {
			cityID = snap.OwnedCities[0]
		} else if snap.MainCityID > 0 {
			cityID = snap.MainCityID
		}
	}
	if cityID <= 0 {
		return "Chưa chọn thành (hãy bấm 🔄 Đồng bộ để lấy danh sách thành đang sở hữu)"
	}
	if !fight {
		_, _ = p.phase2RoundTrip(WS_CITY_MOVE_CMD, SERVER_WS_CITY_MOVE, wsReqGroupInt32(gid, 2, cityID), 4*time.Second)
		return fmt.Sprintf("Đã gửi lệnh Dời thành đến Thành #%d (217514)", cityID)
	}
	bodies := []int32{0, 1, 2}
	if bodyIdx >= 0 && bodyIdx <= 2 {
		bodies = []int32{bodyIdx}
	}
	for _, bIdx := range bodies {
		p.write(pack.Pack(WS_TO_FIGHT_CMD, wsReqToFight(gid, int64(p.UID), bIdx, cityID, 1), p.UID))
		time.Sleep(120 * time.Millisecond)
	}
	return fmt.Sprintf("Đã xuất chiến %d phân thân tới Thành #%d (217518)", len(bodies), cityID)
}

func (p *Player) WarSeasonAttackManor(cityID int32, bodyIdx int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	snap := p.WarSeasonSnapshotOf()
	if cityID <= 0 {
		if len(snap.OwnedCities) > 0 {
			cityID = snap.OwnedCities[len(snap.OwnedCities)-1]
		} else if snap.CurCityID > 0 {
			cityID = snap.CurCityID
		}
	}
	if cityID <= 0 {
		return "Chưa có thành bang sở hữu để tấn công Lãnh địa (hãy bấm 🔄 Đồng bộ trước)"
	}
	bodies := []int32{0, 1, 2}
	if bodyIdx >= 0 && bodyIdx <= 2 {
		bodies = []int32{bodyIdx}
	}
	for _, bIdx := range bodies {
		p.write(pack.Pack(WS_TO_FIGHT_CMD, wsReqToFight(gid, int64(p.UID), bIdx, cityID, 2), p.UID))
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Sprintf("Đã cử %d phân thân tấn công Lãnh địa quanh Thành #%d (217518)", len(bodies), cityID)
}

func (p *Player) WarSeasonGiveUpManor(manorID int32) string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	if manorID <= 0 {
		snap := p.WarSeasonSnapshotOf()
		if len(snap.ManorIDs) > 0 {
			manorID = snap.ManorIDs[0]
		}
	}
	if manorID <= 0 {
		return "Chưa có ID Lãnh địa để từ bỏ (hãy bấm 🔄 Đồng bộ)"
	}
	_, _ = p.phase2RoundTrip(WS_GIVE_UP_MANOR_CMD, SERVER_WS_GIVE_UP_MANOR, wsReqGroupInt32(gid, 2, manorID), 4*time.Second)
	return fmt.Sprintf("Đã từ bỏ Lãnh địa #%d (217509)", manorID)
}

func (p *Player) WarSeasonEnterGhostCity() string {
	gid, ok := p.warSeasonGroupID()
	if !ok {
		return "Chiến Trường (175) chưa mở"
	}
	_, _ = p.phase2RoundTrip(WS_ENTER_GHOST_CMD, SERVER_WS_ENTER_GHOST, wsReqEnterGhostCity(gid, []int32{0, 1, 2}), 4*time.Second)
	return "Đã đưa 3 phân thân tiến vào Điện Diêm La / Tu La Thành (217608)"
}

func (p *Player) WarSeasonExchangeTicket(num int32) string {
	if _, ok := p.warSeasonGroupID(); !ok {
		return "Chiến Trường (175) chưa mở"
	}
	if num <= 0 {
		num = 1
	}
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(num))
	_, _ = p.phase2RoundTrip(WS_EXCHANGE_TICKET_CMD, SERVER_WS_EXCHANGE_TICKET, b, 3*time.Second)
	return fmt.Sprintf("Đã đổi ×%d Lệnh Tuyên Chiến (217540)", num)
}

// ---- Web Handler for /ev/chientruong ---------------------------------------

func (t *TeleBot) webWarSeasonPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webWarSeasonAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/chientruong", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, wsActivityType, 0)
	cfg := defaultWarSeasonConfig()
	if len(accs) > 0 {
		accs[0].LoadEventConfig("chientruong", &cfg)
	}
	type row struct {
		U      model.User
		Online bool
		AutoOn bool
		Snap   WarSeasonSnapshot
	}
	var rows []row
	onN, auN := 0, 0
	ownedSet := map[int32]bool{}
	fightSet := map[int32]bool{}
	manorSet := map[int32]bool{}
	var ownedCities, fightCities, manorIDs []int32
	for _, a := range accs {
		var snap WarSeasonSnapshot
		online := false
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					online = true
					onN++
					snap = pl.WarSeasonSnapshotOf()
					if snap.Active {
						open = true
						if win == "" || win == "Chưa mở" {
							win = fmt.Sprintf("Đang diễn ra (Group #%d)", snap.GroupID)
						}
					}
					for _, cid := range snap.OwnedCities {
						if cid > 0 && !ownedSet[cid] {
							ownedSet[cid] = true
							ownedCities = append(ownedCities, cid)
						}
					}
					for _, cid := range snap.FightCities {
						if cid > 0 && !fightSet[cid] {
							fightSet[cid] = true
							fightCities = append(fightCities, cid)
						}
					}
					for _, mid := range snap.ManorIDs {
						if mid > 0 && !manorSet[mid] {
							manorSet[mid] = true
							manorIDs = append(manorIDs, mid)
						}
					}
				}
			}
		}
		if a.AutoWarSeason {
			auN++
		}
		rows = append(rows, row{U: a, Online: online, AutoOn: a.AutoWarSeason, Snap: snap})
	}
	t.webRender(w, r, "ev_warseason", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Cfg": cfg, "Rows": rows,
		"OnlineN": onN, "AutoN": auN, "TotalN": len(rows),
		"OwnedCities": ownedCities, "FightCities": fightCities, "ManorIDs": manorIDs,
	})
}

func (t *TeleBot) webWarSeasonAction(r *http.Request, chatID int64, leaderID string) string {
	d := t.ydb.GetDB()
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	cnt, _ := strconv.Atoi(r.FormValue("count"))
	if cnt <= 0 {
		cnt = 1
	}
	cityID, _ := strconv.Atoi(r.FormValue("city_id"))
	manorID, _ := strconv.Atoi(r.FormValue("manor_id"))
	stratID, _ := strconv.Atoi(r.FormValue("strategy_id"))
	dispatchType, _ := strconv.Atoi(r.FormValue("dispatch_type"))
	if dispatchType < 0 || dispatchType > 3 {
		dispatchType = 0
	}
	_ = r.ParseForm()
	var selectedBodies []int32
	for _, s := range r.Form["bodies"] {
		if bv, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && bv >= 0 && bv <= 2 {
			selectedBodies = append(selectedBodies, int32(bv))
		}
	}
	bodyIdx := int32(-1)
	if len(selectedBodies) == 1 {
		bodyIdx = selectedBodies[0]
	} else if bs := strings.TrimSpace(r.FormValue("body_index")); bs != "" {
		if bv, err := strconv.Atoi(bs); err == nil {
			bodyIdx = int32(bv)
			if bv >= 0 && bv <= 2 {
				selectedBodies = []int32{int32(bv)}
			}
		}
	}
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Chiến Trường): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}
	switch act {
	case "save_strategy_all":
		freeNum, _ := strconv.Atoi(r.FormValue("auto_revive_free_num"))
		if freeNum < 0 {
			freeNum = 0
		}
		if freeNum > 3 {
			freeNum = 3
		}
		propNum, _ := strconv.Atoi(r.FormValue("auto_revive_prop_num"))
		if propNum < 0 {
			propNum = 0
		}
		if propNum > 9 {
			propNum = 9
		}
		tCity, _ := strconv.Atoi(r.FormValue("target_city_id"))
		cfg := WarSeasonConfig{
			AutoSignWorship:    r.FormValue("auto_sign_worship") == "on",
			AutoManorBonus:     r.FormValue("auto_manor_bonus") == "on",
			AutoAttackManor:    r.FormValue("auto_attack_manor") == "on",
			AutoUnionTasksGift: r.FormValue("auto_union_tasks_gift") == "on",
			AutoChallengeFree:  r.FormValue("auto_challenge_free") == "on",
			UseChallengeItem:   false,
			AutoSyncBodyStats:  r.FormValue("auto_sync_body_stats") == "on",
			AutoDonate:         r.FormValue("auto_donate") == "on",
			AutoApplyDelegate:  r.FormValue("auto_apply_delegate") == "on",
			AutoReviveOpen:     r.FormValue("auto_revive_open") == "on",
			AutoReviveFreeNum:  int32(freeNum),
			AutoRevivePropNum:  int32(propNum),
			TargetCityID:       int32(tCity),
			BuyJadePacks:       r.FormValue("buy_jade_packs") == "on",
		}
		for i := range accs {
			accs[i].SaveEventConfig("chientruong", cfg)
			accs[i].SetEventFlag("chientruong", func(f *model.EventFlag) { f.UseItem = false })
			_ = model.CreateUser(d, &accs[i])
		}
		return fmt.Sprintf("Đã lưu cài đặt Auto Chiến Trường cho %d tài khoản", len(accs))
	case "toggle_all_on", "toggle_all_off":
		on := act == "toggle_all_on"
		for i := range accs {
			t.setEventToggleForAccount("chientruong", &accs[i], on)
		}
		return "Đã cập nhật Auto Chiến Trường cho tất cả tài khoản"
	case "toggle_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		t.setEventToggleForAccount("chientruong", a, r.FormValue("on") == "1")
		return "Đã cập nhật Auto Chiến Trường cho " + a.Username
	case "sync_all":
		return forAll("đồng bộ Chiến Trường", func(p *Player) string { return p.WarSeasonSync() })
	case "missions_all":
		return forAll("làm nhiệm vụ & nhận thành tựu Chiến Trường", func(p *Player) string { return p.DoEventDailyMissions(wsActivityType) })
	case "sign_all":
		return forAll("điểm danh Bang", func(p *Player) string { return p.WarSeasonSignIn() })
	case "buy_packs_all":
		return forAll("mua gói Miễn phí + Tiên Ngọc", func(p *Player) string { return p.WarSeasonBuyJadeAndFreePacks() })
	case "manor_bonus_all":
		return forAll("nhận thưởng Lãnh địa", func(p *Player) string { return p.WarSeasonClaimManorBonus() })
	case "open_chests_all":
		return forAll("nhận & mở hết Rương Bang", func(p *Player) string { return p.WarSeasonOpenUnionChests() })
	case "attack_manor_asc_all":
		return forAll("tấn công Lãnh địa từ thấp → cao", func(p *Player) string { return p.WarSeasonAttackManorLowToHigh(selectedBodies) })
	case "dispatch_all":
		return forAll(fmt.Sprintf("xuất chiến Thành #%d", cityID), func(p *Player) string {
			return p.WarSeasonDispatchBodies(int32(cityID), int32(dispatchType), selectedBodies)
		})
	case "sync_body_all":
		return forAll("đồng bộ thuộc tính 3 Phân Thân", func(p *Player) string { return p.WarSeasonSyncBodyStats() })
	case "welfare_all":
		return forAll("điểm danh + nhận nhanh Lãnh địa + NV + quà bang", func(p *Player) string { return p.WarSeasonClaimAllWelfare() })
	case "challenge_free_all":
		return forAll("quét nhanh Khiêu chiến mùa (10 lượt free)", func(p *Player) string { return p.WarSeasonQuickChallenge(false, 10) })
	case "challenge_item_all":
		return forAll(fmt.Sprintf("dùng ×%d Chuông Dẫn Hồn quét Boss Mùa", cnt), func(p *Player) string { return p.WarSeasonQuickChallenge(true, cnt) })
	case "donate_all":
		return forAll(fmt.Sprintf("đóng góp ×%d nguyên liệu Bang", cnt), func(p *Player) string { return p.WarSeasonDonate(int32(cnt)) })
	case "send_gift_normal_all":
		return forAll(fmt.Sprintf("phát ×%d Rương Hiếm Bang", cnt), func(p *Player) string { return p.WarSeasonSendGiftBox(wsItemGiftNormal, int32(cnt)) })
	case "send_gift_high_all":
		return forAll(fmt.Sprintf("phát ×%d Rương Chí Tôn Bang", cnt), func(p *Player) string { return p.WarSeasonSendGiftBox(wsItemGiftHigh, int32(cnt)) })
	case "activate_strategy_all":
		return forAll(fmt.Sprintf("phát động Mưu Kế #%d", stratID), func(p *Player) string { return p.WarSeasonActivateStrategy(int32(stratID), int32(cityID)) })
	case "delegate_on_all":
		return forAll("xin Ủy thác cho Chỉ Huy", func(p *Player) string { return p.WarSeasonSetDelegate(true) })
	case "delegate_off_all":
		return forAll("hủy Ủy thác", func(p *Player) string { return p.WarSeasonSetDelegate(false) })
	case "revive_free_all":
		return forAll("hồi sinh miễn phí 3 phân thân", func(p *Player) string { return p.WarSeasonReviveDeadBodies(false) })
	case "revive_item_all":
		return forAll("hồi sinh 3 phân thân bằng Tỉnh Hồn Cổ Đan", func(p *Player) string { return p.WarSeasonReviveDeadBodies(true) })
	case "declare_war_all":
		return forAll(fmt.Sprintf("tuyên chiến Thành #%d (Chỉ Huy)", cityID), func(p *Player) string { return p.WarSeasonDeclareWar(int32(cityID)) })
	case "approve_delegates_all":
		return forAll("duyệt đơn Ủy thác hàng loạt (Chỉ Huy)", func(p *Player) string { return p.WarSeasonApproveAllDelegates() })
	case "apply_auto_revive_all":
		cfg := defaultWarSeasonConfig()
		if len(accs) > 0 {
			accs[0].LoadEventConfig("chientruong", &cfg)
		}
		return forAll("áp Cài Đặt Tự Hồi Sinh", func(p *Player) string {
			return p.WarSeasonApplyAutoRevive(cfg.AutoReviveOpen, cfg.AutoReviveFreeNum, cfg.AutoRevivePropNum)
		})
	case "move_city_all":
		return forAll(fmt.Sprintf("dời thành #%d", cityID), func(p *Player) string { return p.WarSeasonMoveOrFight(int32(cityID), false, bodyIdx) })
	case "fight_city_all":
		return forAll(fmt.Sprintf("xuất chiến thành #%d", cityID), func(p *Player) string { return p.WarSeasonMoveOrFight(int32(cityID), true, bodyIdx) })
	case "attack_manor_all":
		return forAll(fmt.Sprintf("tấn công Lãnh địa quanh Thành #%d", cityID), func(p *Player) string { return p.WarSeasonAttackManor(int32(cityID), bodyIdx) })
	case "give_up_manor_all":
		return forAll(fmt.Sprintf("từ bỏ Lãnh địa #%d", manorID), func(p *Player) string { return p.WarSeasonGiveUpManor(int32(manorID)) })
	case "ghost_city_all":
		return forAll("vào Điện Diêm La / Tu La Thành", func(p *Player) string { return p.WarSeasonEnterGhostCity() })
	case "exchange_ticket_all":
		return forAll(fmt.Sprintf("đổi ×%d Lệnh Tuyên Chiến", cnt), func(p *Player) string { return p.WarSeasonExchangeTicket(int32(cnt)) })
	case "sync_one", "sign_one", "buy_packs_one", "manor_bonus_one", "open_chests_one", "attack_manor_asc_one", "sync_body_one", "welfare_one", "challenge_free_one", "challenge_item_one", "donate_one", "delegate_on_one", "attack_manor_one", "ghost_city_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		go func() {
			var res string
			switch act {
			case "sync_one":
				res = pl.WarSeasonSync()
			case "sign_one":
				res = pl.WarSeasonSignIn()
			case "buy_packs_one":
				res = pl.WarSeasonBuyJadeAndFreePacks()
			case "manor_bonus_one":
				res = pl.WarSeasonClaimManorBonus()
			case "open_chests_one":
				res = pl.WarSeasonOpenUnionChests()
			case "attack_manor_asc_one":
				res = pl.WarSeasonAttackManorLowToHigh(selectedBodies)
			case "sync_body_one":
				res = pl.WarSeasonSyncBodyStats()
			case "welfare_one":
				res = pl.WarSeasonClaimAllWelfare()
			case "challenge_free_one":
				res = pl.WarSeasonQuickChallenge(false, 10)
			case "challenge_item_one":
				res = pl.WarSeasonQuickChallenge(true, cnt)
			case "donate_one":
				res = pl.WarSeasonDonate(int32(cnt))
			case "delegate_on_one":
				res = pl.WarSeasonSetDelegate(true)
			case "attack_manor_one":
				res = pl.WarSeasonAttackManor(int32(cityID), bodyIdx)
			case "ghost_city_one":
				res = pl.WarSeasonEnterGhostCity()
			}
			t.pushNotify(chatID, a.Username+" (Chiến Trường): "+res)
		}()
		return "Đã gửi lệnh cho " + a.Username + "…"
	}
	return "!!thao tác không hợp lệ"
}
