package tytd_go

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

// Thần Khư Cấm Địa (TYLOO — activityType = 345).
// Full protocol implementation verified from event_wiki/sk_than_khu_cam_dia.md
// and live 21003 config captured from server 710076.

const (
	tylooActivityType = 345

	TYLOO_ENTER_ACTIVITY_CMD         = "00039405" // 234501
	TYLOO_ENTER_MAP_CMD              = "00039406" // 234502
	TYLOO_WORSHIP_CMD                = "00039407" // 234503
	TYLOO_USE_ITEM_CMD               = "00039409" // 234505 TylooStrengthReq{activityId, useCount}
	TYLOO_GET_WELFARE_CMD            = "0003940a" // 234506
	TYLOO_SEND_WELFARE_CMD           = "0003940b" // 234507 TylooSendWelfareReq{activityId, itemId, num}
	TYLOO_GET_WELFARE_INFO_CMD       = "0003940d" // 234509
	TYLOO_RECEIVE_WELFARE_REWARD_CMD = "0003940e" // 234510
	TYLOO_EXPORE_FLOOR_CEIL_CMD      = "00039411" // 234513
	TYLOO_CEIL_EVENT_HANDLE_CMD      = "00039412" // 234514
	TYLOO_ENTER_NEXT_FLOOR_CMD       = "00039413" // 234515
	TYLOO_QUIT_EXPORE_CMD            = "00039414" // 234516 TylooQuitExporeReq{activityId, quitType}
	TYLOO_BAG_OPERATE_CMD            = "00039415" // 234517 TylooBagOperateReq{activityId, tmpId, bagId}
	TYLOO_SLAVE_LIST_CMD             = "00039418" // 234520 TylooSlaveListReq{activityId, isMaster}
	TYLOO_SLAVE_LIST_OPERATE_CMD     = "00039419" // 234521 TylooSlaveListOperateReq{activityId, slaveExtraId, slaveId}
	TYLOO_SLAVE_AGAINST_CMD          = "0003941a" // 234522 TylooSlaveAginstReq{activityId, targetId}
	TYLOO_SEND_HELP_CMD              = "0003941c" // 234524 TylooSendHelpReq{activityId, targetId}
	TYLOO_CHECK_RESULT_CMD           = "0003941d" // 234525 TylooCheckResultReq{activityId}
	TYLOO_RECEIVE_BLESSING_CMD       = "00039420" // 234528 TylooReceiveBlessingReq{activityId, recordId}
	TYLOO_BLESSING_LIST_CMD          = "00039421" // 234529 TylooBlessingListReq{activityId}
	TYLOO_GET_HELPLIST_CMD           = "00039425" // 234533 TylooGetHelpListReq{activityId}
	TYLOO_HELP_CMD                   = "00039426" // 234534 TylooAssistantReq{activityId, playerId, masterId}

	SERVER_TYLOO_ENTER_ACTIVITY         = "86c5"
	SERVER_TYLOO_ENTER_MAP              = "86c6"
	SERVER_TYLOO_WORSHIP                = "86c7"
	SERVER_TYLOO_USE_ITEM               = "86c9"
	SERVER_TYLOO_GET_WELFARE            = "86ca"
	SERVER_TYLOO_SEND_WELFARE           = "86cb"
	SERVER_TYLOO_GET_WELFARE_INFO       = "86cd"
	SERVER_TYLOO_RECEIVE_WELFARE_REWARD = "86ce"
	SERVER_TYLOO_EXPORE_FLOOR_CEIL      = "86d1"
	SERVER_TYLOO_CEIL_EVENT_HANDLE      = "86d2"
	SERVER_TYLOO_ENTER_NEXT_FLOOR       = "86d3"
	SERVER_TYLOO_QUIT_EXPORE            = "86d4"
	SERVER_TYLOO_BAG_OPERATE            = "86d5"
	SERVER_TYLOO_SLAVE_LIST             = "86d8"
	SERVER_TYLOO_SLAVE_LIST_OPERATE     = "86d9"
	SERVER_TYLOO_SLAVE_AGAINST          = "86da"
	SERVER_TYLOO_SEND_HELP              = "86dc"
	SERVER_TYLOO_CHECK_RESULT           = "86dd"
	SERVER_TYLOO_RECEIVE_BLESSING       = "86e0"
	SERVER_TYLOO_BLESSING_LIST          = "86e1"
	SERVER_TYLOO_GET_HELPLIST           = "86e5"
	SERVER_TYLOO_HELP                   = "86e6"

	mallTypeTyloo = int32(146) // MALL_TYPE_TYLOO

	// TylooEventType constants verified from h5_extracted/beautified/luckyWheel.js.
	tylooEvMonster   int32 = 1
	tylooEvBox       int32 = 2
	tylooEvHarmmer   int32 = 3
	tylooEvTurnTable int32 = 10
	tylooEvPlayer    int32 = 11
)

type tylooFloorCfg struct {
	ID       int32
	Progress int32
	Size     int32
}

type tylooTreasureItem struct {
	ID         int64
	TreasureID int32
	Quality    int32
	Value      int32
}

type tylooLiquidTier struct {
	ItemID int32
	Energy int32
	Label  string
}

type tylooLevelCfg struct {
	ID      int32
	Exp     int32
	BagSize int32
}

// TylooSnapshot is the live state rendered on the bespoke /ev/tyloo page.
type TylooSnapshot struct {
	Synced         bool
	CurFloor       int32
	MaxFloor       int32
	Strength       int32
	SoulPower      int64
	MaxSoulPower   int64
	SoulPct        int
	DangerousValue int32
	BagCount       int
	BagCap         int
	SparExp        int32
	TotalValue     int32
	Score          int32
	HasWorship     bool
	IsInExpore     bool
	OnSafeFloor    bool
	CapturedBy     string
	MasterID       int64
	LastSyncStr    string
}

type tylooState struct {
	mu             sync.Mutex
	seats          map[string]chan []byte
	activityID     int32
	strength       int32
	curFloor       int32
	maxFloor       int32
	soulPower      int64
	maxSoulPower   int64
	dangerousValue int32
	totalValue     int32
	score          int32
	hasWorship     bool
	isInExpore     bool
	openCeilIDs        []int32
	curCeilID          int32
	curCeilEvent       int32
	curCeilFixTimes    int32
	curCeilMonsterSoul int64
	curCeilEnemySoul   int64
	monsterPassRate    int32
	progress           int32
	currentBag         []tylooTreasureItem
	tmpBag             []tylooTreasureItem
	masterID           int64
	masterName         string
	lastSync           time.Time

	// Folded from 21003 detail config
	mallCfgs      []*proto.ActivityMallTempMsg
	condCfgs      []*proto.ActivityConditionConfig
	safeFloors    map[int32]bool
	liquidTiers   []tylooLiquidTier
	levelCfgs     []tylooLevelCfg
	eventTypeByID map[int32]int32
	floorCfgs     map[int32]tylooFloorCfg
	bagSizeInit   int
	sparExp       int32
}

