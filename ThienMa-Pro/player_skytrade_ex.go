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
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
)

// 150 Thương Đồ Tiên Vực (SkyTrade / RunBusiness) — extended protocol verified from
// h5_extracted/beautified/remoteSkyTrade.js & SkyTrade.proto.
const (
	SKY_TRADE_CHALLENGE_LIST_CMD = "000347de" // 215006 -> 3a9e (SkyTradeChallengeListReq)
	SKY_TRADE_CHALLENGE_INFO_CMD = "000347df" // 215007 -> 3a9f (SkyTradeChallengeReq{activityId, unionId})
	SKY_TRADE_PLANT_INFO_CMD     = "000347e4" // 215012 -> 3aa4 (SkyTradeSparInfoReq)
	SKY_TRADE_PLANT_NOTICE_CMD   = "000347e5" // 215013 -> 3aa5 (SkyTradeGetSparPowerReq)
	SKY_TRADE_PLANT_WATER_CMD    = "000347e6" // 215014 -> 3aa6 (SkyTradeGetWelfareReq{activityId, id})
	SKY_TRADE_PLANT_SEND_CMD     = "000347e7" // 215015 -> 3aa7 (SkyTradeSendWelfareReq{activityId, itemId, num})
	SKY_TRADE_USE_ITEM_CMD       = "000347ea" // 215018 -> 3aaa (SkyTradeUseRobItemReq{activityId, useCount})
	SKY_TRADE_BET_DATA_CMD       = "000347ed" // 215021 -> 3aad (SkyTradeGuessDataReq)
	SKY_TRADE_BET_SELECT_CMD     = "000347ee" // 215022 -> 3aae (SkyTradeGuessSelectReq{activityId, unionIdArr})
	SKY_TRADE_BET_REWARD_CMD     = "000347ef" // 215023 -> 3aaf (SkyTradeGuessRewardReq)

	SERVER_SKY_TRADE_CHALLENGE_LIST = "3a9e"
	SERVER_SKY_TRADE_CHALLENGE_INFO = "3a9f"
	SERVER_SKY_TRADE_PLANT_INFO     = "3aa4"
	SERVER_SKY_TRADE_PLANT_NOTICE   = "3aa5"
	SERVER_SKY_TRADE_PLANT_WATER    = "3aa6"
	SERVER_SKY_TRADE_PLANT_SEND     = "3aa7"
	SERVER_SKY_TRADE_USE_ITEM       = "3aaa"
	SERVER_SKY_TRADE_BET_DATA       = "3aad"
	SERVER_SKY_TRADE_BET_SELECT     = "3aae"
	SERVER_SKY_TRADE_BET_REWARD     = "3aaf"

	mallTypeSkyTrade = int32(85) // MALL_TYPE_SKYTRADE
)

type SkyTradeChallengeUnion struct {
	UnionID     int64
	UnionName   string
	MasterName  string
	ServerID    int64
	Score       int64
	Level       int32
	Rank        int32
	ReduceBlood int64
	HasDefeated bool
	ShieldEndMs int64
	Shielded    bool
}

type SkyTradeSnapshot struct {
	Synced       bool
	SourcePort   int32
	TargetPort   int32
	ShipLevel    int32
	Funds        int64
	TotalFame    int32
	FinalFame    int32
	GroupRank    int32
	FreeChalls   int32
	SparExp      int32
	SparCanRecv  bool
	LastSyncStr  string
}

type skyTradeExState struct {
	mu               sync.Mutex
	snap             SkyTradeSnapshot
	challengeUnions  []SkyTradeChallengeUnion
	liquidItemIDs    []int32
	mallCfgs         []*proto.ActivityMallTempMsg
	condCfgs         []*proto.ActivityConditionConfig
}

var skyTradeExStore sync.Map // *Player -> *skyTradeExState

