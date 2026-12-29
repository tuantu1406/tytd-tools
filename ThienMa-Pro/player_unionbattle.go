package tytd_go

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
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

// Loạn Đấu Bang (UnionBattle — SystemName-53, opcodes 205301..205313).
const (
	unionBattleActType int32 = 53

	ubMallTypeShop int32 = 37 // MALL_TYPE_UNION_BATTLE_SHOP (Công Huân Loạn Đấu)
	ubMallTypeGift int32 = 39 // MALL_TYPE_UNION_BATTLE_GIFT (Gói Quà Free + Tiên Ngọc)

	ubCondTypePlayer int32 = 103 // Thành tựu cá nhân (ReqGetActivityConditionReward)
	ubCondTypeUnion  int32 = 104 // Thành tựu Bang (205310 UnionBattleReceiveUnionAchieveRewardReq)
	ubCondTypeFund   int32 = 189 // Mốc Quỹ / lượt khiêu chiến (ReqGetActivityConditionReward)

	// Client->Server command hex (6-digit opcode in 8-hex big-endian)
	UB_ENTER_CMD               = "000321f5" // 205301 UnionBattleEnterReq
	UB_JOIN_MEMBER_LIST_CMD    = "000321f6" // 205302 UnionBattleGetJoinMemberListReq
	UB_MATCH_CMD               = "000321f7" // 205303 UnionBattleMatchReq
	UB_CHALLENGE_CMD           = "000321f8" // 205304 UnionBattleChallengeReq
	UB_GET_REPORT_CMD          = "000321fa" // 205306 UnionBattleGetReportReq
	UB_BUY_BUFF_CMD            = "000321fb" // 205307 UnionBattleBuyOpenBuffReq
	UB_SELECT_BUFF_CMD         = "000321fc" // 205308 UnionBattleSelectBuffReq
	UB_RECEIVE_UNION_RWD_CMD   = "000321fe" // 205310 UnionBattleReceiveUnionAchieveRewardReq
	UB_UNION_MEMBER_SCORE_CMD  = "00032200" // 205312 UnionBattleGetUnionMemberScoreReq

	// Server->Client response hex (opcode - 200000 in 4-hex)
	SERVER_UB_ENTER             = "14b5" // 5301
	SERVER_UB_JOIN_MEMBER_LIST  = "14b6" // 5302
	SERVER_UB_MATCH             = "14b7" // 5303
	SERVER_UB_CHALLENGE         = "14b8" // 5304
	SERVER_UB_GET_REPORT        = "14ba" // 5306
	SERVER_UB_BUY_BUFF          = "14bb" // 5307
	SERVER_UB_SELECT_BUFF       = "14bc" // 5308
	SERVER_UB_RECEIVE_UNION_RWD = "14be" // 5310
	SERVER_UB_SYN_PLAYER_INFO   = "14bf" // 5311
	SERVER_UB_MEMBER_SCORE      = "14c0" // 5312
)

type UBBuffCost struct {
	ItemID int32
	Count  int64
}

type UBActivityConfig struct {
	ActivityID       int32
	CondCfgs         []*proto.ActivityConditionConfig
	MallCfgs         []*proto.ActivityMallConfig
	MallBuyCount     map[int32]int64
	CondData         map[int32]*proto.ActivityConditionData
	FreeEnergyLimit  int32
	FreeEnergyTime   int64 // seconds per free energy restore
	MaxTired         int32 // UNIONBATTLE_DEBUFF_CREATE_PARAM
	DebuffCutParam   []int32
	PointParam       []float64 // [p0, p1, p2] -> p0 + (p1/1000)*L^(p2/1000)
	PointRateParam   []float64 // rate[killNum] / 1000
	BuffStartParam   []int32   // %*10 for opening buffs 0,1,2
	BuffStartCost    []UBBuffCost
	UpdatedAt        time.Time
}

type UBTarget struct {
	PlayerID   int64
	NickName   string
	RealmsID   int32
	FightValue float64
	PowerStr   string
	ServerID   int64
}

type UBChallengeInfo struct {
	MaxHP            float64
	CurHP            float64
	Tired            int32
	KillNum          int32
	MyPower          float64
	MyPowerStr       string
	OpenBuyBuffIndex int32 // -1 if not yet chosen
	UnselectBuffCnt  int
	TotalKillScore   int32
	Multiple         int32
	TargetUnionName  string
	TargetMemberNum  int32
	Targets          []UBTarget
}

type UBPlayerInfo struct {
	Score               int32
	Rank                int32
	Energy              int32
	LastRefreshTime     int64 // unix ms
	ItemChallengeTimes  int32
	UnionID             int64
	ReceivedCondIDs     map[int32]bool
	UnionMatchTimes     int32
	HistoryScore        int32
	KillNum             int32
	ChallengeUnionTimes int32
	Challenge           *UBChallengeInfo
}

type UBSnapshot struct {
	Synced       bool
	ActivityID   int32
	Open         bool
	Window       string
	Qualified    bool
	Score        int32
	Rank         int32
	HistoryScore int32
	FreeEnergy   int32
	FreeMax      int32
	InMatch      bool
	MatchKills   int32
	MatchTired   int32
	MatchPoints  int32
	TargetUnion  string
	FreePackLeft int
	JadePackLeft int
	MilestonesOK int
	UpdatedAt    time.Time
}

type UBFightOpts struct {
	UseOrderItem     bool // Xả Lệnh Loạn Đấu (105014) khi hết lượt miễn phí
	UseChallengeItem bool // Xả Lệnh Khiêu Chiến (105011) qua Chiến Báo (205306)
	OpenBuffMode     int  // 0 = chỉ lấy buff mở màn Free (index=0), 1 = mua buff bậc 1, 2 = mua buff bậc 2
	MaxRounds        int  // Giới hạn số lượt ghép cặp mỗi lần chạy (mặc định 20)
}

type ubPlayerState struct {
	mu   sync.Mutex
	cfg  *UBActivityConfig
	info *UBPlayerInfo
	snap UBSnapshot
}

var ubStore sync.Map // *Player -> *ubPlayerState