func (p *Player) tylooEnsure() *tylooState {
	p.TylooMu.Lock()
	defer p.TylooMu.Unlock()
	if p.Tyloo == nil {
		p.Tyloo = &tylooState{
			seats:      map[string]chan []byte{},
			safeFloors: map[int32]bool{3: true, 5: true, 8: true, 10: true, 13: true, 15: true, 18: true, 20: true, 23: true, 25: true, 28: true, 30: true},
			liquidTiers: []tylooLiquidTier{
				{ItemID: 105437, Energy: 2, Label: "Linh Dịch Sơ"},
				{ItemID: 105438, Energy: 4, Label: "Linh Dịch Trung"},
				{ItemID: 105439, Energy: 8, Label: "Linh Dịch Cao"},
			},
			bagSizeInit: 15,
		}
	}
	return p.Tyloo
}

// effectiveBagCapLocked computes the account's real dynamic bag capacity from
// TYLOO_BAG_SIZE_INIT + TylooConfigSyncMsg.levelConfigs (matched by sparExp).
func (st *tylooState) effectiveBagCapLocked() int {
	base := st.bagSizeInit
	if base <= 0 {
		base = 15
	}
	if len(st.levelCfgs) == 0 {
		if len(st.currentBag) > base {
			return len(st.currentBag)
		}
		return base
	}
	// Find highest level whose required exp <= sparExp.
	var best tylooLevelCfg
	found := false
	for _, lv := range st.levelCfgs {
		if lv.Exp <= st.sparExp && (!found || lv.Exp >= best.Exp) {
			best = lv
			found = true
		}
	}
	cap := base
	if found && best.BagSize > 0 {
		// Self-calibrating: if level 1 bagSize < base, table stores delta (+N);
		// otherwise table stores absolute total bag size.
		if st.levelCfgs[0].BagSize < int32(base) {
			cap = base + int(best.BagSize)
		} else {
			cap = int(best.BagSize)
		}
	}
	if len(st.currentBag) > cap {
		cap = len(st.currentBag)
	}
	return cap
}

func (p *Player) GetTylooCfg() model.TylooConfig {
	p.TylooMu.Lock()
	defer p.TylooMu.Unlock()
	if p.TylooCfgSet {
		return p.TylooCfg
	}
	return model.DefaultTylooConfig()
}

func (p *Player) SetTylooCfg(cfg model.TylooConfig) {
	p.TylooMu.Lock()
	defer p.TylooMu.Unlock()
	p.TylooCfg = cfg
	p.TylooCfgSet = true
}

func (p *Player) tylooDeliverFrame(msgType string, data []byte) {
	st := p.tylooEnsure()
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

func (p *Player) tylooRoundTrip(cmdHex, respHex string, payload []byte, timeout time.Duration) ([]byte, error) {
	st := p.tylooEnsure()
	ch := make(chan []byte, 1)
	st.mu.Lock()
	if st.seats == nil {
		st.seats = map[string]chan []byte{}
	}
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
		return nil, fmt.Errorf("tyloo timeout %s", respHex)
	case <-p.ctx.Done():
		return nil, p.ctx.Err()
	}
}

// tylooMergeConfig folds 21003 detail config (paramConfig, mallConfig, conditionConfig).
func (p *Player) tylooMergeConfig(data []byte) {
	var rsp proto.RspGetActivityDetail
	if err := pb.Unmarshal(data, &rsp); err != nil {
		return
	}
	cc := rsp.GetActivity().GetDetailConfig().GetCommonConfig()
	mc := cc.GetMainConfig()
	if mc == nil || mc.GetType() != tylooActivityType {
		return
	}
	var mallRows []*proto.ActivityMallTempMsg
	for _, mcfg := range cc.GetMallConfig() {
		if mt := mcfg.GetMallTempMsg(); mt != nil {
			mallRows = append(mallRows, mt)
		}
	}
	safeMap := map[int32]bool{}
	var tiers []tylooLiquidTier
	bagSize := 0
	tierNames := []string{"Linh Dịch Sơ", "Linh Dịch Trung", "Linh Dịch Cao"}
	for _, pc := range cc.GetParamConfig() {
		switch pc.GetParam() {
		case "TYLOO_BAG_SIZE_INIT":
			if n, err := strconv.Atoi(strings.TrimSpace(pc.GetValue())); err == nil && n > 0 {
				bagSize = n
			}
		case "TYLOO_SAFE_ESCAPE_FLOOR":
			for _, tok := range strings.Split(pc.GetValue(), "|") {
				if n, err := strconv.Atoi(strings.TrimSpace(tok)); err == nil && n > 0 {
					safeMap[int32(n)] = true
				}
			}
		case "TYLOO_ITEM_ENERGY":
			// Format: "105437|2;105438|4;105439|8"
			for idx, seg := range strings.Split(pc.GetValue(), ";") {
				parts := strings.Split(strings.TrimSpace(seg), "|")
				if len(parts) >= 2 {
					id, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
					en, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
					if err1 == nil && err2 == nil && id > 0 {
						lbl := fmt.Sprintf("Linh Dịch #%d", id)
						if idx < len(tierNames) {
							lbl = tierNames[idx]
						}
						tiers = append(tiers, tylooLiquidTier{ItemID: int32(id), Energy: int32(en), Label: lbl})
					}
				}
			}
		}
	}

	// Parse TylooConfigSyncMsg: eventConfigs (f3), levelConfigs (f5), floorConfigs (f6).
	var levelCfgs []tylooLevelCfg
	eventTypeByID := map[int32]int32{}
	floorCfgs := map[int32]tylooFloorCfg{}
	if uc := rsp.GetActivity().GetDetailConfig().GetUniqueConfig(); len(uc) > 0 {
		b := uc
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if num == 3 && typ == protowire.BytesType {
				// TylooEventConfigMsg{id=2, type=3}
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				var eid, etype int32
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
						if sn == 2 {
							eid = int32(v)
						} else if sn == 3 {
							etype = int32(v)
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
				if eid > 0 && etype > 0 {
					eventTypeByID[eid] = etype
				}
			} else if num == 5 && typ == protowire.BytesType {
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				var lv tylooLevelCfg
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
						case 2:
							lv.ID = int32(v)
						case 3:
							lv.Exp = int32(v)
						case 4:
							lv.BagSize = int32(v)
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
				if lv.ID > 0 {
					levelCfgs = append(levelCfgs, lv)
				}
			} else if num == 6 && typ == protowire.BytesType {
				// TylooFloorConfigMsg{id=2, progress=5, size=11}
				sub, m := protowire.ConsumeBytes(b)
				if m < 0 {
					break
				}
				b = b[m:]
				var fc tylooFloorCfg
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
						case 2:
							fc.ID = int32(v)
						case 5:
							fc.Progress = int32(v)
						case 11:
							fc.Size = int32(v)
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
				if fc.ID > 0 {
					floorCfgs[fc.ID] = fc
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

	st := p.tylooEnsure()
	st.mu.Lock()
	st.activityID = mc.GetActivityId()
	st.mallCfgs = mallRows
	st.condCfgs = cc.GetConditionConfig()
	if len(safeMap) > 0 {
		st.safeFloors = safeMap
	}
	if len(tiers) > 0 {
		st.liquidTiers = tiers
	}
	if len(levelCfgs) > 0 {
		st.levelCfgs = levelCfgs
	}
	if len(eventTypeByID) > 0 {
		st.eventTypeByID = eventTypeByID
	}
	if len(floorCfgs) > 0 {
		st.floorCfgs = floorCfgs
	}
	if bagSize > 0 {
		st.bagSizeInit = bagSize
	}
	st.mu.Unlock()
}

// ---- Wire helpers ----------------------------------------------------------

func pwVarintField(b []byte, num protowire.Number, v uint64) []byte {
	b = protowire.AppendTag(b, num, protowire.VarintType)
	return protowire.AppendVarint(b, v)
}

func tylooReqActID(aid int32) []byte {
	return pwVarintField(nil, 1, uint64(aid))
}

func tylooReqGetWelfareAll(aid int32) []byte {
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, 0) // force id=0 on wire
	return b
}

func tylooReqSendWelfare(aid, itemID, num int32) []byte {
	if num <= 0 {
		num = 1
	}
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(itemID))
	b = pwVarintField(b, 3, uint64(num))
	return b
}

func tylooReqUseItem(aid, useCount int32) []byte {
	if useCount <= 0 {
		useCount = 1
	}
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(useCount))
	return b
}

func tylooReqQuit(aid, quitType int32) []byte {
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(quitType))
	return b
}