func (p *Player) stEx() *skyTradeExState {
	if v, ok := skyTradeExStore.Load(p); ok {
		return v.(*skyTradeExState)
	}
	c := &skyTradeExState{}
	actual, _ := skyTradeExStore.LoadOrStore(p, c)
	return actual.(*skyTradeExState)
}

func (p *Player) stMergeExtendedConfig(cc *proto.ActivityCommonConfig) {
	if cc == nil {
		return
	}
	var malls []*proto.ActivityMallTempMsg
	for _, mc := range cc.GetMallConfig() {
		if mt := mc.GetMallTempMsg(); mt != nil {
			malls = append(malls, mt)
		}
	}
	var liquidIDs []int32
	for _, pc := range cc.GetParamConfig() {
		if pc.GetParam() == "RUNBUSINESS_ITEM_ENERGY" {
			// Format: "itemId|energy;itemId|energy;..."
			for _, seg := range strings.Split(pc.GetValue(), ";") {
				parts := strings.Split(strings.TrimSpace(seg), "|")
				if len(parts) >= 1 {
					if id, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && id > 0 {
						liquidIDs = append(liquidIDs, int32(id))
					}
				}
			}
		}
	}
	c := p.stEx()
	c.mu.Lock()
	if len(malls) > 0 {
		c.mallCfgs = malls
	}
	if len(cc.GetConditionConfig()) > 0 {
		c.condCfgs = cc.GetConditionConfig()
	}
	if len(liquidIDs) > 0 {
		c.liquidItemIDs = liquidIDs
	}
	c.mu.Unlock()
}

func (p *Player) SkyTradeSnapshotOf() SkyTradeSnapshot {
	c := p.stEx()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

func (p *Player) SkyTradeChallengeUnionsOf() []SkyTradeChallengeUnion {
	c := p.stEx()
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]SkyTradeChallengeUnion(nil), c.challengeUnions...)
}