func ubStateOf(p *Player) *ubPlayerState {
	if v, ok := ubStore.Load(p); ok {
		return v.(*ubPlayerState)
	}
	st := &ubPlayerState{}
	actual, _ := ubStore.LoadOrStore(p, st)
	return actual.(*ubPlayerState)
}

func (p *Player) UnionBattleSnapshotOf() UBSnapshot {
	st := ubStateOf(p)
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.snap
	// Refresh live open window even before explicit sync
	nowMs := time.Now().UnixMilli()
	for _, e := range p.ActList.snapshot() {
		if e.Type == unionBattleActType {
			cp.ActivityID = e.ActivityID
			if e.BeginTime <= nowMs && nowMs < e.EndTime {
				cp.Open = true
				cp.Window = fmt.Sprintf("%s → %s",
					time.UnixMilli(e.BeginTime).In(ictZone).Format("02/01 15:04"),
					time.UnixMilli(e.EndTime).In(ictZone).Format("02/01 15:04"))
			}
			break
		}
	}
	return cp
}

// ubMergeConfig caches ActivityCommonConfig (mallConfig, conditionConfig, paramConfig)
// whenever a 21003 RspGetActivityDetail packet arrives for ActivityType == 53.
func (p *Player) ubMergeConfig(raw []byte) {
	var rsp proto.RspGetActivityDetail
	if err := pb.Unmarshal(raw, &rsp); err != nil {
		return
	}
	act := rsp.GetActivity()
	if act == nil {
		return
	}
	cc := act.GetDetailConfig().GetCommonConfig()
	if cc == nil {
		return
	}
	mc := cc.GetMainConfig()
	if mc == nil || mc.GetType() != unionBattleActType {
		return
	}
	cfg := &UBActivityConfig{
		ActivityID:      act.GetActivityId(),
		CondCfgs:        cc.GetConditionConfig(),
		MallCfgs:        cc.GetMallConfig(),
		MallBuyCount:    map[int32]int64{},
		CondData:        map[int32]*proto.ActivityConditionData{},
		FreeEnergyLimit: 4,
		FreeEnergyTime:  7200,
		MaxTired:        100,
		UpdatedAt:       time.Now(),
	}
	for _, b := range act.GetMallBuyCountList() {
		cfg.MallBuyCount[b.GetMallId()] = b.GetCount()
	}
	for _, cd := range act.GetConditionDataList() {
		cfg.CondData[cd.GetConditionId()] = cd
	}
	for _, pc := range cc.GetParamConfig() {
		k := strings.TrimSpace(pc.GetParam())
		v := strings.TrimSpace(pc.GetValue())
		switch k {
		case "UNIONBATTLE_FREE_ENERGY_LIMIT":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.FreeEnergyLimit = int32(n)
			}
		case "UNIONBATTLE_FREE_ENERGY_TIME":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
				cfg.FreeEnergyTime = n
			}
		case "UNIONBATTLE_DEBUFF_CREATE_PARAM":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.MaxTired = int32(n)
			}
		case "UNIONBATTLE_DEBUFF_CUT_PARAM":
			cfg.DebuffCutParam = ubParseInt32List(v, "|")
		case "UNIONBATTLE_POINT_PARAM":
			cfg.PointParam = ubParseFloatList(v, "|")
		case "UNIONBATTLE_POINT_RATE_PARAM":
			cfg.PointRateParam = ubParseFloatList(v, "|")
		case "UNIONBATTLE_BUFF_START_PARAM":
			cfg.BuffStartParam = ubParseInt32List(v, "|")
		case "UNIONBATTLE_BUFF_START_COST":
			parts := strings.Split(v, "|")
			for _, part := range parts {
				part = strings.TrimSpace(part)
				if part == "" || part == "0" {
					cfg.BuffStartCost = append(cfg.BuffStartCost, UBBuffCost{ItemID: 100000, Count: 0})
					continue
				}
				kv := strings.Split(part, "=")
				if len(kv) == 2 {
					id, _ := strconv.Atoi(strings.TrimSpace(kv[0]))
					cnt, _ := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
					cfg.BuffStartCost = append(cfg.BuffStartCost, UBBuffCost{ItemID: int32(id), Count: cnt})
				} else {
					cfg.BuffStartCost = append(cfg.BuffStartCost, UBBuffCost{ItemID: 100000, Count: 0})
				}
			}
		}
	}
	st := ubStateOf(p)
	st.mu.Lock()
	st.cfg = cfg
	ubRecomputeSnapLocked(st)
	st.mu.Unlock()
}

func ubParseInt32List(s, sep string) []int32 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, sep)
	out := make([]int32, 0, len(parts))
	for _, p := range parts {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, int32(n))
		}
	}
	return out
}

func ubParseFloatList(s, sep string) []float64 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, sep)
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		if f, err := strconv.ParseFloat(strings.TrimSpace(p), 64); err == nil {
			out = append(out, f)
		}
	}
	return out
}

func ubParseBigFloat(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// ---- Protobuf wire decoders for UnionBattle.proto --------------------------

func ubParseTarget(raw []byte) UBTarget {
	var t UBTarget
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
				return t
			}
			t.PlayerID = int64(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return t
			}
			t.NickName = s
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return t
			}
			t.RealmsID = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return t
			}
			t.PowerStr = s
			t.FightValue = ubParseBigFloat(s)
			b = b[m:]
		case num == 7 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return t
			}
			t.ServerID = int64(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return t
			}
			b = b[m:]
		}
	}
	return t
}