func tylooReqBagOperate(aid int32, tmpID, bagID int64) []byte {
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(tmpID))
	b = pwVarintField(b, 3, uint64(bagID))
	return b
}

func tylooReqExploreCeil(aid, ceilID, floorID int32) []byte {
	return tylooReqExploreCeilMode(aid, ceilID, floorID, false)
}

func tylooReqExploreCeilMode(aid, ceilID, floorID int32, useItem bool) []byte {
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(ceilID))
	if useItem {
		b = pwVarintField(b, 3, 1)
	} else {
		b = pwVarintField(b, 3, 0)
	}
	if floorID > 0 {
		b = pwVarintField(b, 4, uint64(floorID))
	}
	return b
}

func tylooReqAssistant(aid int32, playerID, masterID int64) []byte {
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(playerID))
	b = pwVarintField(b, 3, uint64(masterID))
	return b
}

func tylooReqRecordID(aid int32, recordID int64) []byte {
	b := pwVarintField(nil, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(recordID))
	return b
}

// ---- Wire decoders ---------------------------------------------------------

func tylooParseTreasure(b []byte) tylooTreasureItem {
	var it tylooTreasureItem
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
				it.ID = int64(v)
			case 2:
				it.TreasureID = int32(v)
			case 3:
				it.Quality = int32(v)
			case 4:
				it.Value = int32(v)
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
	return it
}

func tylooReqSlaveOperate(aid int32, slaveExtraID, slaveID int64) []byte {
	b := tylooReqActID(aid)
	if slaveExtraID > 0 {
		b = pwVarintField(b, 2, uint64(slaveExtraID))
	}
	if slaveID > 0 {
		b = pwVarintField(b, 3, uint64(slaveID))
	}
	return b
}

func tylooParsePlayerShow(b []byte) (playerID int64, nickName string) {
	pid, nick, _ := tylooParseSlaveShow(b)
	return pid, nick
}

func tylooParseSlaveShow(b []byte) (playerID int64, nickName string, score int32) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				break
			}
			nickName = s
			b = b[m:]
		} else if num == 9 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			playerID = int64(v)
			b = b[m:]
		} else if num == 11 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			score = int32(v)
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return playerID, nickName, score
}

func (st *tylooState) parseEnterActivity(b []byte) int32 {
	var ret int32 = -1
	st.mu.Lock()
	defer st.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ret
			}
			switch num {
			case 1:
				ret = int32(v)
			case 10:
				st.hasWorship = v != 0
			case 14:
				st.strength = int32(v)
			case 15:
				st.curFloor = int32(v)
			case 17:
				st.totalValue = int32(v)
			case 20:
				st.maxFloor = int32(v)
			case 21:
				st.isInExpore = v != 0
			case 23:
				st.maxSoulPower = int64(v)
			case 24:
				st.score = int32(v)
			}
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return ret
			}
			b = b[m:]
		}
	}
	st.lastSync = time.Now()
	return ret
}

func (st *tylooState) parseEnterMapResp(b []byte) int32 {
	var ret int32 = -1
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
			st.parsePlayerData(sub)
			b = b[m:]
		} else if num == 5 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			st.mu.Lock()
			st.dangerousValue = int32(v)
			st.mu.Unlock()
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return ret
}

func (st *tylooState) parsePlayerData(b []byte) {
	st.mu.Lock()
	defer st.mu.Unlock()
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
			st.strength = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			st.soulPower = int64(v)
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			st.parseFloorInfoLocked(sub)
			b = b[m:]
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			st.maxSoulPower = int64(v)
			b = b[m:]
		case num == 7 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			st.totalValue = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	st.lastSync = time.Now()
}

