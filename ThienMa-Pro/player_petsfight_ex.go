package tytd_go

import (
	"fmt"
	"math/big"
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

// 372 Loạn Đấu Linh Thú (PetsFight — opcodes 237200..237239).
const (
	petsFightActivityType = int32(372)

	PETS_ENTER_CMD         = "00039e90" // 237200 -> 9150
	PETS_DRAW_CMD          = "00039e91" // 237201 -> 9151
	PETS_HILL_UP_CMD       = "00039e92" // 237202 -> 9152
	PETS_FUSION_CMD        = "00039e93" // 237203 -> 9153
	PETS_LIST_CMD          = "00039e94" // 237204 -> 9154
	PETS_STAGE_BATTLE_CMD  = "00039e9a" // 237210 -> 915a
	PETS_BOSS_BATTLE_CMD   = "00039e9b" // 237211 -> 915b
	PETS_BOSS_REWARD_CMD   = "00039e9c" // 237212 -> 915c
	PETS_BOSS_INFO_CMD     = "00039ea2" // 237218 -> 9162
	PETS_ARENA_FORM_CMD    = "00039ea3" // 237219 -> 9163
	PETS_ARENA_INFO_CMD    = "00039ea4" // 237220 -> 9164
	PETS_ARENA_BATTLE_CMD  = "00039ea6" // 237222 -> 9166
	PETS_WORSHIP_CMD       = "00039ea8" // 237224 -> 9168
	PETS_ARENA_DAILY_CMD   = "00039ea9" // 237225 -> 9169
	PETS_ARENA_SWEEP_CMD   = "00039eab" // 237227 -> 916b
	PETS_ONE_KEY_BREED_CMD = "00039eb1" // 237233 -> 9171
	PETS_ONE_KEY_LOCK_CMD  = "00039eb2" // 237234 -> 9172
	PETS_FUSION_SELECT_CMD = "00039eb3" // 237235 -> 9173
	PETS_USE_DRAW_ITEM_CMD = "00039eb4" // 237236 -> 9174

	SERVER_PETS_ENTER         = "9150"
	SERVER_PETS_DRAW          = "9151"
	SERVER_PETS_HILL_UP       = "9152"
	SERVER_PETS_FUSION        = "9153"
	SERVER_PETS_LIST          = "9154"
	SERVER_PETS_STAGE_BATTLE  = "915a"
	SERVER_PETS_BOSS_BATTLE   = "915b"
	SERVER_PETS_BOSS_REWARD   = "915c"
	SERVER_PETS_BOSS_INFO     = "9162"
	SERVER_PETS_ARENA_FORM    = "9163"
	SERVER_PETS_ARENA_INFO    = "9164"
	SERVER_PETS_ARENA_BATTLE  = "9166"
	SERVER_PETS_WORSHIP       = "9168"
	SERVER_PETS_ARENA_DAILY   = "9169"
	SERVER_PETS_ARENA_SWEEP   = "916b"
	SERVER_PETS_ONE_KEY_BREED = "9171"
	SERVER_PETS_ONE_KEY_LOCK  = "9172"
	SERVER_PETS_FUSION_SELECT = "9173"
	SERVER_PETS_USE_DRAW_ITEM = "9174"
)

type PetsFightPet struct {
	UID          int32
	ConfigID     int32
	Quality      int32 // 1=Linh, 2=Huyền, 3=Địa, 4=Thiên, 5=Tiên, 6=Thần
	Generation   int32
	OneKeyLocked bool
	Atk          string
	Def          string
	Hp           string
	Score        *big.Int // ATK + DEF + HP
}

type PetsFightPending struct {
	SelectID   string
	Candidates []PetsFightPet
}

type PetsFightArenaOpp struct {
	PlayerID int64
	Rank     int32
	NPC      bool
	DefPower *big.Int
}

type PetsFightSnapshot struct {
	Synced          bool
	StageID         int32
	HillLevel       int32
	HillExp         int64
	DrawTicket      int32
	ArenaTickets    int32
	ArenaRank       int32
	CanWorship      bool
	BossID          int32
	BossLeftHP      int64
	BossMaxHP       int64
	BossUnlocked    bool
	BossKilled      bool
	ReceivedBossIDs map[int64]bool
	PetCount        int
	TopPetSummary   string
	Pets            []PetsFightPet
	Pending         *PetsFightPending
	Opponents       []PetsFightArenaOpp
	UpdatedAt       string
}

var (
	petsFightStore sync.Map // *Player -> *PetsFightSnapshot
	petsQualMapMu  sync.RWMutex
	petsQualMap    = map[int32]int32{} // configId -> quality (1..6)
	petsStageSlots = map[int32]int{}   // stageId -> exact required pet count (1..3)
)

// pfMergeConfig parses PetsFightConfigSyncMsg from 21003 RspGetActivityDetail uniqueConfig:
// field 6 = stageConfigs (id=2, monster=5) -> exact pet slot count per stage
// field 7 = petConfigs   (id=2, quality=7) -> exact quality (1=Linh..6=Thần) per configId
func (p *Player) pfMergeConfig(raw []byte) {
	var resp proto.RspGetActivityDetail
	if err := pb.Unmarshal(raw, &resp); err != nil {
		return
	}
	dc := resp.GetActivity().GetDetailConfig()
	mc := dc.GetCommonConfig().GetMainConfig()
	if mc == nil || mc.GetType() != petsFightActivityType || len(dc.GetUniqueConfig()) == 0 {
		return
	}
	uc := dc.GetUniqueConfig()
	newQual := map[int32]int32{}
	newSlots := map[int32]int{}
	b := uc
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ != protowire.BytesType {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
			continue
		}
		sub, m := protowire.ConsumeBytes(b)
		if m < 0 {
			break
		}
		b = b[m:]
		switch num {
		case 6: // PetsFightStageConfigMsg: id=2, monster=5
			var sid int32
			var mon string
			sb := sub
			for len(sb) > 0 {
				sn, st, snn := protowire.ConsumeTag(sb)
				if snn < 0 {
					break
				}
				sb = sb[snn:]
				if sn == 2 && st == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sb)
					if k >= 0 {
						sid = int32(v)
						sb = sb[k:]
					}
				} else if sn == 5 && st == protowire.BytesType {
					s, k := protowire.ConsumeString(sb)
					if k >= 0 {
						mon = s
						sb = sb[k:]
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, st, sb)
					if k < 0 {
						break
					}
					sb = sb[k:]
				}
			}
			if sid > 0 && mon != "" {
				parts := strings.FieldsFunc(mon, func(r rune) bool { return r == '|' || r == ';' || r == ',' })
				if len(parts) >= 1 && len(parts) <= 3 {
					newSlots[sid] = len(parts)
				}
			}
		case 7: // PetsFightPetConfigMsg: id=2, quality=7
			var pid, q int32
			sb := sub
			for len(sb) > 0 {
				sn, st, snn := protowire.ConsumeTag(sb)
				if snn < 0 {
					break
				}
				sb = sb[snn:]
				if st == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sb)
					if k < 0 {
						break
					}
					if sn == 2 {
						pid = int32(v)
					} else if sn == 7 {
						q = int32(v)
					}
					sb = sb[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, st, sb)
					if k < 0 {
						break
					}
					sb = sb[k:]
				}
			}
			if pid > 0 && q > 0 {
				newQual[pid] = q
			}
		}
	}
	if len(newQual) > 0 || len(newSlots) > 0 {
		petsQualMapMu.Lock()
		for k, v := range newQual {
			petsQualMap[k] = v
		}
		for k, v := range newSlots {
			petsStageSlots[k] = v
		}
		petsQualMapMu.Unlock()
	}
}