func ubParseTargetUnion(raw []byte) (memberNum int32, unionName string, targets []UBTarget) {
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
			memberNum = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			// UnionSimpleData: field 2 = name
			sb := sub
			for len(sb) > 0 {
				snum, styp, sn := protowire.ConsumeTag(sb)
				if sn < 0 {
					break
				}
				sb = sb[sn:]
				if snum == 2 && styp == protowire.BytesType {
					nm, sm := protowire.ConsumeString(sb)
					if sm > 0 {
						unionName = nm
						sb = sb[sm:]
						continue
					}
				}
				sm := protowire.ConsumeFieldValue(snum, styp, sb)
				if sm < 0 {
					break
				}
				sb = sb[sm:]
			}
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			targets = append(targets, ubParseTarget(sub))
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

func ubParseAttrHP(raw []byte) (attrType int32, val float64) {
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
			attrType = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return
			}
			val = ubParseBigFloat(s)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			val = float64(v)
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

func ubParseChallengeInfo(raw []byte) *UBChallengeInfo {
	ci := &UBChallengeInfo{OpenBuyBuffIndex: -1, Multiple: 1}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return ci
			}
			ci.MaxHP = ubParseBigFloat(s)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ci
			}
			ci.Tired = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ci
			}
			ci.KillNum = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return ci
			}
			ci.TargetMemberNum, ci.TargetUnionName, ci.Targets = ubParseTargetUnion(sub)
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return ci
			}
			ci.MyPowerStr = s
			ci.MyPower = ubParseBigFloat(s)
			b = b[m:]
		case num == 7 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return ci
			}
			at, av := ubParseAttrHP(sub)
			// EAttributeEnum.HP == 2 in TYTD
			if at == 2 && av > 0 {
				ci.CurHP = av
			}
			b = b[m:]
		case num == 8 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ci
			}
			ci.OpenBuyBuffIndex = int32(v)
			b = b[m:]
		case num == 9 && typ == protowire.BytesType:
			_, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return ci
			}
			ci.UnselectBuffCnt++
			b = b[m:]
		case num == 10 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ci
			}
			ci.TotalKillScore = int32(v)
			b = b[m:]
		case num == 15 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ci
			}
			if int32(v) > 0 {
				ci.Multiple = int32(v)
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return ci
			}
			b = b[m:]
		}
	}
	if ci.CurHP <= 0 && ci.MaxHP > 0 {
		ci.CurHP = ci.MaxHP
	}
	return ci
}

func ubParsePlayerInfo(raw []byte) *UBPlayerInfo {
	pi := &UBPlayerInfo{ReceivedCondIDs: map[int32]bool{}}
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
				return pi
			}
			pi.Score = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.Rank = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.Energy = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.LastRefreshTime = int64(v)
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return pi
			}
			pi.Challenge = ubParseChallengeInfo(sub)
			b = b[m:]
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.ItemChallengeTimes = int32(v)
			b = b[m:]
		case num == 7 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.UnionID = int64(v)
			b = b[m:]
		case num == 8 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.ReceivedCondIDs[int32(v)] = true
			b = b[m:]
		case num == 8 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return pi
			}
			for len(sub) > 0 {
				v, sm := protowire.ConsumeVarint(sub)
				if sm < 0 {
					break
				}
				pi.ReceivedCondIDs[int32(v)] = true
				sub = sub[sm:]
			}
			b = b[m:]
		case num == 9 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.UnionMatchTimes = int32(v)
			b = b[m:]
		case num == 10 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.HistoryScore = int32(v)
			b = b[m:]
		case num == 11 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.KillNum = int32(v)
			b = b[m:]
		case num == 13 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pi
			}
			pi.ChallengeUnionTimes = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return pi
			}
			b = b[m:]
		}
	}
	return pi
}

// ubParseCommonRsp decodes ret (field 1) and playerInfo (field 2), plus optional
// battleResult.challengeSuccess / addKillScore (field 3) and roundResult presence (field 4).
func ubParseCommonRsp(raw []byte) (ret int32, pi *UBPlayerInfo, win bool, addScore int32, roundEnded bool) {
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
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			pi = ubParsePlayerInfo(sub)
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			// UnionBattleBattleResultMsg: field 2 = challengeSuccess, field 4 = addKillScore
			sb := sub
			for len(sb) > 0 {
				snum, styp, sn := protowire.ConsumeTag(sb)
				if sn < 0 {
					break
				}
				sb = sb[sn:]
				if snum == 2 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm > 0 {
						win = v != 0
						sb = sb[sm:]
						continue
					}
				} else if snum == 4 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm > 0 {
						addScore = int32(v)
						sb = sb[sm:]
						continue
					}
				}
				sm := protowire.ConsumeFieldValue(snum, styp, sb)
				if sm < 0 {
					break
				}
				sb = sb[sm:]
			}
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			_, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			roundEnded = true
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

// ubParseReportTargets extracts candidate rival playerIDs from UnionBattleGetReportRsp (205306).
func ubParseReportTargets(raw []byte) (ret int32, targetIDs []int64) {
	seen := map[int64]bool{}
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
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			// UnionBattleReportInfo: field 3 = attackedHeadAndNameMsg (PlayerHeadAndNameMsg -> field 1 = headInfo -> field 1 = playerId)
			sb := sub
			for len(sb) > 0 {
				snum, styp, sn := protowire.ConsumeTag(sb)
				if sn < 0 {
					break
				}
				sb = sb[sn:]
				if snum == 3 && styp == protowire.BytesType {
					hn, sm := protowire.ConsumeBytes(sb)
					if sm > 0 {
						pid := ubExtractHeadPlayerID(hn)
						if pid > 0 && !seen[pid] {
							seen[pid] = true
							targetIDs = append(targetIDs, pid)
						}
						sb = sb[sm:]
						continue
					}
				}
				sm := protowire.ConsumeFieldValue(snum, styp, sb)
				if sm < 0 {
					break
				}
				sb = sb[sm:]
			}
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

func ubExtractHeadPlayerID(headAndName []byte) int64 {
	b := headAndName
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return 0
			}
			// PlayerHeadDataMsg: field 1 = playerId
			sb := sub
			for len(sb) > 0 {
				snum, styp, sn := protowire.ConsumeTag(sb)
				if sn < 0 {
					break
				}
				sb = sb[sn:]
				if snum == 1 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm > 0 {
						return int64(v)
					}
				}
				sm := protowire.ConsumeFieldValue(snum, styp, sb)
				if sm < 0 {
					break
				}
				sb = sb[sm:]
			}
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return 0
}

// ---- Optimal Scoring & Target Selection AI ---------------------------------