func (st *tylooState) parseFloorInfoLocked(b []byte) {
	st.openCeilIDs = nil
	st.curCeilID = 0
	st.curCeilEvent = 0
	st.curCeilFixTimes = 0
	st.curCeilMonsterSoul = 0
	st.curCeilEnemySoul = 0
	st.monsterPassRate = 0
	st.currentBag = nil
	st.tmpBag = nil
	parseShowSoul := func(sb []byte) int64 {
		for len(sb) > 0 {
			fn, ftyp, fnl := protowire.ConsumeTag(sb)
			if fnl < 0 {
				break
			}
			sb = sb[fnl:]
			if fn == 6 && ftyp == protowire.VarintType {
				v, k := protowire.ConsumeVarint(sb)
				if k < 0 {
					break
				}
				return int64(v)
			}
			k := protowire.ConsumeFieldValue(fn, ftyp, sb)
			if k < 0 {
				break
			}
			sb = sb[k:]
		}
		return 0
	}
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
			st.curFloor = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			st.openCeilIDs = append(st.openCeilIDs, int32(v))
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			packed, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			for len(packed) > 0 {
				v, k := protowire.ConsumeVarint(packed)
				if k < 0 {
					break
				}
				st.openCeilIDs = append(st.openCeilIDs, int32(v))
				packed = packed[k:]
			}
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			// TylooCeilInfoMsg: ceilId=1, eventId=2, fixTimes=4, monsterSoul=6, playerShow=8, masterShow=9
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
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
						st.curCeilID = int32(v)
					case 2:
						st.curCeilEvent = int32(v)
					case 4:
						st.curCeilFixTimes = int32(v)
					case 6:
						st.curCeilMonsterSoul = int64(v)
					}
					sub = sub[k:]
				} else if styp == protowire.BytesType && (sn == 8 || sn == 9) {
					showBytes, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					if sp := parseShowSoul(showBytes); sp > st.curCeilEnemySoul {
						st.curCeilEnemySoul = sp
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
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			st.progress = int32(v)
			b = b[m:]
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			st.monsterPassRate = int32(v)
			b = b[m:]
		case num == 10 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			st.isInExpore = v != 0
			b = b[m:]
		case num == 11 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			st.currentBag = append(st.currentBag, tylooParseTreasure(sub))
			b = b[m:]
		case num == 12 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			st.tmpBag = append(st.tmpBag, tylooParseTreasure(sub))
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
}

func tylooExtractFieldBytes(b []byte, wantNum protowire.Number) (int32, []byte) {
	var ret int32 = -1
	var sub []byte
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
		} else if num == wantNum && typ == protowire.BytesType {
			s, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			sub = s
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return ret, sub
}

func (p *Player) tylooActiveID() (int32, bool) {
	now := time.Now().UnixMilli()
	for _, e := range p.ActList.snapshot() {
		if e.Type == tylooActivityType && e.BeginTime <= now && now < e.EndTime {
			return e.ActivityID, true
		}
	}
	return 0, false
}

// TylooSnapshotOf returns a rich live snapshot for the bespoke /ev/tyloo UI.
func (p *Player) TylooSnapshotOf() TylooSnapshot {
	st := p.tylooEnsure()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.lastSync.IsZero() {
		return TylooSnapshot{}
	}
	pct := 100
	if st.maxSoulPower > 0 {
		pct = int(st.soulPower * 100 / st.maxSoulPower)
	}
	return TylooSnapshot{
		Synced:         true,
		CurFloor:       st.curFloor,
		MaxFloor:       st.maxFloor,
		Strength:       st.strength,
		SoulPower:      st.soulPower,
		MaxSoulPower:   st.maxSoulPower,
		SoulPct:        pct,
		DangerousValue: st.dangerousValue,
		BagCount:       len(st.currentBag),
		BagCap:         st.effectiveBagCapLocked(),
		SparExp:        st.sparExp,
		TotalValue:     st.totalValue,
		Score:          st.score,
		HasWorship:     st.hasWorship,
		IsInExpore:     st.isInExpore,
		OnSafeFloor:    st.safeFloors[st.curFloor],
		CapturedBy:     st.masterName,
		MasterID:       st.masterID,
		LastSyncStr:    st.lastSync.In(ictZone).Format("15:04:05"),
	}
}

func (p *Player) TylooStatusLine() string {
	s := p.TylooSnapshotOf()
	if !s.Synced {
		if _, ok := p.tylooActiveID(); ok {
			return "Chờ đồng bộ…"
		}
		return "Sự kiện chưa mở"
	}
	return fmt.Sprintf("Tầng %d (max %d) · Lực %d · Linh lực %d%% · Túi %d món (%d) · Điểm %d",
		s.CurFloor, s.MaxFloor, s.Strength, s.SoulPct, s.BagCount, s.TotalValue, s.Score)
}

// ---- Explicit TYLOO Actions ------------------------------------------------

// TylooSync pulls EnterActivity + EnterMap + SlaveList so the UI shows live truth.
func (p *Player) TylooSync() string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa (345) chưa mở"
	}
	st := p.tylooEnsure()
	if raw, err := p.tylooRoundTrip(TYLOO_ENTER_ACTIVITY_CMD, SERVER_TYLOO_ENTER_ACTIVITY, tylooReqActID(aid), 5*time.Second); err == nil {
		st.parseEnterActivity(raw)
	}
	if raw, err := p.tylooRoundTrip(TYLOO_ENTER_MAP_CMD, SERVER_TYLOO_ENTER_MAP, tylooReqActID(aid), 5*time.Second); err == nil {
		st.parseEnterMapResp(raw)
	}
	// Pull 234509 (TylooSparInfoResp) so sparExp -> dynamic bag capacity is exact!
	if raw, err := p.tylooRoundTrip(TYLOO_GET_WELFARE_INFO_CMD, SERVER_TYLOO_GET_WELFARE_INFO, tylooReqActID(aid), 4*time.Second); err == nil {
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
				st.mu.Lock()
				st.sparExp = int32(v)
				st.mu.Unlock()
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
	if raw, err := p.tylooRoundTrip(TYLOO_SLAVE_LIST_CMD, SERVER_TYLOO_SLAVE_LIST, tylooReqActID(aid), 4*time.Second); err == nil {
		_, mBytes := tylooExtractFieldBytes(raw, 4) // field 4 = master (TylooPlayerShowMsg)
		st.mu.Lock()
		if len(mBytes) > 0 {
			st.masterID, st.masterName = tylooParsePlayerShow(mBytes)
		} else {
			st.masterID, st.masterName = 0, ""
		}
		st.mu.Unlock()
	}
	return p.TylooStatusLine()
}

// TylooUseItem sends 234505 (TylooStrengthReq) to replenish stamina using bag items.
func (p *Player) TylooUseItem(count int32) string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa (345) chưa mở"
	}
	if count <= 0 {
		count = 1
	}
	raw, err := p.tylooRoundTrip(TYLOO_USE_ITEM_CMD, SERVER_TYLOO_USE_ITEM, tylooReqUseItem(aid, count), 5*time.Second)
	if err != nil {
		return "Dùng item thể lực TYLOO: hết thời gian chờ server"
	}
	ret, _ := tylooExtractFieldBytes(raw, 2)
	if ret != 0 {
		return fmt.Sprintf("Dùng item thể lực TYLOO: từ chối (ret=%d — có thể hết vật phẩm)", ret)
	}
	return fmt.Sprintf("Đã dùng ×%d item hồi thể lực TYLOO!", count)
}

// TylooDonateLiquid sends 234507 (TylooSendWelfareReq). If itemID==0, donates all configured tiers until refusal.
func (p *Player) TylooDonateLiquid(itemID, num int32) string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa (345) chưa mở"
	}
	st := p.tylooEnsure()
	st.mu.Lock()
	tiers := append([]tylooLiquidTier{}, st.liquidTiers...)
	st.mu.Unlock()

	sent := 0
	donateOne := func(id, n int32) {
		for step := 0; step < 50; step++ {
			raw, err := p.tylooRoundTrip(TYLOO_SEND_WELFARE_CMD, SERVER_TYLOO_SEND_WELFARE, tylooReqSendWelfare(aid, id, n), 3*time.Second)
			if err != nil {
				break
			}
			ret, _ := tylooExtractFieldBytes(raw, 2)
			if ret != 0 {
				break
			}
			sent++
			if n > 1 {
				break
			}
			time.Sleep(120 * time.Millisecond)
		}
	}
	if itemID > 0 {
		donateOne(itemID, num)
	} else {
		for _, t := range tiers {
			donateOne(t.ItemID, 1)
		}
	}
	return fmt.Sprintf("Đã phát %d lần Linh Dịch bang TYLOO", sent)
}