func petsStageNeedSlots(stageID int32) int {
	petsQualMapMu.RLock()
	n := petsStageSlots[stageID]
	petsQualMapMu.RUnlock()
	return n
}

func petsQualityOf(cfgID int32) int32 {
	petsQualMapMu.RLock()
	q := petsQualMap[cfgID]
	petsQualMapMu.RUnlock()
	if q > 0 {
		return q
	}
	// Standard PetsFightPetConfigMsg id convention fallback when 21003 config not cached:
	// e.g. 101..199 Linh(1), 201..299 Huyền(2), ..., 601..699 Thần(6) or 1001..6001.
	if cfgID >= 1000 {
		d := (cfgID / 1000) % 10
		if d >= 1 && d <= 6 {
			return d
		}
	}
	if cfgID >= 100 {
		d := (cfgID / 100) % 10
		if d >= 1 && d <= 6 {
			return d
		}
	}
	return 1
}

func petsQualityLabel(q int32) string {
	switch q {
	case 6:
		return "Thần"
	case 5:
		return "Tiên"
	case 4:
		return "Thiên"
	case 3:
		return "Địa"
	case 2:
		return "Huyền"
	default:
		return "Linh"
	}
}

func (p *Player) PetsFightSnapshotOf() PetsFightSnapshot {
	if v, ok := petsFightStore.Load(p); ok {
		if s, ok := v.(*PetsFightSnapshot); ok && s != nil {
			cp := *s
			cp.Pets = append([]PetsFightPet(nil), s.Pets...)
			cp.Opponents = append([]PetsFightArenaOpp(nil), s.Opponents...)
			return cp
		}
	}
	return PetsFightSnapshot{}
}

func (p *Player) pfStoreSnap(fn func(*PetsFightSnapshot)) {
	cur := p.PetsFightSnapshotOf()
	if cur.ReceivedBossIDs == nil {
		cur.ReceivedBossIDs = map[int64]bool{}
	}
	fn(&cur)
	cur.UpdatedAt = time.Now().In(ictZone).Format("15:04:05")
	petsFightStore.Store(p, &cur)
}

func pfParseBig(s string) *big.Int {
	v := new(big.Int)
	s = strings.TrimSpace(s)
	if s == "" {
		return v
	}
	if _, ok := v.SetString(s, 10); ok {
		return v
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		v.SetInt64(int64(f))
	}
	return v
}

func pfParsePet(raw []byte) PetsFightPet {
	var pet PetsFightPet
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
			if m >= 0 {
				pet.UID = int32(v)
				b = b[m:]
			}
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m >= 0 {
				pet.ConfigID = int32(v)
				b = b[m:]
			}
		case num == 4 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m >= 0 {
				pet.Atk = s
				b = b[m:]
			}
		case num == 5 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m >= 0 {
				pet.Def = s
				b = b[m:]
			}
		case num == 6 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m >= 0 {
				pet.Hp = s
				b = b[m:]
			}
		case num == 7 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m >= 0 {
				pet.Generation = int32(v)
				b = b[m:]
			}
		case num == 10 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m >= 0 {
				pet.OneKeyLocked = v != 0
				b = b[m:]
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return pet
			}
			b = b[m:]
		}
	}
	pet.Quality = petsQualityOf(pet.ConfigID)
	tot := new(big.Int)
	tot.Add(tot, pfParseBig(pet.Atk))
	tot.Add(tot, pfParseBig(pet.Def))
	tot.Add(tot, pfParseBig(pet.Hp))
	pet.Score = tot
	return pet
}

