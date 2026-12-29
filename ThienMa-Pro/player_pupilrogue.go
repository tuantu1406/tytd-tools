package tytd_go

import (
	"fmt"
	"log"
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

// Thí Luyện Đệ Tử (PupilRogue / PupilExplore — SystemName-304, opcodes 230401..230438).
const (
	pupilRogueActType  int32 = 304
	prMallTypePupil    int32 = 120 // MALL_TYPE_PUPIL_ROGUE / MALL_TYPE_PUPIL_ROGUE_PRESENT

	// Client->Server command hex (2304xx)
	PR_ADVENTURE_CMD         = "00038401" // 230401 EnterAdventureReq
	PR_RANDOM_PUPIL_CMD      = "00038402" // 230402 RandomExplorePupiReq
	PR_START_CMD             = "00038403" // 230403 ExploreStartReq
	PR_GIVE_UP_CMD           = "00038404" // 230404 ExploreGiveUpReq
	PR_NEXT_DAY_CMD          = "00038405" // 230405 ExploreNextDayReq
	PR_TRAVEL_START_CMD      = "00038406" // 230406 ExploreTravelStartReq
	PR_TRAVEL_PASS_CMD       = "00038408" // 230408 ExploreTravelPassTodayReq
	PR_RELOAD_SKILL_CMD      = "00038409" // 230409 ExploreReloadSkillReq
	PR_CHOOSE_SKILL_CMD      = "0003840a" // 230410 ExploreChooseSkillReq
	PR_DIRECT_BOSS_CMD       = "0003840b" // 230411 ExploreDirectFightBossReq
	PR_BATTLE_CMD            = "0003840c" // 230412 ExploreHandleEventBattleReq
	PR_SPRING_WATER_CMD      = "0003840d" // 230413 ExploreHandleEventSpringWaterReq
	PR_RECT_TURNTABLE_CMD    = "0003840e" // 230414 ExploreHandleEventRectTurntableReq
	PR_WANDER_MONSTER_CMD    = "0003840f" // 230415 ExploreHandleEventWanderMonsterReq
	PR_MULTI_DECIDE_CMD      = "00038410" // 230416 ExploreHandleEventMultiDecideReq
	PR_WAGER_CMD             = "00038411" // 230417 ExploreHandleEventWagerReq
	PR_ORDINARY_CMD          = "00038412" // 230418 ExploreHandleOrdinaryReq
	PR_ROUND_TURNTABLE_CMD   = "00038413" // 230419 ExploreHandleEventRoundTurntableReq
	PR_TEXT_CMD              = "00038414" // 230420 ExploreHandleEventTextReq
	PR_MAGIC_BOOK_CMD        = "00038415" // 230421 ExploreHandleEventMagicBookReq
	PR_CUT_TREE_CMD          = "00038416" // 230422 ExploreHandleEventCutTreeReq
	PR_GET_SECT_CMD          = "00038417" // 230423 PupilExploreGetSectMsgReq
	PR_LV_UP_SECT_CMD        = "00038418" // 230424 PupilExploreLvUpSectReq
	PR_SKILL_UPGRADE_CMD     = "00038419" // 230425 ExploreHandleEventSkillUpgradeReq
	PR_DESTINY_CMD           = "0003841a" // 230426 ExploreHandleEventDestinyReq
	PR_SKILL_SELECT_CMD      = "0003841b" // 230427 ExploreHandleEventSkillSelectReq
	PR_REWARD_CMD            = "0003841c" // 230428 ExploreHandleEventRewardReq
	PR_EXCHANGE_CMD          = "0003841d" // 230429 ExploreHandleEventExchangeReq
	PR_BOSS_CHOOSE_SKILL_CMD = "0003841e" // 230430 BossChallengeChooseSkillReq
	PR_BOSS_BATTLE_CMD       = "0003841f" // 230431 BossChallengeBattleReq
	PR_SKILL_SWAP_CMD        = "00038422" // 230434 ExploreHandleEventSkillSwapReq
	PR_CHOOSE_ENEMY_CMD      = "00038423" // 230435 ExploreHandleEventChoseEnemyReq
	PR_TRAVEL_SKIP_CMD       = "00038424" // 230436 ExploreTravelSkipReq
	PR_BOSS_RELOAD_SKILL_CMD = "00038425" // 230437 BossChallengeReloadSkillReq
	PR_CONTINUOUS_SKILL_CMD  = "00038426" // 230438 ExploreHandleEventContinuousSkillReq

	// Server->Client response hex (opcode - 200000 = 304xx -> 76c1..76e6)
	SERVER_PR_ADVENTURE         = "76c1"
	SERVER_PR_RANDOM_PUPIL      = "76c2"
	SERVER_PR_START             = "76c3"
	SERVER_PR_GIVE_UP           = "76c4"
	SERVER_PR_NEXT_DAY          = "76c5"
	SERVER_PR_TRAVEL_START      = "76c6"
	SERVER_PR_TRAVEL_PASS       = "76c8"
	SERVER_PR_RELOAD_SKILL      = "76c9"
	SERVER_PR_CHOOSE_SKILL      = "76ca"
	SERVER_PR_DIRECT_BOSS       = "76cb"
	SERVER_PR_BATTLE            = "76cc"
	SERVER_PR_SPRING_WATER      = "76cd"
	SERVER_PR_RECT_TURNTABLE    = "76ce"
	SERVER_PR_WANDER_MONSTER    = "76cf"
	SERVER_PR_MULTI_DECIDE      = "76d0"
	SERVER_PR_WAGER             = "76d1"
	SERVER_PR_ORDINARY          = "76d2"
	SERVER_PR_ROUND_TURNTABLE   = "76d3"
	SERVER_PR_TEXT              = "76d4"
	SERVER_PR_MAGIC_BOOK        = "76d5"
	SERVER_PR_CUT_TREE          = "76d6"
	SERVER_PR_GET_SECT          = "76d7"
	SERVER_PR_LV_UP_SECT        = "76d8"
	SERVER_PR_SKILL_UPGRADE     = "76d9"
	SERVER_PR_DESTINY           = "76da"
	SERVER_PR_SKILL_SELECT      = "76db"
	SERVER_PR_REWARD            = "76dc"
	SERVER_PR_EXCHANGE          = "76dd"
	SERVER_PR_BOSS_CHOOSE_SKILL = "76de"
	SERVER_PR_BOSS_BATTLE       = "76df"
	SERVER_PR_SKILL_SWAP        = "76e2"
	SERVER_PR_CHOOSE_ENEMY      = "76e3"
	SERVER_PR_TRAVEL_SKIP       = "76e4"
	SERVER_PR_BOSS_RELOAD_SKILL = "76e5"
	SERVER_PR_CONTINUOUS_SKILL  = "76e6"
)

type PRSkillMeta struct {
	ID         int32
	Name       string
	Star       int32
	Type       int32 // sect/category
	LittleType int32
	MaxLevel   int32
}

type PRPupil struct {
	ConfigID int32
	PupilID  int32
	Quality  int32
	Skills   []int32
}

type PREvent struct {
	Day     int32
	Type    int32 // ExploreEventType (1..18)
	EventID int32
	Data    []byte
	State   int32 // 0=Undo, 1=Finish
}

type PRStage struct {
	StageID          int32
	Day              int32
	Lv               int32
	HP               int64
	MaxHP            int64
	CurEvent         *PREvent
	OwnedSkills      map[int32]int32 // skillId -> lv
	ReloadSkillNum   int32
	ReloadSkillLimit int32
}

type PRBossRound struct {
	Round        int32
	SkillIDs     []int32
	CanChooseNum int32
	Chosen       []int32
}

type PRBossChallenge struct {
	CurRound         int32
	TotalRound       int32
	Rounds           []PRBossRound
	ReloadSkillNum   int32
	ReloadSkillLimit int32
}

type PRPlayerData struct {
	CurStageID       int32
	CurStageDays     int32
	Energy           int32
	LeftRefreshTimes int32
	PupilList        []PRPupil
	PlayingStage     *PRStage
	InTravel         bool
	BossChallenge    *PRBossChallenge
}

type PRSnapshot struct {
	Synced       bool
	Open         bool
	Window       string
	ActivityID   int32
	CurStageID   int32
	Energy       int32
	InStage      bool
	StageDay     int32
	InTravel     bool
	SectLevels   map[int32]int32 // 1..5
	SectSummary  string
	MaxBossDmg   int64
	FreePackLeft int
	JadePackLeft int
	UpdatedAt    time.Time
}

type PRActivityCfg struct {
	ActivityID   int32
	CondCfgs     []*proto.ActivityConditionConfig
	MallCfgs     []*proto.ActivityMallConfig
	MallBuyCount map[int32]int64
	Skills       map[int32]PRSkillMeta
	TotalStages  int32
	UpdatedAt    time.Time
}

type prPlayerState struct {
	mu    sync.Mutex
	cfg   *PRActivityCfg
	data  *PRPlayerData
	sects map[int32]int32
	snap  PRSnapshot
}

var prStore sync.Map // *Player -> *prPlayerState

func prStateOf(p *Player) *prPlayerState {
	if v, ok := prStore.Load(p); ok {
		return v.(*prPlayerState)
	}
	st := &prPlayerState{sects: map[int32]int32{}}
	actual, _ := prStore.LoadOrStore(p, st)
	return actual.(*prPlayerState)
}

func (p *Player) PupilRogueSnapshotOf() PRSnapshot {
	st := prStateOf(p)
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.snap
	nowMs := time.Now().UnixMilli()
	for _, e := range p.ActList.snapshot() {
		if e.Type == pupilRogueActType {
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

// prMergeConfig caches 21003 config + uniqueConfig (PupilRogueConfigMsg: skills & stages) for ActivityType == 304.
func (p *Player) prMergeConfig(raw []byte) {
	var rsp proto.RspGetActivityDetail
	if err := pb.Unmarshal(raw, &rsp); err != nil {
		return
	}
	act := rsp.GetActivity()
	if act == nil {
		return
	}
	dc := act.GetDetailConfig()
	cc := dc.GetCommonConfig()
	if cc == nil || cc.GetMainConfig().GetType() != pupilRogueActType {
		return
	}
	cfg := &PRActivityCfg{
		ActivityID:   act.GetActivityId(),
		CondCfgs:     cc.GetConditionConfig(),
		MallCfgs:     cc.GetMallConfig(),
		MallBuyCount: map[int32]int64{},
		Skills:       map[int32]PRSkillMeta{},
		UpdatedAt:    time.Now(),
	}
	for _, b := range act.GetMallBuyCountList() {
		cfg.MallBuyCount[b.GetMallId()] = b.GetCount()
	}
	// Parse uniqueConfig (PupilRogueConfigMsg): field 2 = levelConfig, field 6 = skillConfig
	ub := dc.GetUniqueConfig()
	for len(ub) > 0 {
		num, typ, n := protowire.ConsumeTag(ub)
		if n < 0 {
			break
		}
		ub = ub[n:]
		if num == 2 && typ == protowire.BytesType {
			_, m := protowire.ConsumeBytes(ub)
			if m < 0 {
				break
			}
			cfg.TotalStages++
			ub = ub[m:]
		} else if num == 6 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(ub)
			if m < 0 {
				break
			}
			sk := prParseSkillConfig(sub)
			if sk.ID > 0 {
				cfg.Skills[sk.ID] = sk
			}
			ub = ub[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, ub)
			if m < 0 {
				break
			}
			ub = ub[m:]
		}
	}
	st := prStateOf(p)
	st.mu.Lock()
	st.cfg = cfg
	prRecomputeSnapLocked(st)
	st.mu.Unlock()
}

func prParseSkillConfig(raw []byte) PRSkillMeta {
	var sk PRSkillMeta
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
				return sk
			}
			sk.ID = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return sk
			}
			sk.Name = s
			b = b[m:]
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return sk
			}
			sk.Star = int32(v)
			b = b[m:]
		case num == 10 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return sk
			}
			sk.MaxLevel = int32(v)
			b = b[m:]
		case num == 17 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return sk
			}
			sk.Type = int32(v)
			b = b[m:]
		case num == 19 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return sk
			}
			sk.LittleType = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return sk
			}
			b = b[m:]
		}
	}
	return sk
}