// TylooRetreat safely evacuates from the current safe floor (234516 quitType=0)
// to keep 100% of treasures. Never triggers early retreat (quitType=1) that loses loot.
func (p *Player) TylooRetreat() string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa chưa mở"
	}
	raw, err := p.tylooRoundTrip(TYLOO_QUIT_EXPORE_CMD, SERVER_TYLOO_QUIT_EXPORE, tylooReqQuit(aid, 0), 5*time.Second)
	if err != nil {
		return "Rút lui an toàn: timeout"
	}
	ret, pd := tylooExtractFieldBytes(raw, 2)
	if len(pd) > 0 {
		p.tylooEnsure().parsePlayerData(pd)
	}
	if ret != 0 {
		return fmt.Sprintf("Chưa đứng ở tầng Rút Lui An Toàn (ret=%d) — không rút sớm để tránh mất bảo vật", ret)
	}
	_, _ = p.tylooRoundTrip(TYLOO_CHECK_RESULT_CMD, SERVER_TYLOO_CHECK_RESULT, tylooReqActID(aid), 3*time.Second)
	return "Đã rút lui an toàn và nộp toàn bộ bảo vật cho Tỳ Hưu!"
}

// TylooNextFloor advances to the next floor (234515).
func (p *Player) TylooNextFloor() string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa (345) chưa mở"
	}
	raw, err := p.tylooRoundTrip(TYLOO_ENTER_NEXT_FLOOR_CMD, SERVER_TYLOO_ENTER_NEXT_FLOOR, tylooReqActID(aid), 5*time.Second)
	if err != nil {
		return "Xuống tầng kế TYLOO: timeout"
	}
	ret, pd := tylooExtractFieldBytes(raw, 2)
	if len(pd) > 0 {
		p.tylooEnsure().parsePlayerData(pd)
	}
	if ret != 0 {
		return fmt.Sprintf("Xuống tầng kế TYLOO: chưa đủ điều kiện (ret=%d)", ret)
	}
	return "Đã xuống tầng kế tiếp · " + p.TylooStatusLine()
}

// TylooClaimBlessings fetches 234529 and claims every ready Thiên Tứ Phúc Nguyên via 234528.
func (p *Player) TylooClaimBlessings() int {
	aid, ok := p.tylooActiveID()
	if !ok {
		return 0
	}
	raw, err := p.tylooRoundTrip(TYLOO_BLESSING_LIST_CMD, SERVER_TYLOO_BLESSING_LIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return 0
	}
	claimed := 0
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
						recID = int64(v)
					} else if sn == 3 {
						status = int32(v)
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
			if recID > 0 && status == 0 {
				if rRaw, err := p.tylooRoundTrip(TYLOO_RECEIVE_BLESSING_CMD, SERVER_TYLOO_RECEIVE_BLESSING, tylooReqRecordID(aid, recID), 3*time.Second); err == nil {
					if rRet, _ := tylooExtractFieldBytes(rRaw, 2); rRet == 0 {
						claimed++
					}
				}
				time.Sleep(120 * time.Millisecond)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return claimed
}

// TylooSlaveRevoltAndHelp checks if captured -> revolts (234522) and sends union help (234524).
func (p *Player) TylooSlaveRevoltAndHelp() string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa (345) chưa mở"
	}
	raw, err := p.tylooRoundTrip(TYLOO_SLAVE_LIST_CMD, SERVER_TYLOO_SLAVE_LIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return "Kiểm tra tù binh: timeout"
	}
	_, mBytes := tylooExtractFieldBytes(raw, 4)
	if len(mBytes) == 0 {
		return "Đang tự do (không bị bắt làm tù binh)"
	}
	masterID, masterName := tylooParsePlayerShow(mBytes)
	st := p.tylooEnsure()
	st.mu.Lock()
	st.masterID, st.masterName = masterID, masterName
	st.mu.Unlock()

	if masterID > 0 {
		_, _ = p.tylooRoundTrip(TYLOO_SLAVE_AGAINST_CMD, SERVER_TYLOO_SLAVE_AGAINST, tylooReqRecordID(aid, masterID), 4*time.Second)
		_, _ = p.tylooRoundTrip(TYLOO_SEND_HELP_CMD, SERVER_TYLOO_SEND_HELP, tylooReqRecordID(aid, masterID), 4*time.Second)
		return fmt.Sprintf("Đang bị %s bắt — đã Phản kháng & Gửi cầu cứu bang!", masterName)
	}
	return "Đang tự do"
}