func pfParsePending(raw []byte) *PetsFightPending {
	var pend PetsFightPending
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
			if m >= 0 {
				pend.SelectID = s
				b = b[m:]
			}
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m >= 0 {
				pend.Candidates = append(pend.Candidates, pfParsePet(sub))
				b = b[m:]
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return nil
			}
			b = b[m:]
		}
	}
	if pend.SelectID == "" || len(pend.Candidates) == 0 {
		return nil
	}
	return &pend
}

// pfSortPetsBest sorts pets strictly by Quality DESC -> Generation DESC -> TotalPower DESC.
func pfSortPetsBest(pets []PetsFightPet) {
	sort.SliceStable(pets, func(i, j int) bool {
		if pets[i].Quality != pets[j].Quality {
			return pets[i].Quality > pets[j].Quality
		}
		if pets[i].Generation != pets[j].Generation {
			return pets[i].Generation > pets[j].Generation
		}
		if pets[i].Score != nil && pets[j].Score != nil {
			if cmp := pets[i].Score.Cmp(pets[j].Score); cmp != 0 {
				return cmp > 0
			}
		}
		return pets[i].UID > pets[j].UID
	})
}

func pfParsePlayerData(raw []byte, s *PetsFightSnapshot) {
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
				return
			}
			switch num {
			case 2:
				s.HillExp = int64(v)
			case 3:
				s.DrawTicket = int32(v)
			case 4:
				s.StageID = int32(v)
			case 5:
				s.HillLevel = int32(v)
			case 10:
				s.ArenaTickets = int32(v)
			}
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func pfParseArenaOpp(raw []byte) PetsFightArenaOpp {
	opp := PetsFightArenaOpp{DefPower: new(big.Int)}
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
			if m >= 0 {
				opp.PlayerID = int64(v)
				b = b[m:]
			}
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m >= 0 {
				opp.Rank = int32(v)
				b = b[m:]
			}
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m >= 0 {
				opp.NPC = v != 0
				b = b[m:]
			}
		case num == 5 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m >= 0 {
				pet := pfParsePet(sub)
				if pet.Score != nil {
					opp.DefPower.Add(opp.DefPower, pet.Score)
				}
				b = b[m:]
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return opp
			}
			b = b[m:]
		}
	}
	return opp
}

func (p *Player) pfActID() int32 {
	if aid, ok := p.activeIDForType(petsFightActivityType); ok && aid > 0 {
		return aid
	}
	return 0
}

// PetsFightSync fetches Enter (237200), PetList (237204), UnionBossInfo (237218),
// and ArenaInfo (237220).
func (p *Player) PetsFightSync() string {
	aid := p.pfActID()
	if aid <= 0 {
		return "Loạn Đấu Linh Thú chưa mở"
	}
	snap := &PetsFightSnapshot{Synced: true, ReceivedBossIDs: map[int64]bool{}}

	// 1. Enter (237200)
	if raw, err := p.dailyRoundTrip(PETS_ENTER_CMD, SERVER_PETS_ENTER, tylooReqActID(aid), 4*time.Second); err == nil {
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
				if m >= 0 {
					pfParsePlayerData(sub, snap)
					b = b[m:]
				}
			case num == 4 && typ == protowire.VarintType:
				v, m := protowire.ConsumeVarint(b)
				if m >= 0 {
					snap.CanWorship = v != 0
					b = b[m:]
				}
			case num == 11 && typ == protowire.VarintType:
				v, m := protowire.ConsumeVarint(b)
				if m >= 0 {
					snap.ReceivedBossIDs[int64(v)] = true
					b = b[m:]
				}
			default:
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
	}

	// 2. PetList (237204)
	if raw, err := p.dailyRoundTrip(PETS_LIST_CMD, SERVER_PETS_LIST, tylooReqActID(aid), 4*time.Second); err == nil {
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
				if m >= 0 {
					pet := pfParsePet(sub)
					if pet.UID > 0 {
						snap.Pets = append(snap.Pets, pet)
					}
					b = b[m:]
				}
			case num == 3 && typ == protowire.BytesType:
				sub, m := protowire.ConsumeBytes(b)
				if m >= 0 {
					snap.Pending = pfParsePending(sub)
					b = b[m:]
				}
			default:
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
	}
	pfSortPetsBest(snap.Pets)
	snap.PetCount = len(snap.Pets)
	if len(snap.Pets) > 0 {
		var parts []string
		for i := 0; i < len(snap.Pets) && i < 3; i++ {
			pt := snap.Pets[i]
			parts = append(parts, fmt.Sprintf("%s Đ%d", petsQualityLabel(pt.Quality), pt.Generation))
		}
		snap.TopPetSummary = strings.Join(parts, " · ")
	}

	// 3. UnionBossInfo (237218)
	if raw, err := p.dailyRoundTrip(PETS_BOSS_INFO_CMD, SERVER_PETS_BOSS_INFO, tylooReqActID(aid), 4*time.Second); err == nil {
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
					snap.BossID = int32(v)
				case 3:
					snap.BossLeftHP = int64(v)
				case 4:
					snap.BossMaxHP = int64(v)
				case 5:
					snap.BossUnlocked = v != 0
				case 6:
					snap.BossKilled = v != 0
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
	}

	// 4. ArenaInfo (237220) — unlocked after Stage 6
	if snap.StageID >= 6 {
		if raw, err := p.dailyRoundTrip(PETS_ARENA_INFO_CMD, SERVER_PETS_ARENA_INFO, tylooReqActID(aid), 4*time.Second); err == nil {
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
					if m >= 0 {
						snap.ArenaRank = int32(v)
						b = b[m:]
					}
				case num == 3 && typ == protowire.BytesType:
					sub, m := protowire.ConsumeBytes(b)
					if m >= 0 {
						opp := pfParseArenaOpp(sub)
						if opp.Rank > 0 {
							snap.Opponents = append(snap.Opponents, opp)
						}
						b = b[m:]
					}
				default:
					m := protowire.ConsumeFieldValue(num, typ, b)
					if m < 0 {
						break
					}
					b = b[m:]
				}
			}
		}
	}

	snap.UpdatedAt = time.Now().In(ictZone).Format("15:04:05")
	petsFightStore.Store(p, snap)
	return fmt.Sprintf("Đồng bộ xong · Ải %d · Dãy Lv.%d · Linh Khế %d · %d thú (%s) · Phiếu 3v3: %d",
		snap.StageID, snap.HillLevel, snap.DrawTicket, snap.PetCount, snap.TopPetSummary, snap.ArenaTickets)
}