func decodeSkyTradeChallengeList(raw []byte) (unions []SkyTradeChallengeUnion, free int32) {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var u SkyTradeChallengeUnion
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && styp == protowire.BytesType {
					// SkyTradeUnionBaseMsg: unionId=1, name=3, serverId=4, score=5, masterName=6, level=7
					base, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					for len(base) > 0 {
						bn, btyp, bnn := protowire.ConsumeTag(base)
						if bnn < 0 {
							break
						}
						base = base[bnn:]
						if btyp == protowire.VarintType {
							v, bk := protowire.ConsumeVarint(base)
							if bk < 0 {
								break
							}
							base = base[bk:]
							switch bn {
							case 1:
								u.UnionID = int64(v)
							case 4:
								u.ServerID = int64(v)
							case 5:
								u.Score = int64(v)
							case 7:
								u.Level = int32(v)
							}
						} else if btyp == protowire.BytesType {
							s, bk := protowire.ConsumeString(base)
							if bk < 0 {
								break
							}
							base = base[bk:]
							if bn == 3 {
								u.UnionName = s
							} else if bn == 6 {
								u.MasterName = s
							}
						} else {
							bk := protowire.ConsumeFieldValue(bn, btyp, base)
							if bk < 0 {
								break
							}
							base = base[bk:]
						}
					}
				} else if styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					switch sn {
					case 2:
						u.ReduceBlood = int64(v)
					case 4:
						u.Rank = int32(v)
					case 5:
						u.HasDefeated = v != 0
					case 7:
						u.ShieldEndMs = int64(v)
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if u.UnionID > 0 {
				unions = append(unions, u)
			}
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			free = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	sort.Slice(unions, func(i, j int) bool {
		if unions[i].HasDefeated != unions[j].HasDefeated {
			return !unions[i].HasDefeated
		}
		if unions[i].Rank > 0 && unions[j].Rank > 0 && unions[i].Rank != unions[j].Rank {
			return unions[i].Rank < unions[j].Rank
		}
		return unions[i].Score > unions[j].Score
	})
	nowMs := time.Now().UnixMilli()
	for i := range unions {
		unions[i].Shielded = unions[i].ShieldEndMs > nowMs
	}
	return unions, free
}

// SkyTradeSync refreshes map snapshot (215001), Spar info (215012), and challenge list (215006).
func (p *Player) SkyTradeSync() string {
	aid, ok := p.stActiveActivity()
	if !ok || aid <= 0 {
		return "Thương Đồ Tiên Vực (150) chưa mở"
	}
	c := p.stEx()
	if rsp, err := p.stSnapshot(aid, 5*time.Second); err == nil && rsp != nil {
		pd := rsp.GetPlayerData()
		ship := pd.GetAirshipInfo()
		c.mu.Lock()
		c.snap.Synced = true
		c.snap.SourcePort = ship.GetSourcePort()
		c.snap.TargetPort = ship.GetTargetPort()
		c.snap.ShipLevel = ship.GetLevel()
		c.snap.Funds = pd.GetAvailableFunds()
		c.snap.LastSyncStr = time.Now().In(ictZone).Format("15:04:05")
		c.mu.Unlock()
	}
	if raw, err := p.stRoundTrip(SKY_TRADE_PLANT_INFO_CMD, SERVER_SKY_TRADE_PLANT_INFO, tylooReqActID(aid), 4*time.Second); err == nil {
		b := raw
		var exp, canRecv int32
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
					exp = int32(v)
				} else if num == 4 {
					canRecv = int32(v)
				}
			} else {
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
		c.mu.Lock()
		c.snap.SparExp = exp
		c.snap.SparCanRecv = canRecv == 1
		c.mu.Unlock()
	}
	_ = p.SkyTradeSyncChallengeList()
	s := p.SkyTradeSnapshotOf()
	return fmt.Sprintf("Cảng #%d→#%d · Thuyền Lv.%d · Ngân lượng %d · KC free %d · Linh Thạch %d",
		s.SourcePort, s.TargetPort, s.ShipLevel, s.Funds, s.FreeChalls, s.SparExp)
}

// SkyTradeSyncChallengeList fetches 215006 (SkyTradeChallengeListReq) and caches enemy unions.
func (p *Player) SkyTradeSyncChallengeList() []SkyTradeChallengeUnion {
	aid, ok := p.stActiveActivity()
	if !ok || aid <= 0 {
		return nil
	}
	raw, err := p.stRoundTrip(SKY_TRADE_CHALLENGE_LIST_CMD, SERVER_SKY_TRADE_CHALLENGE_LIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return nil
	}
	unions, free := decodeSkyTradeChallengeList(raw)
	c := p.stEx()
	c.mu.Lock()
	c.challengeUnions = unions
	c.snap.FreeChalls = free
	c.mu.Unlock()
	return unions
}