// ---- Wire Decoders for PupilExplore.proto ----------------------------------

func prParsePupil(raw []byte) PRPupil {
	var pu PRPupil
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
				return pu
			}
			pu.ConfigID = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pu
			}
			pu.PupilID = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pu
			}
			pu.Skills = append(pu.Skills, int32(v))
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return pu
			}
			for len(sub) > 0 {
				v, sm := protowire.ConsumeVarint(sub)
				if sm < 0 {
					break
				}
				pu.Skills = append(pu.Skills, int32(v))
				sub = sub[sm:]
			}
			b = b[m:]
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return pu
			}
			pu.Quality = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return pu
			}
			b = b[m:]
		}
	}
	return pu
}

func prParseEvent(raw []byte) *PREvent {
	ev := &PREvent{}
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
				return ev
			}
			ev.Day = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ev
			}
			ev.Type = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ev
			}
			ev.EventID = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return ev
			}
			ev.Data = append([]byte(nil), sub...)
			b = b[m:]
		case num == 5 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return ev
			}
			ev.State = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return ev
			}
			b = b[m:]
		}
	}
	return ev
}

func prParseStage(raw []byte) *PRStage {
	st := &PRStage{OwnedSkills: map[int32]int32{}}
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
				return st
			}
			st.StageID = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return st
			}
			st.Day = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return st
			}
			st.Lv = int32(v)
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return st
			}
			at, av := ubParseAttrHP(sub)
			if at == 2 && av > 0 {
				st.MaxHP = int64(av)
			}
			b = b[m:]
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return st
			}
			st.HP = int64(v)
			b = b[m:]
		case num == 8 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return st
			}
			st.CurEvent = prParseEvent(sub)
			b = b[m:]
		case num == 9 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return st
			}
			// ExploreStageSkill: field 1 = skillId, field 2 = lv
			var sid, slv int32
			sb := sub
			for len(sb) > 0 {
				sn, styp, ssz := protowire.ConsumeTag(sb)
				if ssz < 0 {
					break
				}
				sb = sb[ssz:]
				if sn == 1 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm > 0 {
						sid = int32(v)
						sb = sb[sm:]
						continue
					}
				} else if sn == 2 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm > 0 {
						slv = int32(v)
						sb = sb[sm:]
						continue
					}
				}
				sm := protowire.ConsumeFieldValue(sn, styp, sb)
				if sm < 0 {
					break
				}
				sb = sb[sm:]
			}
			if sid > 0 {
				if slv <= 0 {
					slv = 1
				}
				st.OwnedSkills[sid] = slv
			}
			b = b[m:]
		case num == 11 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return st
			}
			st.ReloadSkillNum = int32(v)
			b = b[m:]
		case num == 12 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return st
			}
			st.ReloadSkillLimit = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return st
			}
			b = b[m:]
		}
	}
	if st.MaxHP <= 0 && st.HP > 0 {
		st.MaxHP = st.HP
	}
	return st
}