func (p *Player) pfResolvePending(aid int32, pend *PetsFightPending) bool {
	if pend == nil || pend.SelectID == "" || len(pend.Candidates) == 0 {
		return false
	}
	cands := append([]PetsFightPet(nil), pend.Candidates...)
	pfSortPetsBest(cands)
	best := cands[0]
	var req []byte
	req = pwVarintField(req, 1, uint64(aid))
	req = protowire.AppendTag(req, 2, protowire.BytesType)
	req = protowire.AppendString(req, pend.SelectID)
	req = pwVarintField(req, 3, uint64(best.ConfigID))
	raw, err := p.dailyRoundTrip(PETS_FUSION_SELECT_CMD, SERVER_PETS_FUSION_SELECT, req, 4*time.Second)
	if err != nil {
		return false
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	return ret == 0
}

func (p *Player) pfTryHillUpgrade(aid int32) int {
	ups := 0
	for i := 0; i < 10; i++ {
		raw, err := p.dailyRoundTrip(PETS_HILL_UP_CMD, SERVER_PETS_HILL_UP, tylooReqActID(aid), 3*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		ups++
		time.Sleep(150 * time.Millisecond)
	}
	return ups
}

// PetsFightUseAllRodsAndDraw uses ALL Cần Bắt Linh (237236), then draws ALL Linh Khế (237201),
// upgrading Dãy Nguồn Cội (237202) immediately whenever EXP/stage unlocks so subsequent draws
// benefit from higher-quality drop rates.
func (p *Player) PetsFightUseAllRodsAndDraw() string {
	aid := p.pfActID()
	if aid <= 0 {
		return "Loạn Đấu Linh Thú chưa mở"
	}
	// 1. Use all Cần Bắt Linh in decreasing batch sizes (10 -> 1) until exhausted.
	rodsUsed := 0
	for _, batch := range []int32{10, 5, 1} {
		for tries := 0; tries < 50; tries++ {
			var req []byte
			req = pwVarintField(req, 1, uint64(aid))
			req = pwVarintField(req, 2, uint64(batch))
			raw, err := p.dailyRoundTrip(PETS_USE_DRAW_ITEM_CMD, SERVER_PETS_USE_DRAW_ITEM, req, 3*time.Second)
			if err != nil {
				break
			}
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
				break
			}
			rodsUsed += int(batch)
			time.Sleep(120 * time.Millisecond)
		}
	}

	// 2. Upgrade Hill first if already ready, then drain ALL Linh Khế (237201).
	hillUps := p.pfTryHillUpgrade(aid)
	drawn := 0
	for step := 0; step < 60; step++ {
		_ = p.PetsFightSync()
		snap := p.PetsFightSnapshotOf()
		if snap.DrawTicket <= 0 {
			break
		}
		batch := snap.DrawTicket
		if batch > 10 {
			batch = 10
		}
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, uint64(batch))
		raw, err := p.dailyRoundTrip(PETS_DRAW_CMD, SERVER_PETS_DRAW, req, 4*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		drawn += int(batch)
		time.Sleep(180 * time.Millisecond)
		// Immediately upgrade Dãy Nguồn Cội before next draw batch for higher quality odds!
		hillUps += p.pfTryHillUpgrade(aid)
	}
	_ = p.PetsFightSync()
	snap := p.PetsFightSnapshotOf()
	return fmt.Sprintf("Đã dùng %d Cần Bắt Linh · rút %d Linh Khế · nâng Dãy Nguồn Cội +%d (Lv.%d · %d thú · mạnh nhất: %s)",
		rodsUsed, drawn, hillUps, snap.HillLevel, snap.PetCount, snap.TopPetSummary)
}

func (p *Player) pfSetArenaFormations(aid int32, topUIDs []int32) {
	if len(topUIDs) == 0 {
		return
	}
	if len(topUIDs) > 3 {
		topUIDs = topUIDs[:3]
	}
	for _, fType := range []int32{1, 2} {
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, uint64(fType))
		for _, uid := range topUIDs {
			req = pwVarintField(req, 3, uint64(uid))
		}
		_, _ = p.dailyRoundTrip(PETS_ARENA_FORM_CMD, SERVER_PETS_ARENA_FORM, req, 3*time.Second)
		time.Sleep(120 * time.Millisecond)
	}
}