// ubCalcPoints matches UnionBattleMgr.getChallengeGetPointNum(realmsId) exactly:
//   base = p0 + (p1/1000) * realmsId^(p2/1000)
//   pts  = floor(base * rate[killNum] / 1000)
func ubCalcPoints(cfg *UBActivityConfig, realmsID, killNum int32) float64 {
	if realmsID <= 0 {
		realmsID = 1
	}
	base := float64(realmsID)
	if cfg != nil && len(cfg.PointParam) >= 3 {
		base = cfg.PointParam[0] + (cfg.PointParam[1]/1000.0)*math.Pow(float64(realmsID), cfg.PointParam[2]/1000.0)
	}
	rate := 1000.0
	if cfg != nil && len(cfg.PointRateParam) > 0 {
		idx := int(killNum)
		if idx < 0 {
			idx = 0
		}
		if idx >= len(cfg.PointRateParam) {
			idx = len(cfg.PointRateParam) - 1
		}
		if cfg.PointRateParam[idx] > 0 {
			rate = cfg.PointRateParam[idx]
		}
	}
	return math.Floor(base * rate / 1000.0)
}

func ubMaxPointRate(cfg *UBActivityConfig) float64 {
	if cfg == nil || len(cfg.PointRateParam) == 0 {
		return 1000.0
	}
	mx := cfg.PointRateParam[0]
	for _, r := range cfg.PointRateParam {
		if r > mx {
			mx = r
		}
	}
	return mx
}

func ubCurPointRate(cfg *UBActivityConfig, killNum int32) float64 {
	if cfg == nil || len(cfg.PointRateParam) == 0 {
		return 1000.0
	}
	idx := int(killNum)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cfg.PointRateParam) {
		idx = len(cfg.PointRateParam) - 1
	}
	return cfg.PointRateParam[idx]
}

// ubEstimateRemainingFights simulates DebuffCutParam from killNum onward until tired <= 0.
func ubEstimateRemainingFights(cfg *UBActivityConfig, tired, killNum int32) int {
	if tired <= 0 {
		return 0
	}
	if cfg == nil || len(cfg.DebuffCutParam) == 0 {
		return int(tired/10) + 1
	}
	rem := int(tired)
	fights := 0
	idx := int(killNum)
	for rem > 0 && fights < 50 {
		cut := int(cfg.DebuffCutParam[len(cfg.DebuffCutParam)-1])
		if idx >= 0 && idx < len(cfg.DebuffCutParam) {
			cut = int(cfg.DebuffCutParam[idx])
		}
		if cut <= 0 {
			cut = 10
		}
		rem -= cut
		fights++
		idx++
	}
	return fights
}

// ubPickBestTarget chooses the optimal opponent among targetInfoList (up to 3 rivals)
// to maximize total score across the whole match:
//   - Early low-multiplier rounds: preserve HP & guarantee streak (super-safe targets first).
//   - High-multiplier rounds / final 1-3 fights before tired==0: maximize realmsId (points)
//     among safe-to-beat rivals.
//   - When all rivals are strong (> safe threshold): pick the lowest FightValue rival
//     to maximize survival chance instead of dying for 0 points.
func ubPickBestTarget(cfg *UBActivityConfig, ci *UBChallengeInfo) (UBTarget, string) {
	if ci == nil || len(ci.Targets) == 0 {
		return UBTarget{}, "no-target"
	}
	if len(ci.Targets) == 1 {
		return ci.Targets[0], "only-target"
	}

	hpRatio := 1.0
	if ci.MaxHP > 0 && ci.CurHP > 0 {
		hpRatio = ci.CurHP / ci.MaxHP
		if hpRatio > 1.0 {
			hpRatio = 1.0
		}
	}
	remFights := ubEstimateRemainingFights(cfg, ci.Tired, ci.KillNum)
	curRate := ubCurPointRate(cfg, ci.KillNum)
	maxRate := ubMaxPointRate(cfg)
	highMultPhase := remFights <= 3 || ci.KillNum >= 4 || (maxRate > 0 && curRate >= maxRate*0.80)

	safeRatio := 0.85
	if hpRatio < 0.30 {
		safeRatio = 0.60
	} else if hpRatio < 0.50 {
		safeRatio = 0.72
	}
	if remFights <= 2 && hpRatio >= 0.35 {
		safeRatio = 0.95
	}

	type scored struct {
		t   UBTarget
		pts float64
	}
	var safe, superSafe, all []scored
	for _, t := range ci.Targets {
		sc := scored{t: t, pts: ubCalcPoints(cfg, t.RealmsID, ci.KillNum)}
		all = append(all, sc)
		if ci.MyPower <= 0 || t.FightValue <= ci.MyPower*safeRatio {
			safe = append(safe, sc)
		}
		if ci.MyPower > 0 && t.FightValue <= ci.MyPower*0.65 {
			superSafe = append(superSafe, sc)
		}
	}

	// Case 1: High-multiplier phase or near tired exhaustion -> max points among safe targets.
	if highMultPhase && len(safe) > 0 {
		sort.Slice(safe, func(i, j int) bool {
			if safe[i].pts != safe[j].pts {
				return safe[i].pts > safe[j].pts
			}
			return safe[i].t.FightValue < safe[j].t.FightValue
		})
		return safe[0].t, fmt.Sprintf("high-mult(pts=%.0f)", safe[0].pts)
	}

	// Case 2: Early ramp-up phase -> prefer highest-point super-safe target to preserve HP & push multiplier fast.
	if len(superSafe) > 0 {
		sort.Slice(superSafe, func(i, j int) bool {
			if superSafe[i].pts != superSafe[j].pts {
				return superSafe[i].pts > superSafe[j].pts
			}
			return superSafe[i].t.FightValue < superSafe[j].t.FightValue
		})
		return superSafe[0].t, fmt.Sprintf("ramp-super-safe(pts=%.0f)", superSafe[0].pts)
	}

	// Case 3: Early phase, no super-safe target, but safe targets exist -> lowest FightValue to keep HP healthy.
	if len(safe) > 0 {
		sort.Slice(safe, func(i, j int) bool {
			if safe[i].t.FightValue != safe[j].t.FightValue {
				return safe[i].t.FightValue < safe[j].t.FightValue
			}
			return safe[i].pts > safe[j].pts
		})
		return safe[0].t, fmt.Sprintf("ramp-safe-weakest(pts=%.0f)", safe[0].pts)
	}

	// Case 4: All rivals exceed safe threshold -> pick lowest FightValue for best win chance.
	sort.Slice(all, func(i, j int) bool {
		if all[i].t.FightValue != all[j].t.FightValue {
			return all[i].t.FightValue < all[j].t.FightValue
		}
		return all[i].pts > all[j].pts
	})
	return all[0].t, fmt.Sprintf("survival-weakest(pts=%.0f)", all[0].pts)
}