// SkyTradeAutoLiquid waters/sends all owned liquids (215015), claims all ally liquids (215014 id=0),
// and claims all Thiên Địa Tinh Thạch level rewards (215013).
func (p *Player) SkyTradeAutoLiquid() string {
	aid, ok := p.stActiveActivity()
	if !ok || aid <= 0 {
		return "Thương Đồ Tiên Vực (150) chưa mở"
	}
	c := p.stEx()
	c.mu.Lock()
	items := append([]int32(nil), c.liquidItemIDs...)
	c.mu.Unlock()
	if len(items) == 0 {
		p.activityPull(aid)
		time.Sleep(800 * time.Millisecond)
		c.mu.Lock()
		items = append([]int32(nil), c.liquidItemIDs...)
		c.mu.Unlock()
	}
	sent := 0
	for _, itemID := range items {
		for k := 0; k < 50; k++ {
			raw, err := p.stRoundTrip(SKY_TRADE_PLANT_SEND_CMD, SERVER_SKY_TRADE_PLANT_SEND,
				tylooReqSendWelfare(aid, itemID, 1), 3*time.Second)
			if err != nil {
				break
			}
			ret, _ := tylooExtractFieldBytes(raw, 1)
			if ret != 0 {
				break
			}
			sent++
			time.Sleep(150 * time.Millisecond)
		}
	}
	// Claim all ally liquids in one call: SkyTradeGetWelfareReq{activityId, id=0}
	watered := 0
	if raw, err := p.stRoundTrip(SKY_TRADE_PLANT_WATER_CMD, SERVER_SKY_TRADE_PLANT_WATER, tylooReqGetWelfareAll(aid), 4*time.Second); err == nil {
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
			watered++
		}
	}
	// Claim all Thiên Địa Tinh Thạch level rewards: SkyTradeGetSparPowerReq{activityId}
	claimedSpar := 0
	for i := 0; i < 10; i++ {
		raw, err := p.stRoundTrip(SKY_TRADE_PLANT_NOTICE_CMD, SERVER_SKY_TRADE_PLANT_NOTICE, tylooReqActID(aid), 3*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		claimedSpar++
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Sprintf("Phát %d Tinh Thạch · Nhận Tinh Thạch bang (%d) · Nhận %d mốc lên cấp Tinh Thạch", sent, watered, claimedSpar)
}

// SkyTradeChallengeDrain spends ONLY currently available free challenge attempts (215007)
// against targetUnionID (or auto-picks highest-priority non-defeated, unshielded union when 0) —
// STRICTLY NEVER consumes challenge items (215018).
func (p *Player) SkyTradeChallengeDrain(targetUnionID int64) string {
	aid, ok := p.stActiveActivity()
	if !ok || aid <= 0 {
		return "Thương Đồ Tiên Vực chưa mở"
	}
	unions := p.SkyTradeSyncChallengeList()
	c := p.stEx()
	c.mu.Lock()
	free := c.snap.FreeChalls
	c.mu.Unlock()
	if free <= 0 {
		return "Hết lượt khiêu chiến miễn phí (0 lượt — dùng nút 🎫 nếu muốn nạp lệnh)"
	}
	targetName := ""
	if targetUnionID <= 0 {
		for _, u := range unions {
			if !u.HasDefeated && !u.Shielded {
				targetUnionID = u.UnionID
				targetName = u.UnionName
				break
			}
		}
		if targetUnionID <= 0 {
			for _, u := range unions {
				if !u.HasDefeated {
					targetUnionID = u.UnionID
					targetName = u.UnionName
					break
				}
			}
		}
		if targetUnionID <= 0 && len(unions) > 0 {
			targetUnionID = unions[0].UnionID
			targetName = unions[0].UnionName
		}
	} else {
		for _, u := range unions {
			if u.UnionID == targetUnionID {
				targetName = u.UnionName
				break
			}
		}
	}
	if targetUnionID <= 0 {
		return "Chưa có danh sách bang địch để khiêu chiến (mở 19:00–22:00)"
	}
	lbl := fmt.Sprintf("#%d", targetUnionID)
	if targetName != "" {
		lbl = fmt.Sprintf("%s (#%d)", targetName, targetUnionID)
	}
	hits := 0
	for i := int32(0); i < free && i < 20; i++ {
		raw, err := p.stRoundTrip(SKY_TRADE_CHALLENGE_INFO_CMD, SERVER_SKY_TRADE_CHALLENGE_INFO,
			monoReqActUnion(aid, targetUnionID), 4*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		hits++
		// Respect RUNBUSINESS_FIGHT_CD pacing (~1.2s).
		time.Sleep(1200 * time.Millisecond)
	}
	_ = p.SkyTradeSyncChallengeList()
	return fmt.Sprintf("Đã khiêu chiến %d lượt miễn phí vào bang %s (KHÔNG tiêu lệnh)", hits, lbl)
}

// SkyTradeUseChallengeItem uses exactly `count` SkyTrade challenge tokens via 215018.
func (p *Player) SkyTradeUseChallengeItem(count int32) string {
	aid, ok := p.stActiveActivity()
	if !ok || aid <= 0 {
		return "Thương Đồ Tiên Vực (150) chưa mở"
	}
	if count <= 0 {
		count = 1
	}
	raw, err := p.stRoundTrip(SKY_TRADE_USE_ITEM_CMD, SERVER_SKY_TRADE_USE_ITEM, tylooReqUseItem(aid, count), 4*time.Second)
	if err != nil {
		return "Dùng lệnh khiêu chiến (215018): timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	if ret != 0 {
		return fmt.Sprintf("Dùng ×%d lệnh khiêu chiến: từ chối (ret=%d — có thể hết lệnh)", count, ret)
	}
	_ = p.SkyTradeSyncChallengeList()
	return fmt.Sprintf("Đã dùng ×%d Lệnh Khiêu Chiến Tiên Thương!", count)
}

// SkyTradeUseSpeedItem manually spends `count` Huyền Tinh (215003 SkyTradeAddSpeedReq)
// to accelerate the currently sailing airship (5 min per Huyền Tinh).
// If the ship docks immediately, it automatically claims arrival reward, sells profitable
// cargo, buys the best profitable load, and sets sail for the next leg right away.
func (p *Player) SkyTradeUseSpeedItem(count int32) string {
	aid, ok := p.stActiveActivity()
	if !ok || aid <= 0 {
		return "Thương Đồ Tiên Vực chưa mở"
	}
	if count <= 0 {
		count = 1
	}
	raw, err := p.stRoundTrip(SKY_TRADE_SPEED_UP_CMD, SERVER_SKY_TRADE_SPEED_UP, tylooReqUseItem(aid, count), 4*time.Second)
	if err != nil {
		return "Dùng Huyền Tinh tăng tốc: timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	if ret != 0 {
		return fmt.Sprintf("Dùng ×%d Huyền Tinh: từ chối (ret=%d — thuyền chưa khởi hành hoặc hết Huyền Tinh)", count, ret)
	}
	p.stClaimArrival(aid)

	// Re-snapshot to check if the ship has docked; if docked, immediately sell -> buy -> sail!
	snap, err := p.stSnapshot(aid, 5*time.Second)
	if err != nil || snap == nil || snap.GetRet() != 0 || snap.GetPlayerData() == nil || snap.GetPlayerData().GetAirshipInfo() == nil {
		return fmt.Sprintf("Đã dùng ×%d Huyền Tinh tăng tốc Phi Thuyền!", count)
	}
	pd := snap.GetPlayerData()
	ship := pd.GetAirshipInfo()
	if ship.GetTargetPort() != 0 {
		return fmt.Sprintf("Đã dùng ×%d Huyền Tinh (-%d phút), thuyền vẫn đang bay → cảng %d", count, count*5, ship.GetTargetPort()-stWirePortBase)
	}
	// Docked! Report scarce goods if not yet reported, then sell -> buy -> sail.
	if hm := stMarket(snap.GetPortGoods(), ship.GetSourcePort()); hm != nil && hm.GetRareGoodsId() == 0 {
		p.skyTradeReport(aid)
	}
	var steps []string
	plan := skyTradeDecide(ship.GetSourcePort(), pd.GetAvailableFunds(), pd.GetGoods(), snap.GetPortGoods(), p.stSpecialGood(ship.GetSourcePort()))
	if plan.action == stSellAt {
		if p.stSellAll(aid, ship.GetSourcePort(), pd.GetGoods()) {
			steps = append(steps, fmt.Sprintf("bán hàng tại cảng %d (lời %d)", ship.GetSourcePort()-stWirePortBase, plan.profit))
			if snap2, err2 := p.stSnapshot(aid, 5*time.Second); err2 == nil && snap2 != nil && snap2.GetRet() == 0 && snap2.GetPlayerData() != nil && snap2.GetPlayerData().GetAirshipInfo() != nil {
				pd = snap2.GetPlayerData()
				ship = pd.GetAirshipInfo()
				plan = skyTradeDecide(ship.GetSourcePort(), pd.GetAvailableFunds(), pd.GetGoods(), snap2.GetPortGoods(), p.stSpecialGood(ship.GetSourcePort()))
			}
		}
	}
	switch plan.action {
	case stBuyMove:
		if p.stBuyAndGo(aid, ship.GetSourcePort(), plan) {
			steps = append(steps, fmt.Sprintf("mua %d món → nhổ neo sang cảng %d (lời dự kiến %d)", len(plan.buys), plan.destPort-stWirePortBase, plan.profit))
		}
	case stMoveSell:
		if p.stSail(aid, plan.destPort) {
			steps = append(steps, fmt.Sprintf("chở hàng sang cảng %d bán (lời dự kiến %d)", plan.destPort-stWirePortBase, plan.profit))
		}
	}
	if len(steps) == 0 {
		return fmt.Sprintf("Đã dùng ×%d Huyền Tinh cập cảng %d (đang chờ cảng báo giá khớp hàng lời)", count, ship.GetSourcePort()-stWirePortBase)
	}
	return fmt.Sprintf("Đã dùng ×%d Huyền Tinh cập bến → %s", count, strings.Join(steps, " → "))
}

// SkyTradeAutoGuessTop3 fetches 215021; if no guess has been submitted yet and at least 3 unions
// are listed, picks the top 3 unions and submits via 215022 (free).
func (p *Player) SkyTradeAutoGuessTop3(aid int32) bool {
	raw, err := p.stRoundTrip(SKY_TRADE_BET_DATA_CMD, SERVER_SKY_TRADE_BET_DATA, tylooReqActID(aid), 4*time.Second)
	if err != nil || len(raw) == 0 {
		return false
	}
	var ret int32 = -1
	var existing []int64
	var candidates []int64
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
			// SkyTradeGuessUnionInfo { rankInfo(1) -> UnionRankTempMsg { baseData(1) -> unionId(1) } }
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			if _, ri := tylooExtractFieldBytes(sub, 1); len(ri) > 0 {
				if _, bd := tylooExtractFieldBytes(ri, 1); len(bd) > 0 {
					// unionId is field 1 varint in UnionBaseDataMsg
					uid, _ := tylooExtractFieldBytes(bd, 1)
					if uid > 0 {
						candidates = append(candidates, int64(uid))
					}
				}
			}
		} else if num == 3 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			if v > 0 {
				existing = append(existing, int64(v))
			}
			b = b[m:]
		} else if num == 3 && typ == protowire.BytesType {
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
				if v > 0 {
					existing = append(existing, int64(v))
				}
				sub = sub[k:]
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	if ret != 0 || len(existing) >= 3 || len(candidates) < 3 {
		return false
	}
	req := tylooReqActID(aid)
	for i := 0; i < 3; i++ {
		req = pwVarintField(req, 3, uint64(candidates[i]))
	}
	sRaw, err := p.stRoundTrip(SKY_TRADE_BET_SELECT_CMD, SERVER_SKY_TRADE_BET_SELECT, req, 4*time.Second)
	if err != nil {
		return false
	}
	sRet, _ := tylooExtractFieldBytes(sRaw, 1)
	return sRet == 0
}

// SkyTradeRunWelfare runs in the exact optimal order:
//  1. Port report (215024) + claim arrival event.
//  2. Daily missions, Achievements, Token, Union Recharge + Free/AD/Jade packs (21005 + Mall #85)
//     — runs BEFORE Tinh Thạch Thiên Địa so newly received Tinh Thạch is donated immediately!
//  3. Auto Guess Top 3 (215021/215022) + claim Guess reward (215023).
//  4. Tinh Thạch Thiên Địa (Cây Bang): donate all Tinh Thạch (215015) -> claim all (215014 id=0)
//     -> claim all level-up Huyền Tinh rewards (215013).
func (p *Player) SkyTradeRunWelfare() string {
	aid, ok := p.stActiveActivity()
	if !ok || aid <= 0 {
		return "Thương Đồ Tiên Vực chưa mở"
	}
	// 1. Report current port scarce goods + claim arrival reward if docked.
	p.skyTradeReport(aid)
	time.Sleep(200 * time.Millisecond)
	p.stClaimArrival(aid)

	// 2. Missions + Achievements + Union Recharge + Shop Free/AD & Tiên Ngọc (before union tree!).
	c := p.stEx()
	c.mu.Lock()
	malls, conds := c.mallCfgs, c.condCfgs
	c.mu.Unlock()
	if len(malls) == 0 && len(conds) == 0 {
		p.activityPull(aid)
		time.Sleep(1000 * time.Millisecond)
		c.mu.Lock()
		malls, conds = c.mallCfgs, c.condCfgs
		c.mu.Unlock()
	}
	bought, claimed := p.genericWelfareCore(aid, malls, conds, true)
	bm, _, _ := p.BuyBackendMallFreeAndJade(mallTypeSkyTrade, 0)
	bought += bm

	// 3. Auto Guess Top 3 (during open guess window) + claim Guess reward.
	guessed := p.SkyTradeAutoGuessTop3(aid)
	_, _ = p.stRoundTrip(SKY_TRADE_BET_REWARD_CMD, SERVER_SKY_TRADE_BET_REWARD, tylooReqActID(aid), 3*time.Second)

	// 4. Tinh Thạch Thiên Địa (Cây Bang) LAST so newly received Tinh Thạch is donated & claimed!
	liqMsg := p.SkyTradeAutoLiquid()

	gStr := ""
	if guessed {
		gStr = " · Đã dự đoán Top 3"
	}
	return fmt.Sprintf("Mốc %d · Gói Free/Ngọc %d%s · %s", claimed, bought, gStr, liqMsg)
}

// ---- Web Page & Actions (/ev/thuongdo) -------------------------------------

func (t *TeleBot) webSkyTradePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webSkyTradeAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/thuongdo", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, skyTradeActivityType, 0)
	type row struct {
		U       model.User
		Online  bool
		AutoOn  bool
		SpeedOn bool
		Snap    SkyTradeSnapshot
	}
	var rows []row
	var unions []SkyTradeChallengeUnion
	var firstOnline *Player
	onN, auN, spdN := 0, 0, 0
	for _, a := range accs {
		var snap SkyTradeSnapshot
		online := false
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					online = true
					onN++
					if firstOnline == nil {
						firstOnline = pl
					}
					snap = pl.SkyTradeSnapshotOf()
					if len(unions) == 0 {
						unions = pl.SkyTradeChallengeUnionsOf()
					}
				}
			}
		}
		if a.AutoSkyTrade {
			auN++
		}
		if a.AutoSkyTradeSpeed {
			spdN++
		}
		rows = append(rows, row{U: a, Online: online, AutoOn: a.AutoSkyTrade, SpeedOn: a.AutoSkyTradeSpeed, Snap: snap})
	}
	if len(unions) == 0 && firstOnline != nil && open {
		unions = firstOnline.SkyTradeSyncChallengeList()
	}
	t.webRender(w, r, "ev_thuongdo", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Rows": rows,
		"OnlineN": onN, "AutoN": auN, "SpeedN": spdN, "TotalN": len(rows),
		"Unions": unions,
	})
}