// pfUpgradeTopPetsCycle prioritizes QUALITY first (Thần > Tiên > Thiên > Địa > Huyền > Linh):
// locks Top 3 strongest pets, unlocks displaced lower-quality pets, runs OneKeyBreed (237233)
// on unlocked fodder, then directly feeds surplus pets into Top 3 carry pets (237203)
// and updates 3v3 formations (237219). Returns number of upgrade operations performed.
func (p *Player) pfUpgradeTopPetsCycle(aid int32) (int, string) {
	totalOps := 0
	for pass := 0; pass < 15; pass++ {
		_ = p.PetsFightSync()
		snap := p.PetsFightSnapshotOf()
		if snap.Pending != nil {
			if p.pfResolvePending(aid, snap.Pending) {
				totalOps++
				continue
			}
		}
		if len(snap.Pets) < 2 {
			break
		}
		// 1. Protect Top 3 highest-quality pets with lock (237234); unlock any displaced pets.
		topSet := map[int32]bool{}
		var topUIDs []int32
		for i := 0; i < len(snap.Pets) && i < 3; i++ {
			topSet[snap.Pets[i].UID] = true
			topUIDs = append(topUIDs, snap.Pets[i].UID)
			if !snap.Pets[i].OneKeyLocked {
				var lreq []byte
				lreq = pwVarintField(lreq, 1, uint64(aid))
				lreq = pwVarintField(lreq, 2, uint64(snap.Pets[i].UID))
				lreq = pwVarintField(lreq, 3, 1)
				_, _ = p.dailyRoundTrip(PETS_ONE_KEY_LOCK_CMD, SERVER_PETS_ONE_KEY_LOCK, lreq, 3*time.Second)
				time.Sleep(80 * time.Millisecond)
			}
		}
		for i := 3; i < len(snap.Pets); i++ {
			if snap.Pets[i].OneKeyLocked {
				var lreq []byte
				lreq = pwVarintField(lreq, 1, uint64(aid))
				lreq = pwVarintField(lreq, 2, uint64(snap.Pets[i].UID))
				lreq = pwVarintField(lreq, 3, 0)
				_, _ = p.dailyRoundTrip(PETS_ONE_KEY_LOCK_CMD, SERVER_PETS_ONE_KEY_LOCK, lreq, 3*time.Second)
				time.Sleep(80 * time.Millisecond)
			}
		}

		passOps := 0
		// 2. Condense unlocked fodder (up to Thiên Phẩm = 4, stopGen = 99) via OneKeyBreed (237233).
		var breq []byte
		breq = pwVarintField(breq, 1, uint64(aid))
		breq = pwVarintField(breq, 2, 4)  // highQuality = 4 (Thiên Phẩm trở xuống; giữ nguyên Tiên/Thần Phẩm)
		breq = pwVarintField(breq, 3, 99) // stopGeneration = 99
		if braw, err := p.dailyRoundTrip(PETS_ONE_KEY_BREED_CMD, SERVER_PETS_ONE_KEY_BREED, breq, 4*time.Second); err == nil {
			if ret, _ := tylooExtractFieldBytes(braw, 1); ret == 0 {
				// Check if any removedPetUids (field 3) occurred
				if _, pendBytes := tylooExtractFieldBytes(braw, 5); len(pendBytes) > 0 {
					_ = p.pfResolvePending(aid, pfParsePending(pendBytes))
				}
				if _, remBytes := tylooExtractFieldBytes(braw, 3); len(remBytes) > 0 {
					passOps++
				}
			}
		}

		// 3. Re-sync and feed unlocked non-Top-3 pets directly into Top 3 carry pets (237203).
		_ = p.PetsFightSync()
		snap = p.PetsFightSnapshotOf()
		if snap.Pending != nil {
			_ = p.pfResolvePending(aid, snap.Pending)
			_ = p.PetsFightSync()
			snap = p.PetsFightSnapshotOf()
		}
		if len(snap.Pets) > 3 {
			// Upgrade Top 3 EVENLY: pick the Top 3 pet with the LOWEST generation first
			// (tie-break: higher quality first) so all 3 battle pets grow together!
			topN := 3
			if len(snap.Pets) < topN {
				topN = len(snap.Pets)
			}
			targets := make([]int, topN)
			for i := 0; i < topN; i++ {
				targets[i] = i
			}
			sort.SliceStable(targets, func(a, b int) bool {
				pa, pb := snap.Pets[targets[a]], snap.Pets[targets[b]]
				if pa.Generation != pb.Generation {
					return pa.Generation < pb.Generation
				}
				return pa.Quality > pb.Quality
			})
			for _, ti := range targets {
				father := snap.Pets[ti]
				if father.Generation >= 99 {
					continue
				}
				for mi := 3; mi < len(snap.Pets); mi++ {
					mother := snap.Pets[mi]
					// Don't sacrifice a higher-quality pet into a lower-quality father.
					if mother.Quality > father.Quality {
						continue
					}
					var freq []byte
					freq = pwVarintField(freq, 1, uint64(aid))
					freq = pwVarintField(freq, 2, uint64(father.UID))
					freq = pwVarintField(freq, 3, uint64(mother.UID))
					fraw, err := p.dailyRoundTrip(PETS_FUSION_CMD, SERVER_PETS_FUSION, freq, 4*time.Second)
					if err != nil {
						continue
					}
					if ret, _ := tylooExtractFieldBytes(fraw, 1); ret == 0 {
						passOps++
						if _, pendBytes := tylooExtractFieldBytes(fraw, 5); len(pendBytes) > 0 {
							_ = p.pfResolvePending(aid, pfParsePending(pendBytes))
						}
						time.Sleep(150 * time.Millisecond)
						break // father UID changed -> refresh pet list on next pass
					}
				}
				if passOps > 0 {
					break
				}
			}
		}
		totalOps += passOps
		if passOps == 0 {
			p.pfSetArenaFormations(aid, topUIDs)
			break
		}
	}
	_ = p.PetsFightSync()
	snap := p.PetsFightSnapshotOf()
	var topUIDs []int32
	for i := 0; i < len(snap.Pets) && i < 3; i++ {
		topUIDs = append(topUIDs, snap.Pets[i].UID)
	}
	p.pfSetArenaFormations(aid, topUIDs)
	return totalOps, fmt.Sprintf("Đã nâng cấp & luyện yêu %d lượt (ưu tiên phẩm chất) · Top 1: %s · %d thú",
		totalOps, snap.TopPetSummary, snap.PetCount)
}