// ---- Mall Classification (Free & Tiên Ngọc packs only, shopType=39) --------

type ubPackInfo struct {
	MallID    int32
	IsFree    bool
	IsAD      bool
	IsJade    bool
	JadeCost  int64
	Remaining int64
}

func ubClassifyGiftPacks(cfg *UBActivityConfig) []ubPackInfo {
	if cfg == nil {
		return nil
	}
	var out []ubPackInfo
	for _, mc := range cfg.MallCfgs {
		mt := mc.GetMallTempMsg()
		if mt == nil {
			continue
		}
		if mt.GetShopType() != ubMallTypeGift {
			continue
		}
		// Exclude Fund mall rows (param[2] == "1")
		pParts := strings.Split(mt.GetParam(), "|")
		if len(pParts) >= 3 && strings.TrimSpace(pParts[2]) == "1" {
			continue
		}
		pr := strings.TrimSpace(mt.GetPrice())
		isFree := pr == "" || pr == "0" || strings.HasSuffix(pr, "=0")
		isJade := false
		var jadeCost int64
		if !isFree && strings.HasPrefix(pr, "100000=") {
			if c, err := strconv.ParseInt(strings.TrimPrefix(pr, "100000="), 10, 64); err == nil && c > 0 {
				isJade = true
				jadeCost = c
			}
		}
		if !isFree && !isJade {
			continue // cash recharge pack — NEVER touch
		}
		isAD := isFree && len(pParts) > 0 && strings.TrimSpace(pParts[0]) != "" && strings.TrimSpace(pParts[0]) != "0"
		limit := int64(mt.GetBuyLimit())
		if limit <= 0 {
			limit = 1
		}
		bought := cfg.MallBuyCount[mt.GetId()]
		rem := limit - bought
		if rem <= 0 {
			continue
		}
		out = append(out, ubPackInfo{
			MallID:    mt.GetId(),
			IsFree:    isFree,
			IsAD:      isAD,
			IsJade:    isJade,
			JadeCost:  jadeCost,
			Remaining: rem,
		})
	}
	return out
}

func ubCalcFreeEnergy(cfg *UBActivityConfig, pi *UBPlayerInfo, nowMs int64) int32 {
	if pi == nil {
		return 0
	}
	limit := int32(4)
	intervalSec := int64(7200)
	if cfg != nil {
		if cfg.FreeEnergyLimit > 0 {
			limit = cfg.FreeEnergyLimit
		}
		if cfg.FreeEnergyTime > 0 {
			intervalSec = cfg.FreeEnergyTime
		}
	}
	if pi.Energy >= limit {
		return pi.Energy
	}
	if pi.LastRefreshTime <= 0 || intervalSec <= 0 {
		return pi.Energy
	}
	elapsedSec := (nowMs - pi.LastRefreshTime) / 1000
	if elapsedSec <= 0 {
		return pi.Energy
	}
	restore := int32(elapsedSec / intervalSec)
	total := pi.Energy + restore
	if total > limit {
		total = limit
	}
	return total
}

func ubRecomputeSnapLocked(st *ubPlayerState) {
	nowMs := time.Now().UnixMilli()
	s := st.snap
	if st.cfg != nil {
		s.ActivityID = st.cfg.ActivityID
		s.FreeMax = st.cfg.FreeEnergyLimit
		freeLeft, jadeLeft := 0, 0
		for _, pk := range ubClassifyGiftPacks(st.cfg) {
			if pk.IsFree && !pk.IsAD {
				freeLeft += int(pk.Remaining)
			} else if pk.IsJade {
				jadeLeft += int(pk.Remaining)
			}
		}
		s.FreePackLeft = freeLeft
		s.JadePackLeft = jadeLeft
	}
	if st.info != nil {
		s.Synced = true
		s.Qualified = true
		s.Score = st.info.Score
		s.Rank = st.info.Rank
		s.HistoryScore = st.info.HistoryScore
		s.FreeEnergy = ubCalcFreeEnergy(st.cfg, st.info, nowMs)
		if st.info.Challenge != nil {
			s.InMatch = true
			s.MatchKills = st.info.Challenge.KillNum
			s.MatchTired = st.info.Challenge.Tired
			s.MatchPoints = st.info.Challenge.TotalKillScore
			s.TargetUnion = st.info.Challenge.TargetUnionName
		} else {
			s.InMatch = false
			s.MatchKills = 0
			s.MatchTired = 0
			s.MatchPoints = 0
			s.TargetUnion = ""
		}
	}
	s.UpdatedAt = time.Now()
	st.snap = s
}

// ---- Network Operations ----------------------------------------------------

func (p *Player) ubResolveActivityID() (int32, bool) {
	if aid, ok := p.activeIDForType(unionBattleActType); ok && aid > 0 {
		return aid, true
	}
	// Also allow DrawReward / show window if event just entered settlement
	nowMs := time.Now().UnixMilli()
	for _, e := range p.ActList.snapshot() {
		if e.Type == unionBattleActType && e.BeginShowTime <= nowMs && nowMs < e.EndShowTime {
			return e.ActivityID, true
		}
	}
	return 0, false
}

// UnionBattleSync pulls 21003 config and calls 205301 UnionBattleEnterReq.
func (p *Player) UnionBattleSync() string {
	aid, ok := p.ubResolveActivityID()
	if !ok {
		return "Loạn Đấu Bang hiện chưa mở"
	}
	p.activityPull(aid)
	time.Sleep(300 * time.Millisecond)

	var req []byte
	req = pwVarintField(req, 1, uint64(aid))
	raw, err := p.dailyRoundTrip(UB_ENTER_CMD, SERVER_UB_ENTER, req, 5*time.Second)
	if err != nil {
		return "Đồng bộ lỗi: " + err.Error()
	}
	ret, pi, _, _, _ := ubParseCommonRsp(raw)
	if ret != 0 {
		return fmt.Sprintf("Vào Loạn Đấu Bang bị từ chối (mã %d)", ret)
	}
	st := ubStateOf(p)
	st.mu.Lock()
	st.info = pi
	st.snap.ActivityID = aid
	ubRecomputeSnapLocked(st)
	snap := st.snap
	st.mu.Unlock()
	return fmt.Sprintf("Đồng bộ OK — Điểm %d (Hạng #%d) · Lượt free %d/%d · Gói free %d / Ngọc %d",
		snap.Score, snap.Rank, snap.FreeEnergy, snap.FreeMax, snap.FreePackLeft, snap.JadePackLeft)
}