// TylooRescueAllies polls 234533 and rescues every union mate calling for help via 234534.
func (p *Player) TylooRescueAllies() string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa (345) chưa mở"
	}
	raw, err := p.tylooRoundTrip(TYLOO_GET_HELPLIST_CMD, SERVER_TYLOO_GET_HELPLIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return "Giải cứu đồng minh: timeout"
	}
	helped := 0
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 3 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var slaveID, masterID int64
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
					slaveID = int64(v)
					sub = sub[k:]
				} else if sn == 3 && styp == protowire.BytesType {
					ms, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					masterID, _ = tylooParsePlayerShow(ms)
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if slaveID > 0 && masterID > 0 {
				if rRaw, err := p.tylooRoundTrip(TYLOO_HELP_CMD, SERVER_TYLOO_HELP, tylooReqAssistant(aid, slaveID, masterID), 4*time.Second); err == nil {
					if rRet, _ := tylooExtractFieldBytes(rRaw, 2); rRet == 0 {
						helped++
					}
				}
				time.Sleep(150 * time.Millisecond)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return fmt.Sprintf("Đã giải cứu %d đồng minh bang", helped)
}

// GenericActivityWelfareSweep runs the welfare baseline (free/AD shop rows +
// Tiên Ngọc 100000=N packs up to buyLimit + blind condition reward sweep via
// 21033/21045) for ANY open activity with 21003 config. Recharge/money rows
// are strictly blocked by rbtMallAuto.
func (p *Player) GenericActivityWelfareSweep(aid int32, mallCfgs []*proto.ActivityMallTempMsg, condCfgs []*proto.ActivityConditionConfig) (bought, claimed int) {
	return p.genericWelfareCore(aid, mallCfgs, condCfgs, true)
}

func (p *Player) genericWelfareCore(aid int32, mallCfgs []*proto.ActivityMallTempMsg, condCfgs []*proto.ActivityConditionConfig, allowJade bool) (bought, claimed int) {
	for _, m := range mallCfgs {
		if !p.policy().pdPack(m){continue}
 limit, _, jade := rbtMallAuto(m)
		if limit <= 0 {
			// Newer events (e.g. PetsFight 372) may encode Free/AD packs with empty price ""
			// or param "3|..." (AD video). Never touch cash recharge packs (param "1|...").
			pr := strings.TrimSpace(m.GetPrice())
			pm := strings.TrimSpace(m.GetParam())
			if !strings.HasPrefix(pm, "1|") && (pr == "" || strings.HasPrefix(pm, "3|")) {
				limit = int64(m.GetBuyLimit())
				if limit < 1 {
					limit = 1
				}
				jade = false
			}
		}
		if limit <= 0 || (jade && !allowJade) {
			continue
		}
		if limit > 20 {
			limit = 20
		}
		for i := int64(0); i < limit; i++ {
			req, err := pb.Marshal(&proto.ReqBuyActivityGoods{
				ActivityId: aid,
				MallId:     m.GetId(),
				Count:      1,
			})
			if err != nil {
				break
			}
			p.write(pack.Pack(ACTIVITY_BUY_GOODS_CMD, req, p.UID))
			bought++
			time.Sleep(100 * time.Millisecond)
		}
	}
	claimed = p.BlindSweepAchievementsAndRanks(aid, condCfgs)
	return bought, claimed
}

// TylooRunWelfare executes the complete TYLOO welfare pass respecting TylooConfig.
func (p *Player) TylooRunWelfare() string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Sự kiện Thần Khư Cấm Địa (345) chưa mở"
	}
	cfg := p.GetTylooCfg()
	st := p.tylooEnsure()
	st.mu.Lock()
	needCfg := len(st.mallCfgs) == 0 && len(st.condCfgs) == 0
	st.mu.Unlock()
	if needCfg {
		p.activityPull(aid)
		time.Sleep(1200 * time.Millisecond)
	}

	// 1. Sync activity state
	if raw, err := p.tylooRoundTrip(TYLOO_ENTER_ACTIVITY_CMD, SERVER_TYLOO_ENTER_ACTIVITY, tylooReqActID(aid), 5*time.Second); err == nil {
		st.parseEnterActivity(raw)
	}

	// 2. Daily Worship
	st.mu.Lock()
	doWorship := !st.hasWorship
	st.mu.Unlock()
	if doWorship {
		_, _ = p.tylooRoundTrip(TYLOO_WORSHIP_CMD, SERVER_TYLOO_WORSHIP, tylooReqActID(aid), 4*time.Second)
	}

	// 3. Generic 21003 Shop (Free/AD + Tiên Ngọc) + Backend Mall #146 & Milestones
	//    (Quà Nạp Bang type=84, Thành Tựu, Chiến Lệnh) — MUST run BEFORE Tỳ Hưu Tiên Đàm
	//    so any newly received Thụy Thú Ngọc is immediately donated to the union tree!
	st.mu.Lock()
	malls, conds := st.mallCfgs, st.condCfgs
	st.mu.Unlock()
	b, c := p.genericWelfareCore(aid, malls, conds, true)
	bm, _, _ := p.BuyBackendMallFreeAndJade(mallTypeTyloo, 0)
	b += bm

	// 4. Thiên Tứ Phúc Nguyên
	blessN := 0
	if cfg.AutoBlessing {
		blessN = p.TylooClaimBlessings()
	}

	// 5. Tỳ Hưu Tiên Đàm (Cây Bang): phát hết Thụy Thú Ngọc -> nhận tất cả quà Linh Đàm (id=0)
	//    -> nhận toàn bộ quà lên cấp Linh Đàm (loop until no more level-up rewards).
	if cfg.AutoDonateLiquid {
		p.TylooDonateLiquid(0, 1)
	}
	_, _ = p.tylooRoundTrip(TYLOO_GET_WELFARE_CMD, SERVER_TYLOO_GET_WELFARE, tylooReqGetWelfareAll(aid), 4*time.Second)
	for lvStep := 0; lvStep < 10; lvStep++ {
		lvRaw, err := p.tylooRoundTrip(TYLOO_RECEIVE_WELFARE_REWARD_CMD, SERVER_TYLOO_RECEIVE_WELFARE_REWARD, tylooReqActID(aid), 4*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(lvRaw, 2); ret != 0 {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}

	// 6. Slave Revolt + Ally Rescue
	if cfg.AutoSlaveAssist {
		_ = p.TylooSlaveRevoltAndHelp()
		_ = p.TylooRescueAllies()
	}

	return fmt.Sprintf("Phúc lợi xong (gói %d, mốc/thành tựu %d, ban phúc %d) · %s", b, c, blessN, p.TylooStatusLine())
}

// tylooBuildCellEventReq builds the exact TylooCeilEventHandleReq (234514) payload
// matching h5_extracted/beautified/luckyWheel.js for all 11 TylooEventType cases:
//   - Monster (1): skip (monsterParam=1) if monsterSoul > selfSoul; else fight (0, playerBasePower)
//   - Player (11): ALWAYS attack / capture (monsterParam=0) — uses maxSoulPower without draining current soul
//   - Harmmer (3): forge highest-value bag treasure (fixParam=0, treasureId) while fixTimes > 0; else quit (fixParam=1)
//   - Box (2), TurnTable (10), Buffs (4..8), Trap (9): {activityId}
func tylooBuildCellEventReq(aid, evType, fixTimes int32, monsterSoul, enemySoul, selfSoul int64, passRate int32, bag []tylooTreasureItem) []byte {
	_ = enemySoul
	_ = passRate
	b := tylooReqActID(aid)
	switch evType {
	case tylooEvMonster:
		if monsterSoul > selfSoul && selfSoul > 0 {
			b = pwVarintField(b, 4, 1) // skip monster when soul is insufficient
		} else {
			b = pwVarintField(b, 4, 0) // fight monster
		}
		if selfSoul > 0 {
			b = pwVarintField(b, 5, uint64(selfSoul))
		}
	case tylooEvPlayer:
		b = pwVarintField(b, 4, 0) // always attack / capture player & master
	case tylooEvHarmmer:
		var best tylooTreasureItem
		for _, it := range bag {
			if it.ID > 0 && it.Value > best.Value {
				best = it
			}
		}
		if fixTimes > 0 && best.ID > 0 {
			b = pwVarintField(b, 2, 0) // fixParam=0: forge
			b = pwVarintField(b, 3, uint64(best.ID))
		} else {
			b = pwVarintField(b, 2, 1) // fixParam=1: exit forge cleanly
		}
	}
	return b
}

// tylooResolveExtraSlaves queries 234520 (isMaster=false) and resolves any overflow
// slaves in slavesExtra (field 3) via 234521: replaces the lowest-score current slave
// if the new captive has higher score, otherwise releases the extra captive.
func (p *Player) tylooResolveExtraSlaves(aid int32) {
	raw, err := p.tylooRoundTrip(TYLOO_SLAVE_LIST_CMD, SERVER_TYLOO_SLAVE_LIST, tylooReqActID(aid), 4*time.Second)
	if err != nil || len(raw) == 0 {
		return
	}
	type slv struct {
		id    int64
		score int32
	}
	var slaves, extras []slv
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
			pid, _, sc := tylooParseSlaveShow(sub)
			if pid > 0 {
				if num == 2 {
					slaves = append(slaves, slv{id: pid, score: sc})
				} else {
					extras = append(extras, slv{id: pid, score: sc})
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
	for _, ex := range extras {
		replaceID := int64(0)
		worstIdx := -1
		for i, cur := range slaves {
			if worstIdx == -1 || cur.score < slaves[worstIdx].score {
				worstIdx = i
			}
		}
		if worstIdx >= 0 && ex.score > slaves[worstIdx].score {
			replaceID = slaves[worstIdx].id
			slaves[worstIdx] = ex
		}
		_, _ = p.tylooRoundTrip(TYLOO_SLAVE_LIST_OPERATE_CMD, SERVER_TYLOO_SLAVE_LIST_OPERATE,
			tylooReqSlaveOperate(aid, ex.id, replaceID), 4*time.Second)
		time.Sleep(150 * time.Millisecond)
	}
}

// TylooSlaveRevoltAndRescue runs both slave revolt/help and ally rescue in one action.
func (p *Player) TylooSlaveRevoltAndRescue() string {
	r1 := p.TylooSlaveRevoltAndHelp()
	r2 := p.TylooRescueAllies()
	return r1 + " · " + r2
}

// TylooExploreBatch drains ONLY currently available stamina (strength > 0) —
// STRICTLY NEVER consuming Hoàn Linh Tiên Lộ (234505) or Thông Thiên Tư Nam (isUserItem=true):
//   - Monster: fight if soulPower >= monsterSoul, else skip (monsterParam=1).
//   - Player: always attack/capture (monsterParam=0) and resolve overflow slaves (234521).
//   - Harmmer: forge highest-value treasure, then exit cleanly.
//   - Bag full: if on a Safe Escape Floor (TYLOO_SAFE_ESCAPE_FLOOR), safe-retreat (quitType=0)
//     and re-enter if stamina remains; otherwise keep climbing to the nearest Safe Escape Floor
//     while swapping any higher-value overflow treasure (tmpBag) into the bag.
//   - Auto-descends to next floor (234515) as soon as floor progress is complete.
//   - Stamina 0: safe-retreat (quitType=0) ONLY if on a Safe Escape Floor; never early-retreat.
func (p *Player) TylooExploreBatch() string {
	return p.tylooExploreRun(false, 0)
}

// TylooUseLookItem manually spends up to `count` Thông Thiên Tư Nam (isUserItem=true)
// to open random cells without spending stamina, using the exact same safe-retreat logic.
func (p *Player) TylooUseLookItem(count int32) string {
	if count <= 0 {
		return "Số lượng Thông Thiên Tư Nam phải > 0"
	}
	return p.tylooExploreRun(true, int(count))
}

func (p *Player) tylooExploreRun(useLookItem bool, maxLookCount int) string {
	aid, ok := p.tylooActiveID()
	if !ok {
		return "Thần Khư Cấm Địa chưa mở"
	}
	cfg := p.GetTylooCfg()
	st := p.tylooEnsure()
	raw, err := p.tylooRoundTrip(TYLOO_ENTER_MAP_CMD, SERVER_TYLOO_ENTER_MAP, tylooReqActID(aid), 5*time.Second)
	if err != nil {
		return "Vào Bí Cảnh: timeout"
	}
	if st.parseEnterMapResp(raw) != 0 {
		// Clear any pending quit settlement (234525) and retry entering map once.
		_, _ = p.tylooRoundTrip(TYLOO_CHECK_RESULT_CMD, SERVER_TYLOO_CHECK_RESULT, tylooReqActID(aid), 3*time.Second)
		if raw2, err2 := p.tylooRoundTrip(TYLOO_ENTER_MAP_CMD, SERVER_TYLOO_ENTER_MAP, tylooReqActID(aid), 5*time.Second); err2 != nil || st.parseEnterMapResp(raw2) != 0 {
			return "Vào Bí Cảnh thất bại (có thể ngoài khung giờ 08:00–22:00)"
		}
	}

	stepsDone := 0
	retreats := 0
	trySafeRetreat := func() bool {
		// quitType=0 is SAFE RETREAT (keeps 100% of treasures on TYLOO_SAFE_ESCAPE_FLOOR).
		// Never send quitType=1 (early retreat loses preEscapeLose treasures).
		qRaw, err := p.tylooRoundTrip(TYLOO_QUIT_EXPORE_CMD, SERVER_TYLOO_QUIT_EXPORE, tylooReqQuit(aid, 0), 5*time.Second)
		if err != nil {
			return false
		}
		qRet, qPD := tylooExtractFieldBytes(qRaw, 2)
		if len(qPD) > 0 {
			st.parsePlayerData(qPD)
		}
		if qRet == 0 {
			retreats++
			_, _ = p.tylooRoundTrip(TYLOO_CHECK_RESULT_CMD, SERVER_TYLOO_CHECK_RESULT, tylooReqActID(aid), 3*time.Second)
			return true
		}
		return false
	}

	maxSteps := 120
	if useLookItem && maxLookCount > 0 {
		maxSteps = maxLookCount*4 + 20
	}

	for step := 0; step < maxSteps; step++ {
		st.mu.Lock()
		str := st.strength
		floor := st.curFloor
		soul := st.soulPower
		maxSoul := st.maxSoulPower
		isSafe := st.safeFloors[floor]
		bagLen := len(st.currentBag)
		tmpLen := len(st.tmpBag)
		bagCap := st.effectiveBagCapLocked()
		opened := make(map[int32]bool, len(st.openCeilIDs))
		for _, id := range st.openCeilIDs {
			opened[id] = true
		}
		pendingEvt := st.curCeilEvent
		evType := int32(0)
		if st.eventTypeByID != nil {
			evType = st.eventTypeByID[pendingEvt]
		}
		fixTimes := st.curCeilFixTimes
		monsterSoul := st.curCeilMonsterSoul
		enemySoul := st.curCeilEnemySoul
		passRate := st.monsterPassRate
		curProgress := st.progress
		fcfg := st.floorCfgs[floor]
		bagCopy := append([]tylooTreasureItem(nil), st.currentBag...)
		tmpCopy := append([]tylooTreasureItem(nil), st.tmpBag...)
		st.mu.Unlock()

		// 1. Always resolve tmpBag overflow first so exploration/retreat is never blocked:
		//    swap into bag if higher value than worst item, else discard tmpBag.
		if len(tmpCopy) > 0 {
			var worstBag tylooTreasureItem
			for idx, it := range bagCopy {
				if idx == 0 || it.Value < worstBag.Value {
					worstBag = it
				}
			}
			bagTarget := int64(0)
			if len(bagCopy) > 0 && tmpCopy[0].Value > worstBag.Value {
				bagTarget = worstBag.ID
			}
			if bRaw, err := p.tylooRoundTrip(TYLOO_BAG_OPERATE_CMD, SERVER_TYLOO_BAG_OPERATE,
				tylooReqBagOperate(aid, tmpCopy[0].ID, bagTarget), 4*time.Second); err == nil {
				if _, pd := tylooExtractFieldBytes(bRaw, 3); len(pd) > 0 {
					st.parsePlayerData(pd)
				}
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}

		// 2. Safe-floor retreat checks (ONLY on TYLOO_SAFE_ESCAPE_FLOOR -> quitType=0, 0% loot loss):
		//    - Bag full (bagLen >= bagCap): safe-retreat & re-enter if stamina/look-items remain.
		//    - Reached configured SafeEscapeFloor or low soul (%): safe-retreat.
		//    If NOT on a safe floor yet while bag is full -> keep climbing to the nearest safe floor!
		soulPct := 100
		if maxSoul > 0 {
			soulPct = int(soul * 100 / maxSoul)
		}
		bagFull := bagCap > 0 && bagLen >= bagCap
		if bagLen > 0 && isSafe {
			wantRetreat := (cfg.RetreatWhenBagFull && bagFull) ||
				(cfg.SafeEscapeFloor > 0 && int(floor) >= cfg.SafeEscapeFloor) ||
				(cfg.MinSoulPct > 0 && soulPct <= cfg.MinSoulPct)
			if wantRetreat && trySafeRetreat() {
				st.mu.Lock()
				remStr := st.strength
				st.mu.Unlock()
				canContinue := (!useLookItem && remStr > 0) || (useLookItem && stepsDone < maxLookCount)
				if !canContinue {
					return fmt.Sprintf("Đã rút lui an toàn tại tầng %d (%d lần) · %s", floor, retreats, p.TylooStatusLine())
				}
				if reRaw, err := p.tylooRoundTrip(TYLOO_ENTER_MAP_CMD, SERVER_TYLOO_ENTER_MAP, tylooReqActID(aid), 5*time.Second); err == nil {
					st.parseEnterMapResp(reRaw)
				}
				time.Sleep(350 * time.Millisecond)
				continue
			}
		}

		// 3. Resolve pending cell event using exact luckyWheel.js parameters.
		if pendingEvt > 0 {
			reqEv := tylooBuildCellEventReq(aid, evType, fixTimes, monsterSoul, enemySoul, soul, passRate, bagCopy)
			evRaw, err := p.tylooRoundTrip(TYLOO_CEIL_EVENT_HANDLE_CMD, SERVER_TYLOO_CEIL_EVENT_HANDLE, reqEv, 5*time.Second)
			if err == nil {
				if _, pd := tylooExtractFieldBytes(evRaw, 2); len(pd) > 0 {
					st.parsePlayerData(pd)
				}
				if evType == tylooEvPlayer {
					p.tylooResolveExtraSlaves(aid)
				}
			}
			time.Sleep(300 * time.Millisecond)
			continue
		}

		// 4. Stamina / manual look-item budget check — auto/drain NEVER spends items!
		if useLookItem {
			if stepsDone >= maxLookCount {
				break
			}
		} else if str <= 0 {
			if cfg.RetreatWhenNoStamina && isSafe && bagLen > 0 {
				_ = trySafeRetreat()
			}
			break
		}

		// 5. Ascend immediately when floor progress is full (reaches next safe floor faster & recovers soul!).
		if fcfg.Progress > 0 && curProgress >= fcfg.Progress {
			if nfRaw, err := p.tylooRoundTrip(TYLOO_ENTER_NEXT_FLOOR_CMD, SERVER_TYLOO_ENTER_NEXT_FLOOR, tylooReqActID(aid), 5*time.Second); err == nil {
				if nfRet, nfPD := tylooExtractFieldBytes(nfRaw, 2); nfRet == 0 && len(nfPD) > 0 {
					st.parsePlayerData(nfPD)
					time.Sleep(350 * time.Millisecond)
					continue
				}
			}
		}

		maxCeil := fcfg.Size
		if maxCeil <= 0 {
			maxCeil = 20
		}
		nextCeil := int32(0)
		for cid := int32(1); cid <= maxCeil; cid++ {
			if !opened[cid] {
				nextCeil = cid
				break
			}
		}
		if nextCeil == 0 {
			nfRaw, err := p.tylooRoundTrip(TYLOO_ENTER_NEXT_FLOOR_CMD, SERVER_TYLOO_ENTER_NEXT_FLOOR, tylooReqActID(aid), 5*time.Second)
			if err != nil {
				break
			}
			nfRet, nfPD := tylooExtractFieldBytes(nfRaw, 2)
			if nfRet != 0 || len(nfPD) == 0 {
				break
			}
			st.parsePlayerData(nfPD)
			time.Sleep(350 * time.Millisecond)
			continue
		}

		// Explicitly pass useLookItem (false in ExploreBatch, true ONLY in manual TylooUseLookItem).
		exRaw, err := p.tylooRoundTrip(TYLOO_EXPORE_FLOOR_CEIL_CMD, SERVER_TYLOO_EXPORE_FLOOR_CEIL,
			tylooReqExploreCeilMode(aid, nextCeil, floor, useLookItem), 5*time.Second)
		if err != nil {
			break
		}
		exRet, exPD := tylooExtractFieldBytes(exRaw, 3)
		if exRet != 0 {
			if nfRaw, err := p.tylooRoundTrip(TYLOO_ENTER_NEXT_FLOOR_CMD, SERVER_TYLOO_ENTER_NEXT_FLOOR, tylooReqActID(aid), 4*time.Second); err == nil {
				if nfRet, nfPD := tylooExtractFieldBytes(nfRaw, 2); nfRet == 0 && len(nfPD) > 0 {
					st.parsePlayerData(nfPD)
					continue
				}
			}
			break
		}
		stepsDone++
		if len(exPD) > 0 {
			st.parsePlayerData(exPD)
		}
		_ = tmpLen
		time.Sleep(320 * time.Millisecond)
	}
	if useLookItem {
		return fmt.Sprintf("Đã dùng %d Thông Thiên Tư Nam, rút lui an toàn %d lần · %s", stepsDone, retreats, p.TylooStatusLine())
	}
	return fmt.Sprintf("Đã xả %d bước khám phá (KHÔNG tiêu đạo cụ), rút lui an toàn %d lần · %s", stepsDone, retreats, p.TylooStatusLine())
}

// tylooAutoLoop runs the 10-minute welfare + smart exploration cycle when AutoTyloo is enabled.
func (p *Player) tylooAutoLoop() {
	select {
	case <-time.After(18 * time.Second):
	case <-p.ctx.Done():
		return
	}
	for {
		if !p.pdWait(0) { return }
		if p.pdEventDay()&&p.AutoTyloo {
			if _, ok := p.tylooActiveID(); ok {
				res:="tắt phúc lợi";if p.pdOn("ty_welfare"){res=p.TylooRunWelfare()}
				log.Printf("[%s] [tyloo] %s", p.Username, res)
				exp:="tắt thám hiểm";if p.pdOn("ty_explore"){exp=p.TylooExploreBatch()}
				log.Printf("[%s] [tyloo] %s", p.Username, exp)
			}
		}
		select {
		case <-time.After(10 * time.Minute):
		case <-p.ctx.Done():
			return
		}
	}
}