// PetsFightUpgradeTopPets runs quality-first Top 3 upgrade + 3v3 formation sync.
func (p *Player) PetsFightUpgradeTopPets() string {
	aid := p.pfActID()
	if aid <= 0 {
		return "Loạn Đấu Linh Thú chưa mở"
	}
	_, msg := p.pfUpgradeTopPetsCycle(aid)
	return msg
}

// PetsFightPushStages intelligently pushes stages (237210) using Top strongest pets,
// using exact slot count from 21003 stageConfigs (or smart 1->2->3 order for early stages)
// with 1.1s pacing so server battle CD never rejects valid stages.
func (p *Player) PetsFightPushStages() string {
	aid := p.pfActID()
	if aid <= 0 {
		return "Loạn Đấu Linh Thú chưa mở"
	}
	// Ensure 21003 config is loaded if not cached yet.
	if petsStageNeedSlots(1) == 0 {
		p.write(pack.Pack(ACTIVITY_GET_DATA_CMD, tylooReqActID(aid), p.UID))
		time.Sleep(400 * time.Millisecond)
	}
	_ = p.PetsFightSync()
	cleared := 0
	var lastRet int32
	for step := 0; step < 50; step++ {
		snap := p.PetsFightSnapshotOf()
		if len(snap.Pets) == 0 {
			break
		}
		nextStage := snap.StageID + 1
		maxSlots := len(snap.Pets)
		if maxSlots > 3 {
			maxSlots = 3
		}
		// Build ordered candidate slot counts: exact config first, else 1->2->3 for early stages, 3->2->1 for late stages.
		var trySlots []int
		seenSlot := map[int]bool{}
		addSlot := func(k int) {
			if k >= 1 && k <= maxSlots && !seenSlot[k] {
				seenSlot[k] = true
				trySlots = append(trySlots, k)
			}
		}
		if exact := petsStageNeedSlots(nextStage); exact > 0 {
			addSlot(exact)
		}
		if nextStage <= 5 {
			addSlot(1)
			addSlot(2)
			addSlot(3)
		} else if nextStage <= 10 {
			addSlot(2)
			addSlot(1)
			addSlot(3)
		} else {
			addSlot(3)
			addSlot(2)
			addSlot(1)
		}

		won := false
		for idx, k := range trySlots {
			if idx > 0 {
				time.Sleep(1100 * time.Millisecond) // respect server battle CD between slot probes
			}
			var req []byte
			req = pwVarintField(req, 1, uint64(aid))
			req = pwVarintField(req, 2, uint64(nextStage))
			for i := 0; i < k; i++ {
				req = pwVarintField(req, 3, uint64(snap.Pets[i].UID))
			}
			raw, err := p.dailyRoundTrip(PETS_STAGE_BATTLE_CMD, SERVER_PETS_STAGE_BATTLE, req, 4*time.Second)
			if err != nil {
				break
			}
			ret, _ := tylooExtractFieldBytes(raw, 1)
			lastRet = int32(ret)
			if ret != 0 {
				continue
			}
			// Parse win (field 2 = bool)
			b := raw
			for len(b) > 0 {
				num, typ, n := protowire.ConsumeTag(b)
				if n < 0 {
					break
				}
				b = b[n:]
				if num == 2 && typ == protowire.VarintType {
					v, m := protowire.ConsumeVarint(b)
					if m >= 0 {
						won = v != 0
					}
					break
				}
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
			break
		}
		if !won {
			break
		}
		cleared++
		_ = p.pfTryHillUpgrade(aid)
		time.Sleep(1100 * time.Millisecond) // respect server battle CD between consecutive stages
		_ = p.PetsFightSync()
	}
	snap := p.PetsFightSnapshotOf()
	if cleared == 0 && lastRet != 0 {
		return fmt.Sprintf("Đã leo thêm 0 ải (hiện tại: Ải %d · mã %d · Top 1: %s)", snap.StageID, lastRet, snap.TopPetSummary)
	}
	return fmt.Sprintf("Đã leo thêm %d ải (hiện tại: Ải %d · Top 1: %s)", cleared, snap.StageID, snap.TopPetSummary)
}

// PetsFightUnionBossGated enforces the user's strict prerequisite before Union Boss (237211):
// ONLY fights Union Boss after (1) ALL Cần Bắt Linh & Linh Khế are exhausted AND
// (2) NO further pet upgrades are possible today! Also claims all defeated boss rewards (237212).
func (p *Player) PetsFightUnionBossGated() string {
	aid := p.pfActID()
	if aid <= 0 {
		return "Loạn Đấu Linh Thú chưa mở"
	}
	// Step 1: Exhaust Cần Bắt Linh & Linh Khế + upgrade Dãy Nguồn Cội.
	_ = p.PetsFightUseAllRodsAndDraw()
	// Step 2: Exhaust all pet upgrades (quality-first Top 3 + OneKeyBreed + Fusion).
	for guard := 0; guard < 3; guard++ {
		ops, _ := p.pfUpgradeTopPetsCycle(aid)
		if ops == 0 {
			break
		}
	}
	// Step 3: Push any newly winnable stages first (may unlock HillUpgrade / rewards).
	_ = p.PetsFightPushStages()
	_ = p.PetsFightSync()
	snap := p.PetsFightSnapshotOf()
	if snap.DrawTicket > 0 {
		return fmt.Sprintf("Chưa đánh Boss Bang vì vẫn còn %d Linh Khế chưa rút hết", snap.DrawTicket)
	}
	if len(snap.Pets) == 0 {
		return "Chưa có Linh Thú để Thảo Phạt Bang"
	}

	// Claim defeated boss rewards (237212)
	claimedBoss := 0
	for bid := int32(1); bid <= snap.BossID; bid++ {
		if snap.ReceivedBossIDs[int64(bid)] {
			continue
		}
		var rreq []byte
		rreq = pwVarintField(rreq, 1, uint64(aid))
		rreq = pwVarintField(rreq, 2, uint64(bid))
		if raw, err := p.dailyRoundTrip(PETS_BOSS_REWARD_CMD, SERVER_PETS_BOSS_REWARD, rreq, 3*time.Second); err == nil {
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
				claimedBoss++
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Attack current Union Boss with Top 3 strongest pets until daily quota exhausted.
	hits := 0
	if snap.BossID > 0 && snap.BossUnlocked && !snap.BossKilled {
		topN := len(snap.Pets)
		if topN > 3 {
			topN = 3
		}
		for i := 0; i < 10; i++ {
			var req []byte
			req = pwVarintField(req, 1, uint64(aid))
			req = pwVarintField(req, 2, uint64(snap.BossID))
			for j := 0; j < topN; j++ {
				req = pwVarintField(req, 3, uint64(snap.Pets[j].UID))
			}
			raw, err := p.dailyRoundTrip(PETS_BOSS_BATTLE_CMD, SERVER_PETS_BOSS_BATTLE, req, 4*time.Second)
			if err != nil {
				break
			}
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
				break
			}
			hits++
			time.Sleep(350 * time.Millisecond)
		}
	}
	_ = p.PetsFightSync()
	return fmt.Sprintf("Thảo Phạt Bang xong (sau khi đã hết Cần Bắt Linh & hết nâng cấp): đánh %d lượt Boss #%d · nhận %d thưởng Boss",
		hits, snap.BossID, claimedBoss)
}

// PetsFightArenaDrain sets Top 3 strongest pets (237219) and drains available free
// Arena tickets (237222) against the weakest opponent in ArenaInfo (237220).
func (p *Player) PetsFightArenaDrain() string {
	aid := p.pfActID()
	if aid <= 0 {
		return "Loạn Đấu Linh Thú chưa mở"
	}
	_ = p.PetsFightSync()
	snap := p.PetsFightSnapshotOf()
	if snap.StageID < 6 {
		return fmt.Sprintf("Đạo Đài Đấu Thú 3v3 mở sau khi qua Ải 6 (hiện tại: Ải %d)", snap.StageID)
	}
	var topUIDs []int32
	for i := 0; i < len(snap.Pets) && i < 3; i++ {
		topUIDs = append(topUIDs, snap.Pets[i].UID)
	}
	p.pfSetArenaFormations(aid, topUIDs)

	fights := 0
	for step := 0; step < 15; step++ {
		_ = p.PetsFightSync()
		snap = p.PetsFightSnapshotOf()
		if snap.ArenaTickets <= 0 || len(snap.Opponents) == 0 {
			break
		}
		// Pick weakest opponent by DefPower (NPCs/lower power first).
		opps := append([]PetsFightArenaOpp(nil), snap.Opponents...)
		sort.SliceStable(opps, func(i, j int) bool {
			return opps[i].DefPower.Cmp(opps[j].DefPower) < 0
		})
		target := opps[0]
		var req []byte
		req = pwVarintField(req, 1, uint64(aid))
		req = pwVarintField(req, 2, uint64(target.PlayerID))
		req = pwVarintField(req, 3, uint64(target.Rank))
		raw, err := p.dailyRoundTrip(PETS_ARENA_BATTLE_CMD, SERVER_PETS_ARENA_BATTLE, req, 4*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		fights++
		time.Sleep(350 * time.Millisecond)
	}
	_ = p.PetsFightSync()
	snap = p.PetsFightSnapshotOf()
	return fmt.Sprintf("Đạo Đài 3v3: đã xếp Top 3 & đánh %d trận (hạng #%d · còn %d phiếu)",
		fights, snap.ArenaRank, snap.ArenaTickets)
}

// PetsFightRunWelfare runs full automatic Welfare Parity:
// Tế lễ (237224) + Thưởng ngày Đạo Đài (237225) + Thưởng Boss Bang (237212) +
// Quét Thành tựu/Chiến Lệnh/Mốc (21003/21045/21033) + Mua gói Free/QC/Tiên Ngọc (21005).
func (p *Player) PetsFightRunWelfare() string {
	aid := p.pfActID()
	if aid <= 0 {
		return "Loạn Đấu Linh Thú chưa mở"
	}
	_ = p.PetsFightSync()
	snap := p.PetsFightSnapshotOf()
	_, _ = p.dailyRoundTrip(PETS_WORSHIP_CMD, SERVER_PETS_WORSHIP, tylooReqActID(aid), 3*time.Second)
	_, _ = p.dailyRoundTrip(PETS_ARENA_DAILY_CMD, SERVER_PETS_ARENA_DAILY, tylooReqActID(aid), 3*time.Second)
	bossRwd := 0
	for bid := int32(1); bid <= snap.BossID; bid++ {
		if snap.ReceivedBossIDs[int64(bid)] {
			continue
		}
		var rreq []byte
		rreq = pwVarintField(rreq, 1, uint64(aid))
		rreq = pwVarintField(rreq, 2, uint64(bid))
		if raw, err := p.dailyRoundTrip(PETS_BOSS_REWARD_CMD, SERVER_PETS_BOSS_REWARD, rreq, 3*time.Second); err == nil {
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret == 0 {
				bossRwd++
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Ensure 21003 config is actually received before sweeping packs & achievements.
	st := p.phase2Ensure()
	st.mu.Lock()
	hasCfg := st.cfgByTy[petsFightActivityType] != nil
	st.mu.Unlock()
	if !hasCfg {
		p.activityPull(aid)
		for w := 0; w < 15; w++ {
			time.Sleep(200 * time.Millisecond)
			st.mu.Lock()
			hasCfg = st.cfgByTy[petsFightActivityType] != nil
			st.mu.Unlock()
			if hasCfg {
				break
			}
		}
	}
	bought, claimed := p.phase2RunGeneric21003(petsFightActivityType, aid)
	claimed += p.BlindSweepAchievementsAndRanks(aid, nil)
	claimed += p.peakDuelClaimAllReadyTasks()
	return fmt.Sprintf("Phúc lợi xong: Tế lễ + Thưởng ngày 3v3 + %d thưởng Boss + %d mốc/thành tựu + %d gói Free/Ngọc",
		bossRwd, claimed, bought)
}

// ---- Web Page & Actions (/ev/loandaulinhthu) -------------------------------

func (t *TeleBot) webPetsFightPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webPetsFightAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/loandaulinhthu", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, petsFightActivityType, 0)
	type row struct {
		U      model.User
		Online bool
		Snap   PetsFightSnapshot
	}
	var rows []row
	onN := 0
	for _, a := range accs {
		var pl *Player
		var snap PetsFightSnapshot
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					pl = p
					onN++
					snap = p.PetsFightSnapshotOf()
				}
			}
		}
		rows = append(rows, row{U: a, Online: pl != nil, Snap: snap})
	}
	t.webRender(w, r, "ev_petsfight", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Rows": rows, "OnlineN": onN, "TotalN": len(rows),
	})
}

func (t *TeleBot) webPetsFightAction(r *http.Request, chatID int64, leaderID string) string {
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Loạn Đấu): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}

	switch act {
	case "sync_all":
		return forAll("đồng bộ Loạn Đấu Linh Thú", func(p *Player) string { return p.PetsFightSync() })
	case "draw_all":
		return forAll("dùng hết Cần Bắt Linh & rút Linh Khế + nâng Dãy Nguồn Cội", func(p *Player) string { return p.PetsFightUseAllRodsAndDraw() })
	case "upgrade_all":
		return forAll("nâng cấp Top 3 Linh Thú (ưu tiên phẩm chất) & xếp 3v3", func(p *Player) string { return p.PetsFightUpgradeTopPets() })
	case "stage_all":
		return forAll("leo ải Loạn Đấu Linh Thú", func(p *Player) string { return p.PetsFightPushStages() })
	case "boss_all":
		return forAll("chạy trọn chu trình (hết Cần -> hết nâng cấp -> leo ải -> Thảo Phạt Bang)", func(p *Player) string { return p.PetsFightUnionBossGated() })
	case "arena_all":
		return forAll("xếp Top 3 & đánh Đạo Đài Đấu Thú 3v3", func(p *Player) string { return p.PetsFightArenaDrain() })
	case "welfare_all":
		return forAll("nhận toàn bộ phúc lợi, thưởng & gói Free/Ngọc", func(p *Player) string { return p.PetsFightRunWelfare() })
	case "draw_one", "upgrade_one", "stage_one", "boss_one", "arena_one", "welfare_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		switch act {
		case "draw_one":
			go func() { t.pushNotify(chatID, a.Username+" (Loạn Đấu): "+pl.PetsFightUseAllRodsAndDraw()) }()
			return "Đang dùng hết Cần Bắt Linh & rút Linh Khế cho " + a.Username + "…"
		case "upgrade_one":
			go func() { t.pushNotify(chatID, a.Username+" (Loạn Đấu): "+pl.PetsFightUpgradeTopPets()) }()
			return "Đang nâng cấp Top 3 Linh Thú cho " + a.Username + "…"
		case "stage_one":
			go func() { t.pushNotify(chatID, a.Username+" (Loạn Đấu): "+pl.PetsFightPushStages()) }()
			return "Đang leo ải cho " + a.Username + "…"
		case "boss_one":
			go func() { t.pushNotify(chatID, a.Username+" (Loạn Đấu): "+pl.PetsFightUnionBossGated()) }()
			return "Đang chạy trọn chu trình & Thảo Phạt Bang cho " + a.Username + "…"
		case "arena_one":
			go func() { t.pushNotify(chatID, a.Username+" (Loạn Đấu): "+pl.PetsFightArenaDrain()) }()
			return "Đang đánh Đạo Đài 3v3 cho " + a.Username + "…"
		case "welfare_one":
			go func() { t.pushNotify(chatID, a.Username+" (Loạn Đấu): "+pl.PetsFightRunWelfare()) }()
			return "Đang nhận phúc lợi Loạn Đấu cho " + a.Username + "…"
		}
	}
	return "!!thao tác không hợp lệ"
}