// UnionBattleClaimMilestones claims all Personal (103), Union (104 via 205310),
// Fund free (189), Cross-recharge (84), and Rank (21006) rewards.
func (p *Player) UnionBattleClaimMilestones() string {
	aid, ok := p.ubResolveActivityID()
	if !ok {
		return "Loạn Đấu Bang hiện chưa mở"
	}
	_ = p.UnionBattleSync()
	st := ubStateOf(p)
	st.mu.Lock()
	cfg := st.cfg
	pi := st.info
	st.mu.Unlock()
	if cfg == nil {
		return "Chưa đọc được cấu hình sự kiện (21003)"
	}

	// 1. Standard sweep: 21045 (84) + 21033 + 21022 (103, 189) + 21006 (rank 1 & 2)
	stdSent := p.BlindSweepAchievementsAndRanks(aid, cfg.CondCfgs)

	// 2. Explicit 21004 single-claim for 103 & 189 not yet marked claimed
	singleSent := 0
	for _, c := range cfg.CondCfgs {
		ct := c.GetType()
		cid := c.GetConditionId()
		if ct != ubCondTypePlayer && ct != ubCondTypeFund {
			continue
		}
		if cd := cfg.CondData[cid]; cd != nil && cd.GetIsGetReward() {
			continue
		}
		req, err := pb.Marshal(&proto.ReqGetActivityConditionReward{
			ActivityId:  pb.Int32(aid),
			ConditionId: pb.Int32(cid),
		})
		if err == nil {
			p.write(pack.Pack(ACTIVITY_COND_REWARD_CMD, req, p.UID))
			singleSent++
			time.Sleep(40 * time.Millisecond)
		}
	}

	// 3. Union Achievements (type == 104) via dedicated opcode 205310
	unionClaimed := 0
	for _, c := range cfg.CondCfgs {
		if c.GetType() != ubCondTypeUnion {
			continue
		}
		cid := c.GetConditionId()
		if pi != nil && pi.ReceivedCondIDs[cid] {
			continue
		}
		// If we know target param[0] and unionMatchTimes is strictly below it, skip
		if pi != nil && len(c.GetParam()) > 0 {
			if need, err := strconv.Atoi(strings.TrimSpace(c.GetParam()[0])); err == nil && need > 0 && int(pi.UnionMatchTimes) < need {
				continue
			}
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, uint64(cid))
		raw, err := p.dailyRoundTrip(UB_RECEIVE_UNION_RWD_CMD, SERVER_UB_RECEIVE_UNION_RWD, req, 4*time.Second)
		if err == nil {
			ret, newPI, _, _, _ := ubParseCommonRsp(raw)
			if ret == 0 {
				unionClaimed++
				if newPI != nil {
					pi = newPI
					st.mu.Lock()
					st.info = newPI
					ubRecomputeSnapLocked(st)
					st.mu.Unlock()
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Sprintf("Đã quét quà mốc (Cá nhân/Quỹ/BXH: %d+%d gói, Thành tựu Bang: +%d mốc)", stdSent, singleSent, unionClaimed)
}

// UnionBattleBuyPacks buys Free packs (0đ) and/or Tiên Ngọc packs from shopType=39.
func (p *Player) UnionBattleBuyPacks(buyFree, buyJade bool) string {
	if !buyFree && !buyJade {
		return "Chưa chọn loại gói cần mua"
	}
	aid, ok := p.ubResolveActivityID()
	if !ok {
		return "Loạn Đấu Bang hiện chưa mở"
	}
	p.activityPull(aid)
	time.Sleep(300 * time.Millisecond)

	st := ubStateOf(p)
	st.mu.Lock()
	cfg := st.cfg
	st.mu.Unlock()
	if cfg == nil {
		return "Chưa đọc được cấu hình cửa hàng (21003)"
	}

	packs := ubClassifyGiftPacks(cfg)
	boughtFree, boughtJade := 0, 0
	var spentJade int64
	for _, pk := range packs {
		if pk.IsFree && !pk.IsAD && buyFree {
			for i := int64(0); i < pk.Remaining && i < 20; i++ {
				req, err := pb.Marshal(&proto.ReqBuyActivityGoods{
					ActivityId:  aid,
					MallId:      pk.MallID,
					Count:       1,
					IsUseADTime: false,
				})
				if err != nil {
					break
				}
				p.write(pack.Pack(ACTIVITY_BUY_GOODS_CMD, req, p.UID))
				boughtFree++
				time.Sleep(60 * time.Millisecond)
			}
		} else if pk.IsJade && buyJade {
			for i := int64(0); i < pk.Remaining && i < 20; i++ {
				req, err := pb.Marshal(&proto.ReqBuyActivityGoods{
					ActivityId:  aid,
					MallId:      pk.MallID,
					Count:       1,
					IsUseADTime: false,
				})
				if err != nil {
					break
				}
				p.write(pack.Pack(ACTIVITY_BUY_GOODS_CMD, req, p.UID))
				boughtJade++
				spentJade += pk.JadeCost
				time.Sleep(70 * time.Millisecond)
			}
		}
	}
	p.activityPull(aid)
	return fmt.Sprintf("Mua gói xong: +%d gói Free, +%d gói Ngọc (tối đa %d Ngọc)", boughtFree, boughtJade, spentJade)
}

// UnionBattleRunOptimalFight plays Loạn Đấu Bang rounds using the optimal scoring AI
// (opening buff -> mid-match buff -> dynamic target selection -> repeat until out of free/allowed turns).
func (p *Player) UnionBattleRunOptimalFight(opts UBFightOpts) string {
	aid, ok := p.activeIDForType(unionBattleActType)
	if !ok || aid <= 0 {
		return "Loạn Đấu Bang chưa vào giai đoạn Khiêu Chiến"
	}
	if opts.MaxRounds <= 0 {
		opts.MaxRounds = 20
	}
	if opts.OpenBuffMode < 0 || opts.OpenBuffMode > 2 {
		opts.OpenBuffMode = 0
	}

	_ = p.UnionBattleSync()
	st := ubStateOf(p)
	st.mu.Lock()
	cfg := st.cfg
	pi := st.info
	st.mu.Unlock()
	if pi == nil {
		return "Tài khoản chưa đủ điều kiện tham gia Loạn Đấu Bang (cần Bang ≥ 10 người)"
	}

	roundsPlayed := 0
	totalFights := 0
	totalWins := 0
	totalScoreGain := int32(0)
	stopReason := ""

	for roundsPlayed < opts.MaxRounds {
		if !p.Running {
			stopReason = "mất kết nối"
			break
		}
		// Step 1: If not currently in a match, start one via 205303
		if pi.Challenge == nil {
			freeLeft := ubCalcFreeEnergy(cfg, pi, time.Now().UnixMilli())
			var targetID int64
			itemTimes := pi.ItemChallengeTimes
			multiple := int32(1)
			if freeLeft > 0 {
				targetID = 0
			} else if opts.UseOrderItem {
				targetID = 0
				itemTimes = -1
			} else if opts.UseChallengeItem {
				// Pull union battle reports (type=1 Union, fallback type=0 All)
				rivalID := p.ubPickReportTarget(aid)
				if rivalID <= 0 {
					stopReason = "hết lượt free & không có mục tiêu Chiến Báo"
					break
				}
				targetID = rivalID
			} else {
				stopReason = "hết lượt miễn phí"
				break
			}

			var mreq []byte
			mreq = pwVarintField(mreq, 1, uint64(aid))
			mreq = pwVarintField(mreq, 2, uint64(targetID))
			mreq = pwVarintField(mreq, 3, uint64(itemTimes))
			mreq = pwVarintField(mreq, 4, uint64(multiple))
			mraw, err := p.dailyRoundTrip(UB_MATCH_CMD, SERVER_UB_MATCH, mreq, 5*time.Second)
			if err != nil {
				stopReason = "lỗi ghép cặp: " + err.Error()
				break
			}
			mret, newPI, _, _, _ := ubParseCommonRsp(mraw)
			if mret != 0 || newPI == nil || newPI.Challenge == nil {
				stopReason = fmt.Sprintf("ghép cặp dừng (mã %d)", mret)
				break
			}
			pi = newPI
			st.mu.Lock()
			st.info = pi
			ubRecomputeSnapLocked(st)
			st.mu.Unlock()
			time.Sleep(120 * time.Millisecond)
		}

		roundsPlayed++

		// Step 2: Inside active match — loop until roundResult != nil or Challenge == nil
		for step := 0; step < 40 && pi.Challenge != nil; step++ {
			if !p.Running {
				break
			}
			ci := pi.Challenge

			// 2a. Opening Buff (205307) if openBuyBuffIndex == -1
			if ci.OpenBuyBuffIndex == -1 {
				buffIdx := opts.OpenBuffMode
				// Verify cost if OpenBuffMode == 0 (free only)
				canBuy := true
				if buffIdx == 0 && cfg != nil && len(cfg.BuffStartCost) > 0 && cfg.BuffStartCost[0].Count > 0 {
					canBuy = false
				}
				if canBuy {
					var breq []byte
					breq = pwVarintField(breq, 1, uint64(aid))
					breq = pwVarintField(breq, 2, uint64(buffIdx))
					breq = pwVarintField(breq, 3, uint64(ci.Multiple))
					if braw, err := p.dailyRoundTrip(UB_BUY_BUFF_CMD, SERVER_UB_BUY_BUFF, breq, 4*time.Second); err == nil {
						bret, newPI, _, _, _ := ubParseCommonRsp(braw)
						if bret == 0 && newPI != nil {
							pi = newPI
							ci = pi.Challenge
						} else if bret != 0 && buffIdx > 0 {
							// Fallback to free buff index 0 if out of jade
							var freq []byte
							freq = pwVarintField(freq, 1, uint64(aid))
							freq = pwVarintField(freq, 2, 0)
							freq = pwVarintField(freq, 3, uint64(ci.Multiple))
							if fraw, ferr := p.dailyRoundTrip(UB_BUY_BUFF_CMD, SERVER_UB_BUY_BUFF, freq, 4*time.Second); ferr == nil {
								if fret, fpi, _, _, _ := ubParseCommonRsp(fraw); fret == 0 && fpi != nil {
									pi = fpi
									ci = pi.Challenge
								}
							}
						}
					}
					time.Sleep(100 * time.Millisecond)
				}
			}
			if ci == nil {
				break
			}

			// 2b. Mid-match streak buff (205308) if unSelectBuffList is non-empty
			for ci != nil && ci.UnselectBuffCnt > 0 {
				var sreq []byte
				sreq = pwVarintField(sreq, 1, uint64(aid))
				sreq = pwVarintField(sreq, 2, 0)
				sraw, err := p.dailyRoundTrip(UB_SELECT_BUFF_CMD, SERVER_UB_SELECT_BUFF, sreq, 4*time.Second)
				if err != nil {
					break
				}
				sret, newPI, _, _, _ := ubParseCommonRsp(sraw)
				if sret != 0 || newPI == nil {
					break
				}
				pi = newPI
				ci = pi.Challenge
				time.Sleep(80 * time.Millisecond)
			}
			if ci == nil || len(ci.Targets) == 0 {
				break
			}

			// 2c. Pick optimal target from targetInfoList
			best, reason := ubPickBestTarget(cfg, ci)
			if best.PlayerID <= 0 {
				break
			}
			log.Printf("[%s] [LoanDauBang] Lượt #%d trận %d (tired=%d kill=%d) -> đánh %s (Lv.%d YL=%.0f) [%s]",
				p.Username, roundsPlayed, step+1, ci.Tired, ci.KillNum, best.NickName, best.RealmsID, best.FightValue, reason)

			var creq []byte
			creq = pwVarintField(creq, 1, uint64(aid))
			creq = pwVarintField(creq, 2, uint64(best.PlayerID))
			creq = pwVarintField(creq, 3, 0) // autoType = 0 (manual optimal target)
			craw, err := p.dailyRoundTrip(UB_CHALLENGE_CMD, SERVER_UB_CHALLENGE, creq, 5*time.Second)
			if err != nil {
				stopReason = "lỗi đánh trận: " + err.Error()
				break
			}
			cret, newPI, win, addScore, roundEnded := ubParseCommonRsp(craw)
			if cret != 0 {
				stopReason = fmt.Sprintf("đánh trận dừng (mã %d)", cret)
				if newPI != nil {
					pi = newPI
				}
				break
			}
			totalFights++
			if win {
				totalWins++
			}
			totalScoreGain += addScore
			if newPI != nil {
				pi = newPI
				st.mu.Lock()
				st.info = pi
				ubRecomputeSnapLocked(st)
				st.mu.Unlock()
			}
			time.Sleep(160 * time.Millisecond)
			if roundEnded || pi.Challenge == nil {
				break
			}
		}
	}

	if stopReason != "" {
		stopReason = " (" + stopReason + ")"
	}
	return fmt.Sprintf("Loạn Đấu Bang xong: %d lượt ghép · %d/%d trận thắng · +%d điểm%s",
		roundsPlayed, totalWins, totalFights, totalScoreGain, stopReason)
}

func (p *Player) ubPickReportTarget(aid int32) int64 {
	for _, rtype := range []int32{1, 0} {
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, uint64(rtype))
		raw, err := p.dailyRoundTrip(UB_GET_REPORT_CMD, SERVER_UB_GET_REPORT, req, 4*time.Second)
		if err != nil {
			continue
		}
		ret, ids := ubParseReportTargets(raw)
		if ret == 0 && len(ids) > 0 {
			return ids[0]
		}
	}
	return 0
}

// ---- Web Page & Actions (/ev/loandaubang) ----------------------------------

func (t *TeleBot) webUnionBattlePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webUnionBattleAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/loandaubang", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	type row struct {
		U      model.User
		Online bool
		Snap   UBSnapshot
	}
	var rows []row
	onN := 0
	for _, a := range accs {
		var pl *Player
		var snap UBSnapshot
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					pl = p
					onN++
					snap = p.UnionBattleSnapshotOf()
				}
			}
		}
		rows = append(rows, row{U: a, Online: pl != nil, Snap: snap})
	}
	t.webRender(w, r, "ev_unionbattle", chatID, u, webCSRFOf(r), map[string]any{
		"Rows": rows, "OnlineN": onN, "TotalN": len(rows),
	})
}