func prParseBossChallenge(raw []byte) *PRBossChallenge {
	bc := &PRBossChallenge{}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return bc
			}
			sb := sub
			for len(sb) > 0 {
				sn, styp, ssz := protowire.ConsumeTag(sb)
				if ssz < 0 {
					break
				}
				sb = sb[ssz:]
				if sn == 1 && styp == protowire.BytesType {
					rsub, sm := protowire.ConsumeBytes(sb)
					if sm > 0 {
						bc.Rounds = append(bc.Rounds, prParseBossRound(rsub))
						sb = sb[sm:]
						continue
					}
				} else if sn == 2 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm > 0 {
						bc.CurRound = int32(v)
						sb = sb[sm:]
						continue
					}
				} else if sn == 3 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm > 0 {
						bc.TotalRound = int32(v)
						sb = sb[sm:]
						continue
					}
				}
				sm := protowire.ConsumeFieldValue(sn, styp, sb)
				if sm < 0 {
					break
				}
				sb = sb[sm:]
			}
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return bc
			}
			bc.ReloadSkillNum = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return bc
			}
			bc.ReloadSkillLimit = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return bc
			}
			b = b[m:]
		}
	}
	return bc
}

func prParseBossRound(raw []byte) PRBossRound {
	var r PRBossRound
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
				return r
			}
			r.Round = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return r
			}
			r.SkillIDs = append(r.SkillIDs, int32(v))
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return r
			}
			for len(sub) > 0 {
				v, sm := protowire.ConsumeVarint(sub)
				if sm < 0 {
					break
				}
				r.SkillIDs = append(r.SkillIDs, int32(v))
				sub = sub[sm:]
			}
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return r
			}
			r.CanChooseNum = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return r
			}
			r.Chosen = append(r.Chosen, int32(v))
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return r
			}
			b = b[m:]
		}
	}
	if r.CanChooseNum <= 0 {
		r.CanChooseNum = 1
	}
	return r
}

func prParsePlayerExploreMsg(raw []byte) *PRPlayerData {
	d := &PRPlayerData{}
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
				return d
			}
			d.CurStageID = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return d
			}
			d.CurStageDays = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return d
			}
			// ExploreEnergyMsg: field 1 = num
			if ev, _ := tylooExtractFieldBytes(sub, 1); ev > 0 {
				d.Energy = int32(ev)
			}
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return d
			}
			d.PupilList = append(d.PupilList, prParsePupil(sub))
			b = b[m:]
		case num == 7 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return d
			}
			if len(sub) > 0 {
				d.PlayingStage = prParseStage(sub)
			}
			b = b[m:]
		case num == 8 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return d
			}
			if len(sub) > 0 {
				d.InTravel = true
			}
			b = b[m:]
		case num == 9 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return d
			}
			d.LeftRefreshTimes = int32(v)
			b = b[m:]
		case num == 10 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return d
			}
			if len(sub) > 0 {
				d.BossChallenge = prParseBossChallenge(sub)
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return d
			}
			b = b[m:]
		}
	}
	return d
}