func (t *TeleBot) webSkyTradeAction(r *http.Request, chatID int64, leaderID string) string {
	d := t.ydb.GetDB()
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	targetUnionID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_union_id")), 10, 64)
	cnt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
	if cnt <= 0 {
		cnt = 1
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Thương Đồ): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}
	switch act {
	case "toggle_all_on", "toggle_all_off":
		on := act == "toggle_all_on"
		for i := range accs {
			t.setEventToggleForAccount("thuongdo", &accs[i], on)
		}
		return "Đã cập nhật Auto Thương Đồ cho tất cả tài khoản"
	case "toggle_speed_on", "toggle_speed_off":
		on := act == "toggle_speed_on"
		for i := range accs {
			accs[i].AutoSkyTradeSpeed = on
			accs[i].SetEventFlag("thuongdo", func(f *model.EventFlag) { f.UseItem = on })
			_ = model.CreateUser(d, &accs[i])
			if pl, _ := getOnline(accs[i].ID); pl != nil {
				pl.AutoSkyTradeSpeed = on
				pl.SetSingleEventFlag("thuongdo", func(f *model.EventFlag) { f.UseItem = on })
			}
		}
		if on {
			return fmt.Sprintf("Đã BẬT Tăng tốc 21:58 cho %d tài khoản", len(accs))
		}
		return fmt.Sprintf("Đã TẮT Tăng tốc 21:58 cho %d tài khoản", len(accs))
	case "toggle_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		t.setEventToggleForAccount("thuongdo", a, r.FormValue("on") == "1")
		return "Đã cập nhật Auto Thương Đồ cho " + a.Username
	case "sync_all":
		return forAll("đồng bộ Thương Đồ", func(p *Player) string { return p.SkyTradeSync() })
	case "sync_challenge_list":
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				list := pl.SkyTradeSyncChallengeList()
				return fmt.Sprintf("Đã tải %d bang địch có thể khiêu chiến", len(list))
			}
		}
		return "!!chưa có tài khoản nào online"
	case "missions_all":
		return forAll("làm 6 NV Ngày nhận Huyền Tinh", func(p *Player) string { return p.RunEventDailyMissionsSuite(skyTradeActivityType) })
	case "liquid_all":
		return forAll("phát & nhận Tinh Thạch Thiên Địa", func(p *Player) string { return p.SkyTradeAutoLiquid() })
	case "welfare_all":
		return forAll("nhận mốc + mua gói Free/Ngọc + Tinh Thạch", func(p *Player) string { return p.SkyTradeRunWelfare() })
	case "challenge_all":
		return forAll("khiêu chiến bang địch (lượt free)", func(p *Player) string { return p.SkyTradeChallengeDrain(targetUnionID) })
	case "use_item_all":
		return forAll(fmt.Sprintf("dùng ×%d Lệnh Khiêu Chiến Tiên Thương", cnt), func(p *Player) string { return p.SkyTradeUseChallengeItem(int32(cnt)) })
	case "use_speed_all":
		return forAll(fmt.Sprintf("dùng ×%d Huyền Tinh tăng tốc", cnt), func(p *Player) string { return p.SkyTradeUseSpeedItem(int32(cnt)) })
	case "missions_one", "liquid_one", "welfare_one", "challenge_one", "use_item_one", "use_speed_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		go func() {
			var res string
			switch act {
			case "missions_one":
				res = pl.RunEventDailyMissionsSuite(skyTradeActivityType)
			case "liquid_one":
				res = pl.SkyTradeAutoLiquid()
			case "welfare_one":
				res = pl.SkyTradeRunWelfare()
			case "challenge_one":
				res = pl.SkyTradeChallengeDrain(targetUnionID)
			case "use_item_one":
				res = pl.SkyTradeUseChallengeItem(int32(cnt))
			case "use_speed_one":
				res = pl.SkyTradeUseSpeedItem(int32(cnt))
			}
			t.pushNotify(chatID, a.Username+" (Thương Đồ): "+res)
		}()
		return "Đã gửi lệnh cho " + a.Username + "…"
	}
	return "!!thao tác không hợp lệ"
}