func (t *TeleBot) webUnionBattleAction(r *http.Request, chatID int64, leaderID string) string {
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	buffMode, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("buff_mode")))
	useOrder := r.FormValue("use_order") == "1"
	useChallenge := r.FormValue("use_challenge") == "1"
	buyFree := r.FormValue("buy_free") == "1"
	buyJade := r.FormValue("buy_jade") == "1"

	opts := UBFightOpts{
		UseOrderItem:     useOrder,
		UseChallengeItem: useChallenge,
		OpenBuffMode:     buffMode,
		MaxRounds:        20,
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
		var list []struct {
			pl *Player
			un string
		}
		for _, a := range accs {
			pl, _ := getOnline(a.ID)
			if pl == nil {
				continue
			}
			list = append(list, struct {
				pl *Player
				un string
			}{pl: pl, un: a.Username})
		}
		if len(list) == 0 {
			return "Không có tài khoản nào đang online."
		}
		go func() {
			sem := make(chan struct{}, 32)
			for _, item := range list {
				sem <- struct{}{}
				go func(p *Player, un string) {
					defer func() { <-sem }()
					t.pushNotify(chatID, un+" (Loạn Đấu Bang): "+fn(p))
				}(item.pl, item.un)
			}
		}()
		return fmt.Sprintf("Đang chạy [%s] song song (tối đa 32 acc) cho %d tài khoản online.", lbl, len(list))
	}
	forOne := func(lbl string, fn func(*Player) string) string {
		pl, acc := getOnline(accID)
		if pl == nil {
			return "Tài khoản chưa online."
		}
		go func(p *Player, un string) { t.pushNotify(chatID, un+" (Loạn Đấu Bang): "+fn(p)) }(pl, acc.Username)
		return fmt.Sprintf("Đang chạy [%s] cho %s.", lbl, acc.Username)
	}

	runFull := func(p *Player) string {
		var parts []string
		if buyFree || buyJade {
			parts = append(parts, p.UnionBattleBuyPacks(buyFree, buyJade))
		}
		parts = append(parts, p.UnionBattleRunOptimalFight(opts))
		parts = append(parts, p.UnionBattleClaimMilestones())
		return strings.Join(parts, " | ")
	}

	switch act {
	case "sync_all":
		return forAll("Đồng bộ", func(p *Player) string { return p.UnionBattleSync() })
	case "sync_one":
		return forOne("Đồng bộ", func(p *Player) string { return p.UnionBattleSync() })
	case "claim_all":
		return forAll("Nhận quà mốc", func(p *Player) string { return p.UnionBattleClaimMilestones() })
	case "claim_one":
		return forOne("Nhận quà mốc", func(p *Player) string { return p.UnionBattleClaimMilestones() })
	case "buy_free_all":
		return forAll("Mua gói Free", func(p *Player) string { return p.UnionBattleBuyPacks(true, false) })
	case "buy_jade_all":
		return forAll("Mua gói Ngọc", func(p *Player) string { return p.UnionBattleBuyPacks(false, true) })
	case "buy_both_all":
		return forAll("Mua gói Free + Ngọc", func(p *Player) string { return p.UnionBattleBuyPacks(true, true) })
	case "fight_all":
		return forAll("Đánh tối ưu", func(p *Player) string { return p.UnionBattleRunOptimalFight(opts) })
	case "fight_one":
		return forOne("Đánh tối ưu", func(p *Player) string { return p.UnionBattleRunOptimalFight(opts) })
	case "full_all":
		return forAll("Full Loạn Đấu Bang", runFull)
	case "full_one":
		return forOne("Full Loạn Đấu Bang", runFull)
	default:
		return "Hành động không hợp lệ."
	}
}