// prParseStageRsp decodes any event response that carries ret(1), stage(2), end(3).
func prParseStageRsp(raw []byte) (ret int32, stage *PRStage, ended bool, passed bool) {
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
			if len(sub) > 0 {
				stage = prParseStage(sub)
			}
			b = b[m:]
		case num == 3 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			if len(sub) > 0 {
				ended = true
				if pv, _ := tylooExtractFieldBytes(sub, 1); pv != 0 {
					passed = true
				}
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

// prExtractSkillOptions extracts skillId options from SkillChoose (repeated SkillChooseOption options=1).
func prExtractSkillOptions(scRaw []byte) []int32 {
	var out []int32
	b := scRaw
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
			if sid, _ := tylooExtractFieldBytes(sub, 1); sid > 0 {
				out = append(out, int32(sid))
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
	return out
}

// ---- Optimal AI: Pupil, Skill, and Event Choice ----------------------------

// prPickBestPupil chooses the highest-quality pupil (tie-break: skills matching preferredSect).
func prPickBestPupil(list []PRPupil, cfg *PRActivityCfg, preferredSect int32) (PRPupil, bool) {
	if len(list) == 0 {
		return PRPupil{}, false
	}
	best := list[0]
	bestScore := -1
	for _, pu := range list {
		sc := int(pu.Quality) * 100
		if cfg != nil && preferredSect > 0 {
			for _, sid := range pu.Skills {
				if meta, ok := cfg.Skills[sid]; ok && meta.Type == preferredSect {
					sc += 25
				}
			}
		}
		if sc > bestScore {
			bestScore = sc
			best = pu
		}
	}
	return best, true
}

// prScoreSkill ranks a candidate skill for maximum stage-clearing win rate or boss damage:
//   - bossMode=false (Stage clear): balances 2-3 survival/control skills + single-sect synergy + upgrades.
//   - bossMode=true  (Final Boss):  pure DPS synergy + upgrades + higher star.
func prScoreSkill(sid int32, cfg *PRActivityCfg, owned map[int32]int32, preferredSect int32, bossMode bool) int {
	score := 10
	if lv, ok := owned[sid]; ok && lv > 0 {
		score += 38 // Upgrading an existing core skill is almost always strongest
	}
	if cfg != nil {
		if meta, ok := cfg.Skills[sid]; ok {
			score += int(meta.Star) * 12
			if preferredSect > 0 && meta.Type == preferredSect {
				score += 32 // Single-sect synergy
			}
			// Sect 3 = Bùa Định Thân (control/survival) is huge for stage clearing
			if !bossMode && meta.Type == 3 {
				score += 24
			}
			// Boss mode favors Hỏa Chú (4), Thần Thông (5), Phi Kiếm (1)
			if bossMode && (meta.Type == 4 || meta.Type == 5 || meta.Type == 1) {
				score += 18
			}
		}
	}
	return score
}

func prPickBestSkillIndex(options []int32, cfg *PRActivityCfg, owned map[int32]int32, preferredSect int32, bossMode bool) int32 {
	if len(options) <= 1 {
		return 0
	}
	bestIdx := int32(0)
	bestScore := -1
	for i, sid := range options {
		sc := prScoreSkill(sid, cfg, owned, preferredSect, bossMode)
		if sc > bestScore {
			bestScore = sc
			bestIdx = int32(i)
		}
	}
	return bestIdx
}

func prPickBestBossSkillIndices(options []int32, canChoose int32, cfg *PRActivityCfg, owned map[int32]int32, preferredSect int32) []int32 {
	if len(options) == 0 {
		return nil
	}
	if canChoose <= 0 {
		canChoose = 1
	}
	if int(canChoose) >= len(options) {
		out := make([]int32, len(options))
		for i := range options {
			out[i] = int32(i)
		}
		return out
	}
	type pair struct {
		idx int32
		sc  int
	}
	pairs := make([]pair, len(options))
	for i, sid := range options {
		pairs[i] = pair{idx: int32(i), sc: prScoreSkill(sid, cfg, owned, preferredSect, true)}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].sc != pairs[j].sc {
			return pairs[i].sc > pairs[j].sc
		}
		return pairs[i].idx < pairs[j].idx
	})
	out := make([]int32, 0, canChoose)
	for i := int32(0); i < canChoose; i++ {
		out = append(out, pairs[i].idx)
	}
	return out
}

func prClassifyPacks(cfg *PRActivityCfg) []ubPackInfo {
	if cfg == nil {
		return nil
	}
	var out []ubPackInfo
	for _, mc := range cfg.MallCfgs {
		mt := mc.GetMallTempMsg()
		if mt == nil {
			continue
		}
		if mt.GetShopType() != prMallTypePupil {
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
			continue // cash recharge — NEVER touch
		}
		pParts := strings.Split(mt.GetParam(), "|")
		isAD := isFree && len(pParts) > 0 && strings.TrimSpace(pParts[0]) != "" && strings.TrimSpace(pParts[0]) != "0"
		limit := int64(mt.GetBuyLimit())
		if limit <= 0 {
			limit = 1
		}
		rem := limit - cfg.MallBuyCount[mt.GetId()]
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

func prRecomputeSnapLocked(st *prPlayerState) {
	s := st.snap
	if st.cfg != nil {
		s.ActivityID = st.cfg.ActivityID
		fl, jl := 0, 0
		for _, pk := range prClassifyPacks(st.cfg) {
			if pk.IsFree && !pk.IsAD {
				fl += int(pk.Remaining)
			} else if pk.IsJade {
				jl += int(pk.Remaining)
			}
		}
		s.FreePackLeft = fl
		s.JadePackLeft = jl
	}
	if st.data != nil {
		s.Synced = true
		s.CurStageID = st.data.CurStageID
		s.Energy = st.data.Energy
		s.InTravel = st.data.InTravel
		if st.data.PlayingStage != nil {
			s.InStage = true
			s.StageDay = st.data.PlayingStage.Day
		} else {
			s.InStage = false
			s.StageDay = 0
		}
	}
	if len(st.sects) > 0 {
		s.SectLevels = map[int32]int32{}
		names := map[int32]string{1: "Kiếm", 2: "Lôi", 3: "Định", 4: "Hỏa", 5: "Thần"}
		var parts []string
		for id := int32(1); id <= 5; id++ {
			lv := st.sects[id]
			s.SectLevels[id] = lv
			if lv > 0 {
				parts = append(parts, fmt.Sprintf("%s:%d", names[id], lv))
			}
		}
		s.SectSummary = strings.Join(parts, " · ")
	}
	s.UpdatedAt = time.Now()
	st.snap = s
}

// ---- Network Operations ----------------------------------------------------

func (p *Player) prResolveActID() (int32, bool) {
	if aid, ok := p.activeIDForType(pupilRogueActType); ok && aid > 0 {
		return aid, true
	}
	nowMs := time.Now().UnixMilli()
	for _, e := range p.ActList.snapshot() {
		if e.Type == pupilRogueActType && e.BeginShowTime <= nowMs && nowMs < e.EndShowTime {
			return e.ActivityID, true
		}
	}
	return 0, false
}

// PupilRogueSync pulls 21003 config, 230401 adventure state, and 230423 sect levels.
func (p *Player) PupilRogueSync() string {
	aid, ok := p.prResolveActID()
	if !ok {
		return "Thí Luyện Đệ Tử (304) hiện chưa mở"
	}
	p.activityPull(aid)
	time.Sleep(250 * time.Millisecond)

	req := pwVarintField(nil, 1, uint64(aid))
	raw, err := p.dailyRoundTrip(PR_ADVENTURE_CMD, SERVER_PR_ADVENTURE, req, 4*time.Second)
	if err != nil {
		return "Đồng bộ lỗi: " + err.Error()
	}
	ret, dataBytes := tylooExtractFieldBytes(raw, 2)
	if ret != 0 {
		return fmt.Sprintf("Vào Thí Luyện Đệ Tử bị từ chối (mã %d)", ret)
	}
	data := prParsePlayerExploreMsg(dataBytes)

	// Fetch 5 Sect levels (230423)
	sects := map[int32]int32{}
	if sraw, serr := p.dailyRoundTrip(PR_GET_SECT_CMD, SERVER_PR_GET_SECT, req, 3*time.Second); serr == nil {
		sb := sraw
		for len(sb) > 0 {
			num, typ, n := protowire.ConsumeTag(sb)
			if n < 0 {
				break
			}
			sb = sb[n:]
			if num == 2 && typ == protowire.BytesType {
				sub, m := protowire.ConsumeBytes(sb)
				if m < 0 {
					break
				}
				sid, _ := tylooExtractFieldBytes(sub, 1)
				slv, _ := tylooExtractFieldBytes(sub, 2)
				if sid > 0 {
					sects[int32(sid)] = int32(slv)
				}
				sb = sb[m:]
				continue
			}
			m := protowire.ConsumeFieldValue(num, typ, sb)
			if m < 0 {
				break
			}
			sb = sb[m:]
		}
	}

	st := prStateOf(p)
	st.mu.Lock()
	st.data = data
	if len(sects) > 0 {
		st.sects = sects
	}
	st.snap.ActivityID = aid
	prRecomputeSnapLocked(st)
	snap := st.snap
	st.mu.Unlock()
	return fmt.Sprintf("OK — Ải %d · Thể lực %d · Hệ phái [%s] · Free %d / Ngọc %d",
		snap.CurStageID, snap.Energy, snap.SectSummary, snap.FreePackLeft, snap.JadePackLeft)
}

// PupilRogueUpgradeAllSects upgrades all 5 Sects (230424) using all available Bí Kíp (0 Jade).
func (p *Player) PupilRogueUpgradeAllSects() (int, string) {
	aid, ok := p.prResolveActID()
	if !ok {
		return 0, "Thí Luyện Đệ Tử chưa mở"
	}
	ups := 0
	for sectID := int32(1); sectID <= 5; sectID++ {
		for k := 0; k < 30; k++ {
			var req []byte
			req = pwVarintField(req, 1, uint64(aid))
			req = pwVarintField(req, 2, uint64(sectID))
			raw, err := p.dailyRoundTrip(PR_LV_UP_SECT_CMD, SERVER_PR_LV_UP_SECT, req, 3*time.Second)
			if err != nil {
				break
			}
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
				break
			}
			ups++
			time.Sleep(60 * time.Millisecond)
		}
	}
	_ = p.PupilRogueSync()
	return ups, fmt.Sprintf("Đã nâng cấp Hệ Phái +%d lần (bằng Bí Kíp có sẵn)", ups)
}

// PupilRogueTravelSkip farms Bí Kíp instantly using Thần Du (230406 -> 230436 Skip).
func (p *Player) PupilRogueTravelSkip(maxRuns int) (int, string) {
	aid, ok := p.activeIDForType(pupilRogueActType)
	if !ok || aid <= 0 {
		return 0, "Thí Luyện Đệ Tử chưa mở giai đoạn Thần Du"
	}
	if maxRuns <= 0 {
		maxRuns = 10
	}
	done := 0
	reqAct := pwVarintField(nil, 1, uint64(aid))
	for i := 0; i < maxRuns && p.Running; i++ {
		// Start Travel (option=0 -> x1)
		var sreq []byte
		sreq = pwVarintField(sreq, 1, uint64(aid))
		sreq = pwVarintField(sreq, 2, 0)
		sraw, err := p.dailyRoundTrip(PR_TRAVEL_START_CMD, SERVER_PR_TRAVEL_START, sreq, 4*time.Second)
		if err != nil {
			break
		}
		sret, _ := tylooExtractFieldBytes(sraw, 1)
		if sret != 0 {
			// Maybe already in travel? Try skipping directly once
			if i == 0 {
				if skRaw, skErr := p.dailyRoundTrip(PR_TRAVEL_SKIP_CMD, SERVER_PR_TRAVEL_SKIP, reqAct, 4*time.Second); skErr == nil {
					if skRet, _ := tylooExtractFieldBytes(skRaw, 1); skRet == 0 {
						done++
						time.Sleep(120 * time.Millisecond)
						continue
					}
				}
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
		// Skip entire Travel in 1 packet (230436)
		skRaw, skErr := p.dailyRoundTrip(PR_TRAVEL_SKIP_CMD, SERVER_PR_TRAVEL_SKIP, reqAct, 4*time.Second)
		if skErr != nil {
			break
		}
		if skRet, _ := tylooExtractFieldBytes(skRaw, 1); skRet != 0 {
			// Fallback: pass today once
			_, _ = p.dailyRoundTrip(PR_TRAVEL_PASS_CMD, SERVER_PR_TRAVEL_PASS, reqAct, 3*time.Second)
			break
		}
		done++
		time.Sleep(120 * time.Millisecond)
	}
	_ = p.PupilRogueSync()
	return done, fmt.Sprintf("Thần Du Skip xong %d lượt", done)
}

// PupilRogueWelfareAndPacks claims all 21003 milestones/ranks and buys Free (and optionally Jade) packs.
func (p *Player) PupilRogueWelfareAndPacks(buyFree, buyJade bool) string {
	aid, ok := p.prResolveActID()
	if !ok {
		return "Thí Luyện Đệ Tử chưa mở"
	}
	_ = p.PupilRogueSync()
	st := prStateOf(p)
	st.mu.Lock()
	cfg := st.cfg
	st.mu.Unlock()
	if cfg == nil {
		return "Chưa tải được cấu hình 21003"
	}
	claimed := p.BlindSweepAchievementsAndRanks(aid, cfg.CondCfgs)
	bf, bj := 0, 0
	for _, pk := range prClassifyPacks(cfg) {
		if pk.IsFree && !pk.IsAD && buyFree {
			for i := int64(0); i < pk.Remaining && i < 20; i++ {
				if req, err := pb.Marshal(&proto.ReqBuyActivityGoods{ActivityId: aid, MallId: pk.MallID, Count: 1}); err == nil {
					p.write(pack.Pack(ACTIVITY_BUY_GOODS_CMD, req, p.UID))
					bf++
					time.Sleep(60 * time.Millisecond)
				}
			}
		} else if pk.IsJade && buyJade {
			for i := int64(0); i < pk.Remaining && i < 20; i++ {
				if req, err := pb.Marshal(&proto.ReqBuyActivityGoods{ActivityId: aid, MallId: pk.MallID, Count: 1}); err == nil {
					p.write(pack.Pack(ACTIVITY_BUY_GOODS_CMD, req, p.UID))
					bj++
					time.Sleep(70 * time.Millisecond)
				}
			}
		}
	}
	return fmt.Sprintf("Quét %d mốc/BXH · Mua %d gói Free, %d gói Ngọc", claimed, bf, bj)
}

// prPreferredSect picks user-selected sect (1..5), or auto-picks the player's highest-level sect.
func prPreferredSect(userChoice int32, sects map[int32]int32) int32 {
	if userChoice >= 1 && userChoice <= 5 {
		return userChoice
	}
	bestSect := int32(4) // default Hỏa Chú
	bestLv := int32(-1)
	for id := int32(1); id <= 5; id++ {
		if lv := sects[id]; lv > bestLv {
			bestLv = lv
			bestSect = id
		}
	}
	return bestSect
}

// PupilRogueRunAdventure plays 1 full roguelike stage using the easiest-clear AI:
//   - Free pupil refresh (230402) if best pupil quality < 4
//   - Highest-quality pupil matching preferred sect (230403)
//   - Handles all 17 ExploreEventTypes safely (protects HP when < 55%, builds 1 core sect + survival)
func (p *Player) PupilRogueRunAdventure(preferredSect int32) (passed bool, msg string) {
	aid, ok := p.activeIDForType(pupilRogueActType)
	if !ok || aid <= 0 {
		return false, "Thí Luyện Đệ Tử chưa mở giai đoạn Mạo Hiểm"
	}
	_ = p.PupilRogueSync()
	st := prStateOf(p)
	st.mu.Lock()
	cfg := st.cfg
	data := st.data
	sect := prPreferredSect(preferredSect, st.sects)
	st.mu.Unlock()
	if data == nil {
		return false, "Không đồng bộ được dữ liệu đệ tử"
	}

	reqAct := pwVarintField(nil, 1, uint64(aid))
	stage := data.PlayingStage

	// If not currently inside a stage, pick best pupil (using free refresh if needed) and start (230403)
	if stage == nil {
		if data.Energy <= 0 {
			return false, "Hết Thể Lực (0)"
		}
		pupils := data.PupilList
		best, hasBest := prPickBestPupil(pupils, cfg, sect)
		if data.LeftRefreshTimes > 0 && (!hasBest || best.Quality < 4) {
			var rreq []byte
			rreq = pwVarintField(rreq, 1, uint64(aid))
			rreq = pwVarintField(rreq, 2, 0) // isInit=0 -> refresh
			if rraw, err := p.dailyRoundTrip(PR_RANDOM_PUPIL_CMD, SERVER_PR_RANDOM_PUPIL, rreq, 3*time.Second); err == nil {
				var newList []PRPupil
				rb := rraw
				for len(rb) > 0 {
					num, typ, n := protowire.ConsumeTag(rb)
					if n < 0 {
						break
					}
					rb = rb[n:]
					if num == 3 && typ == protowire.BytesType {
						sub, m := protowire.ConsumeBytes(rb)
						if m > 0 {
							newList = append(newList, prParsePupil(sub))
							rb = rb[m:]
							continue
						}
					}
					m := protowire.ConsumeFieldValue(num, typ, rb)
					if m < 0 {
						break
					}
					rb = rb[m:]
				}
				if len(newList) > 0 {
					pupils = newList
					best, hasBest = prPickBestPupil(pupils, cfg, sect)
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !hasBest || best.PupilID <= 0 {
			return false, "Không có đệ tử khả dụng"
		}
		var sreq []byte
		sreq = pwVarintField(sreq, 1, uint64(aid))
		sreq = pwVarintField(sreq, 2, uint64(best.PupilID))
		sraw, err := p.dailyRoundTrip(PR_START_CMD, SERVER_PR_START, sreq, 4*time.Second)
		if err != nil {
			return false, "Lỗi vào ải: " + err.Error()
		}
		sret, sdataBytes := tylooExtractFieldBytes(sraw, 2)
		if sret != 0 {
			return false, fmt.Sprintf("Không vào được ải (mã %d)", sret)
		}
		nd := prParsePlayerExploreMsg(sdataBytes)
		stage = nd.PlayingStage
		if stage == nil {
			return false, "Vào ải xong nhưng không có dữ liệu PlayingStage"
		}
	}

	// Main Roguelike day-by-day loop (bounded to 120 steps for safety)
	daysHandled := 0
	for step := 0; step < 120 && p.Running && stage != nil; step++ {
		ev := stage.CurEvent
		// If no pending event or current event is already finished -> advance to next day (230405)
		if ev == nil || ev.State == 1 {
			nraw, err := p.dailyRoundTrip(PR_NEXT_DAY_CMD, SERVER_PR_NEXT_DAY, reqAct, 4*time.Second)
			if err != nil {
				break
			}
			nret, nstage, ended, pass := prParseStageRsp(nraw)
			if ended {
				return pass, fmt.Sprintf("Kết thúc ải %d (Ngày %d, %s)", stage.StageID, stage.Day, map[bool]string{true: "✅ VƯỢT ẢI THÀNH CÔNG", false: "❌ Thua (đã hoàn 1 phần Thể Lực)"}[pass])
			}
			if nret != 0 || nstage == nil {
				break
			}
			stage = nstage
			daysHandled++
			time.Sleep(100 * time.Millisecond)
			continue
		}

		// Handle pending event by ExploreEventType (1..18)
		hpRatio := 1.0
		if stage.MaxHP > 0 && stage.HP > 0 {
			hpRatio = float64(stage.HP) / float64(stage.MaxHP)
		}
		newStage, ended, pass, okStep := p.prResolveEvent(aid, stage, ev, cfg, sect, hpRatio)
		if ended {
			return pass, fmt.Sprintf("Kết thúc ải %d (Ngày %d, %s)", stage.StageID, stage.Day, map[bool]string{true: "✅ VƯỢT ẢI THÀNH CÔNG", false: "❌ Thua (đã hoàn 1 phần Thể Lực)"}[pass])
		}
		if !okStep {
			break
		}
		if newStage != nil {
			stage = newStage
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false, fmt.Sprintf("Đã chạy %d ngày ở ải %d (tạm dừng)", daysHandled, stage.StageID)
}

func (p *Player) prResolveEvent(aid int32, stage *PRStage, ev *PREvent, cfg *PRActivityCfg, sect int32, hpRatio float64) (ns *PRStage, ended, passed, ok bool) {
	reqAct := pwVarintField(nil, 1, uint64(aid))

	chooseSkillIfPresent := func(scRaw []byte) (*PRStage, bool, bool) {
		opts := prExtractSkillOptions(scRaw)
		if len(opts) == 0 {
			return nil, false, false
		}
		idx := prPickBestSkillIndex(opts, cfg, stage.OwnedSkills, sect, false)
		var creq []byte
		creq = pwVarintField(creq, 1, uint64(aid))
		creq = pwVarintField(creq, 2, uint64(idx))
		if craw, err := p.dailyRoundTrip(PR_CHOOSE_SKILL_CMD, SERVER_PR_CHOOSE_SKILL, creq, 3*time.Second); err == nil {
			_, st2, e2, p2 := prParseStageRsp(craw)
			return st2, e2, p2
		}
		return nil, false, false
	}

	switch ev.Type {
	case 1, 11: // Battle / Boss
		// Check if battle already ended and is waiting for skillChoose (field 2)
		if endB, _ := tylooExtractFieldBytes(ev.Data, 1); endB != 0 {
			if _, sc := tylooExtractFieldBytes(ev.Data, 2); len(sc) > 0 {
				st2, e2, p2 := chooseSkillIfPresent(sc)
				return st2, e2, p2, true
			}
		}
		raw, err := p.dailyRoundTrip(PR_BATTLE_CMD, SERVER_PR_BATTLE, reqAct, 5*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 2: // SpringWater (heal)
		raw, err := p.dailyRoundTrip(PR_SPRING_WATER_CMD, SERVER_PR_SPRING_WATER, reqAct, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 3: // RoundTurntable
		raw, err := p.dailyRoundTrip(PR_ROUND_TURNTABLE_CMD, SERVER_PR_ROUND_TURNTABLE, reqAct, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 4: // RectTurntable (protect HP when < 65%)
		costHP, _ := tylooExtractFieldBytes(ev.Data, 3)
		cont := uint64(0)
		if hpRatio >= 0.65 && costHP <= 15 {
			cont = 1
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, cont)
		raw, err := p.dailyRoundTrip(PR_RECT_TURNTABLE_CMD, SERVER_PR_RECT_TURNTABLE, req, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 5: // WanderMonster (fight only when HP >= 60%)
		fight := uint64(0)
		if hpRatio >= 0.60 {
			fight = 1
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, fight)
		raw, err := p.dailyRoundTrip(PR_WANDER_MONSTER_CMD, SERVER_PR_WANDER_MONSTER, req, 4*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 6: // MultiDecide (continue only while successRatio >= 60)
		succRatio, _ := tylooExtractFieldBytes(ev.Data, 1)
		cont := uint64(0)
		if succRatio >= 60 {
			cont = 1
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, cont)
		raw, err := p.dailyRoundTrip(PR_MULTI_DECIDE_CMD, SERVER_PR_MULTI_DECIDE, req, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 7: // Wager (pick higher win rate side!)
		if _, sc := tylooExtractFieldBytes(ev.Data, 7); len(sc) > 0 {
			st2, e2, p2 := chooseSkillIfPresent(sc)
			return st2, e2, p2, true
		}
		endJoin, _ := tylooExtractFieldBytes(ev.Data, 5)
		choice := uint64(1)
		if endJoin != 0 {
			leftRate, _ := tylooExtractFieldBytes(ev.Data, 3)
			rightRate, _ := tylooExtractFieldBytes(ev.Data, 4)
			if leftRate >= rightRate {
				choice = 0
			} else {
				choice = 1
			}
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, choice)
		raw, err := p.dailyRoundTrip(PR_WAGER_CMD, SERVER_PR_WAGER, req, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 8, 9: // Skill / ChooseSkill
		if _, sc := tylooExtractFieldBytes(ev.Data, 1); len(sc) > 0 {
			st2, e2, p2 := chooseSkillIfPresent(sc)
			return st2, e2, p2, true
		}
		raw, err := p.dailyRoundTrip(PR_SKILL_SELECT_CMD, SERVER_PR_SKILL_SELECT, reqAct, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 10: // Attribute / Ordinary / Text
		raw, err := p.dailyRoundTrip(PR_ORDINARY_CMD, SERVER_PR_ORDINARY, reqAct, 3*time.Second)
		if err == nil {
			ret, st2, e2, p2 := prParseStageRsp(raw)
			if ret == 0 {
				return st2, e2, p2, true
			}
		}
		raw2, err2 := p.dailyRoundTrip(PR_TEXT_CMD, SERVER_PR_TEXT, reqAct, 3*time.Second)
		if err2 != nil {
			return nil, false, false, false
		}
		ret2, st2, e2, p2 := prParseStageRsp(raw2)
		return st2, e2, p2, ret2 == 0

	case 12: // SkillUpgrade
		if _, sc := tylooExtractFieldBytes(ev.Data, 1); len(sc) > 0 {
			st2, e2, p2 := chooseSkillIfPresent(sc)
			return st2, e2, p2, true
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, 1)
		raw, err := p.dailyRoundTrip(PR_SKILL_UPGRADE_CMD, SERVER_PR_SKILL_UPGRADE, req, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 13: // Destiny (pick higher-scoring of skill1 vs skill2)
		s1, _ := tylooExtractFieldBytes(ev.Data, 1)
		s2, _ := tylooExtractFieldBytes(ev.Data, 2)
		pick := s1
		if prScoreSkill(int32(s2), cfg, stage.OwnedSkills, sect, false) > prScoreSkill(int32(s1), cfg, stage.OwnedSkills, sect, false) {
			pick = s2
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, uint64(pick))
		raw, err := p.dailyRoundTrip(PR_DESTINY_CMD, SERVER_PR_DESTINY, req, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 14: // CutTree / Capsule_Toys
		leftCur, _ := tylooExtractFieldBytes(ev.Data, 1)
		choice := uint64(3) // exit
		if leftCur > 0 {
			choice = 1 // draw
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, choice)
		raw, err := p.dailyRoundTrip(PR_CUT_TREE_CMD, SERVER_PR_CUT_TREE, req, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 16: // SkillSwap
		if _, sc := tylooExtractFieldBytes(ev.Data, 2); len(sc) > 0 {
			st2, e2, p2 := chooseSkillIfPresent(sc)
			return st2, e2, p2, true
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, 0)
		raw, err := p.dailyRoundTrip(PR_SKILL_SWAP_CMD, SERVER_PR_SKILL_SWAP, req, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 17: // ChoseEnemy
		if _, sc := tylooExtractFieldBytes(ev.Data, 3); len(sc) > 0 {
			st2, e2, p2 := chooseSkillIfPresent(sc)
			return st2, e2, p2, true
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, 0)
		raw, err := p.dailyRoundTrip(PR_CHOOSE_ENEMY_CMD, SERVER_PR_CHOOSE_ENEMY, req, 4*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	case 18: // ContinuousSkill
		raw, err := p.dailyRoundTrip(PR_CONTINUOUS_SKILL_CMD, SERVER_PR_CONTINUOUS_SKILL, reqAct, 3*time.Second)
		if err != nil {
			return nil, false, false, false
		}
		ret, st2, e2, p2 := prParseStageRsp(raw)
		return st2, e2, p2, ret == 0

	default:
		// Try Reward (230428) -> Exchange (230429 skip) -> MagicBook (230421 stop)
		if raw, err := p.dailyRoundTrip(PR_REWARD_CMD, SERVER_PR_REWARD, reqAct, 3*time.Second); err == nil {
			if ret, st2, e2, p2 := prParseStageRsp(raw); ret == 0 {
				return st2, e2, p2, true
			}
		}
		var exReq []byte
		exReq = pwVarintField(exReq, 1, uint64(aid))
		exReq = pwVarintField(exReq, 2, 2) // skip safely
		if raw, err := p.dailyRoundTrip(PR_EXCHANGE_CMD, SERVER_PR_EXCHANGE, exReq, 3*time.Second); err == nil {
			if ret, st2, e2, p2 := prParseStageRsp(raw); ret == 0 {
				return st2, e2, p2, true
			}
		}
		return nil, false, false, false
	}
}

// PupilRogueBossChallenge runs the Final Boss Trial (230411 -> 230430 -> 230431) for BXH damage.
func (p *Player) PupilRogueBossChallenge(preferredSect int32) string {
	aid, ok := p.activeIDForType(pupilRogueActType)
	if !ok || aid <= 0 {
		return "Thí Luyện Đệ Tử chưa mở"
	}
	_ = p.PupilRogueSync()
	st := prStateOf(p)
	st.mu.Lock()
	cfg := st.cfg
	data := st.data
	sect := prPreferredSect(preferredSect, st.sects)
	st.mu.Unlock()
	if data == nil {
		return "Chưa đồng bộ được dữ liệu"
	}

	bc := data.BossChallenge
	if bc == nil {
		best, hasBest := prPickBestPupil(data.PupilList, cfg, sect)
		var dreq []byte
		dreq = pwVarintField(dreq, 1, uint64(aid))
		if hasBest && best.PupilID > 0 {
			dreq = pwVarintField(dreq, 2, uint64(best.PupilID))
		}
		draw, err := p.dailyRoundTrip(PR_DIRECT_BOSS_CMD, SERVER_PR_DIRECT_BOSS, dreq, 4*time.Second)
		if err != nil {
			return "Vào Thí Luyện Cuối Cùng lỗi: " + err.Error()
		}
		dret, dbytes := tylooExtractFieldBytes(draw, 2)
		if dret != 0 {
			return fmt.Sprintf("Chưa mở Thí Luyện Cuối Cùng (cần qua hết các ải mạo hiểm, mã %d)", dret)
		}
		nd := prParsePlayerExploreMsg(dbytes)
		bc = nd.BossChallenge
	}

	// Pick optimal DPS skills across all boss skill-choose rounds (230430)
	owned := map[int32]int32{}
	for step := 0; step < 30 && bc != nil; step++ {
		var curR *PRBossRound
		for i := range bc.Rounds {
			if len(bc.Rounds[i].Chosen) == 0 && len(bc.Rounds[i].SkillIDs) > 0 {
				curR = &bc.Rounds[i]
				break
			}
		}
		if curR == nil {
			break
		}
		picks := prPickBestBossSkillIndices(curR.SkillIDs, curR.CanChooseNum, cfg, owned, sect)
		for _, idx := range picks {
			if int(idx) < len(curR.SkillIDs) {
				owned[curR.SkillIDs[idx]]++
			}
		}
		var creq []byte
		creq = pwVarintField(creq, 1, uint64(aid))
		creq = pwVarintField(creq, 2, uint64(curR.Round))
		for _, idx := range picks {
			creq = pwVarintField(creq, 3, uint64(idx))
		}
		craw, err := p.dailyRoundTrip(PR_BOSS_CHOOSE_SKILL_CMD, SERVER_PR_BOSS_CHOOSE_SKILL, creq, 3*time.Second)
		if err != nil {
			break
		}
		cret, bcBytes := tylooExtractFieldBytes(craw, 2)
		if cret != 0 || len(bcBytes) == 0 {
			break
		}
		bc = prParseBossChallenge(bcBytes)
		time.Sleep(80 * time.Millisecond)
	}

	// Fight Final Boss (230431)
	breq := pwVarintField(nil, 1, uint64(aid))
	braw, err := p.dailyRoundTrip(PR_BOSS_BATTLE_CMD, SERVER_PR_BOSS_BATTLE, breq, 5*time.Second)
	if err != nil {
		return "Đánh Boss cuối lỗi: " + err.Error()
	}
	bret, _ := tylooExtractFieldBytes(braw, 1)
	if bret != 0 {
		return fmt.Sprintf("Đánh Boss cuối thất bại (mã %d)", bret)
	}
	totalDmg, _ := tylooExtractFieldBytes(braw, 3)
	rank, _ := tylooExtractFieldBytes(braw, 5)
	maxDmg, _ := tylooExtractFieldBytes(braw, 6)
	st.mu.Lock()
	if int64(maxDmg) > st.snap.MaxBossDmg {
		st.snap.MaxBossDmg = int64(maxDmg)
	}
	st.mu.Unlock()
	log.Printf("[%s] [ThiLuyenDeTu] Boss cuối: ST=%d (Max=%d) · Hạng #%d", p.Username, totalDmg, maxDmg, rank)
	return fmt.Sprintf("Đánh Boss cuối OK: Sát thương %d (Kỷ lục %d) · Hạng #%d", totalDmg, maxDmg, rank)
}

// PupilRogueSmartAutoLoop runs the easiest-clear full loop:
//   1. Claim milestones & buy Free (optional Jade) packs
//   2. Upgrade all 5 Sects
//   3. Climb stages; if stuck on a stage and Stage > 1, Thần Du Skip to farm Bí Kíp -> upgrade Sects -> retry!
func (p *Player) PupilRogueSmartAutoLoop(preferredSect int32, buyFree, buyJade bool, maxCycles int) string {
	if maxCycles <= 0 {
		maxCycles = 3
	}
	var logs []string
	if buyFree || buyJade {
		logs = append(logs, p.PupilRogueWelfareAndPacks(buyFree, buyJade))
	}
	if ups, _ := p.PupilRogueUpgradeAllSects(); ups > 0 {
		logs = append(logs, fmt.Sprintf("Nâng Hệ Phái +%d", ups))
	}
	passedCnt, travelCnt := 0, 0
	for c := 0; c < maxCycles && p.Running; c++ {
		pass, msg := p.PupilRogueRunAdventure(preferredSect)
		if pass {
			passedCnt++
			if ups, _ := p.PupilRogueUpgradeAllSects(); ups > 0 {
				logs = append(logs, fmt.Sprintf("Nâng Hệ Phái +%d", ups))
			}
			continue
		}
		// If out of energy or not open, stop cleanly
		if strings.Contains(msg, "Hết Thể Lực") || strings.Contains(msg, "chưa mở") {
			break
		}
		// Stuck on a stage -> Thần Du Skip (3 runs) -> upgrade Sects -> retry next cycle!
		tr, _ := p.PupilRogueTravelSkip(3)
		travelCnt += tr
		if tr == 0 {
			break
		}
		_, _ = p.PupilRogueUpgradeAllSects()
	}
	logs = append(logs, fmt.Sprintf("Qua %d ải · Thần Du Skip %d lượt", passedCnt, travelCnt))
	return strings.Join(logs, " | ")
}

// ---- Web Page & Actions (/ev/thiluyendetu) ---------------------------------

func (t *TeleBot) webPupilRoguePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webPupilRogueAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/thiluyendetu", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	type row struct {
		U      model.User
		Online bool
		Snap   PRSnapshot
	}
	var rows []row
	onN := 0
	for _, a := range accs {
		var pl *Player
		var snap PRSnapshot
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					pl = p
					onN++
					snap = p.PupilRogueSnapshotOf()
				}
			}
		}
		rows = append(rows, row{U: a, Online: pl != nil, Snap: snap})
	}
	t.webRender(w, r, "ev_pupilrogue", chatID, u, webCSRFOf(r), map[string]any{
		"Rows": rows, "OnlineN": onN, "TotalN": len(rows),
	})
}

func (t *TeleBot) webPupilRogueAction(r *http.Request, chatID int64, leaderID string) string {
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	sectInt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("sect")))
	sect := int32(sectInt)
	buyFree := r.FormValue("buy_free") == "1"
	buyJade := r.FormValue("buy_jade") == "1"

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
			if pl != nil {
				list = append(list, struct {
					pl *Player
					un string
				}{pl: pl, un: a.Username})
			}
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
					t.pushNotify(chatID, un+" (Thí Luyện Đệ Tử): "+fn(p))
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
		go func(p *Player, un string) { t.pushNotify(chatID, un+" (Thí Luyện Đệ Tử): "+fn(p)) }(pl, acc.Username)
		return fmt.Sprintf("Đang chạy [%s] cho %s.", lbl, acc.Username)
	}

	switch act {
	case "sync_all":
		return forAll("Đồng bộ", func(p *Player) string { return p.PupilRogueSync() })
	case "sync_one":
		return forOne("Đồng bộ", func(p *Player) string { return p.PupilRogueSync() })
	case "welfare_all":
		return forAll("Quà mốc + Gói Free", func(p *Player) string { return p.PupilRogueWelfareAndPacks(true, false) })
	case "buy_jade_all":
		return forAll("Quà mốc + Free + Ngọc", func(p *Player) string { return p.PupilRogueWelfareAndPacks(true, true) })
	case "sect_all":
		return forAll("Nâng 5 Hệ Phái", func(p *Player) string { _, m := p.PupilRogueUpgradeAllSects(); return m })
	case "travel_all":
		return forAll("Thần Du Skip", func(p *Player) string { _, m := p.PupilRogueTravelSkip(10); return m })
	case "travel_one":
		return forOne("Thần Du Skip", func(p *Player) string { _, m := p.PupilRogueTravelSkip(10); return m })
	case "climb_all":
		return forAll("AI Leo Ải", func(p *Player) string { _, m := p.PupilRogueRunAdventure(sect); return m })
	case "climb_one":
		return forOne("AI Leo Ải", func(p *Player) string { _, m := p.PupilRogueRunAdventure(sect); return m })
	case "boss_all":
		return forAll("Boss Cuối BXH", func(p *Player) string { return p.PupilRogueBossChallenge(sect) })
	case "boss_one":
		return forOne("Boss Cuối BXH", func(p *Player) string { return p.PupilRogueBossChallenge(sect) })
	case "auto_all":
		return forAll("Auto Thông Minh (Leo Ải + Thần Du + Nâng Phái)", func(p *Player) string {
			return p.PupilRogueSmartAutoLoop(sect, buyFree, buyJade, 3)
		})
	case "auto_one":
		return forOne("Auto Thông Minh", func(p *Player) string {
			return p.PupilRogueSmartAutoLoop(sect, true, false, 3)
		})
	default:
		return "Hành động không hợp lệ."
	}
}
