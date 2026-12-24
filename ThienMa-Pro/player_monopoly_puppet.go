package tytd_go

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

// Bespoke engines & UIs for:
//   - 131 Tứ Thánh Bảo Vực (MONOPOLY — 213101..213142)
//   - 321 Ngự Khôi Tranh Phong (PUPPET_WARFARE — 232101..232135)

const (
	MONO_ASSIST_LIST_CMD   = "00034070" // 213104 -> 3330
	MONO_USE_ITEM_CMD      = "00034071" // 213105 -> 3331
	MONO_RESCUE_TRAP_CMD   = "00034073" // 213107 -> 3333
	MONO_ASSIST_ATK_CMD    = "00034079" // 213113 -> 3339
	MONO_REMOTE_DICE_CMD   = "0003407c" // 213116 -> 333c
	SERVER_MONO_ASSIST     = "3330"
	SERVER_MONO_USE_ITEM   = "3331"
	SERVER_MONO_RESCUE     = "3333"
	SERVER_MONO_ASSIST_ATK = "3339"
	SERVER_MONO_REMOTE     = "333c"

	PUPPET_USE_ITEM_CMD     = "00038aa8" // 232104 -> 7d68
	PUPPET_ASSIST_LIST_CMD  = "00038aa9" // 232105 -> 7d69
	PUPPET_RESCUE_TRAP_CMD  = "00038aaa" // 232106 -> 7d6a
	PUPPET_ASSIST_ATK_CMD   = "00038aab" // 232107 -> 7d6b
	PUPPET_OPEN_BOX_CMD     = "00038abb" // 232123 -> 7d7b
	PUPPET_USE_FIGHT_CMD    = "00038abf" // 232127 -> 7d7f
	SERVER_PUPPET_USE_ITEM  = "7d68"
	SERVER_PUPPET_ASSIST    = "7d69"
	SERVER_PUPPET_RESCUE    = "7d6a"
	SERVER_PUPPET_ATK       = "7d6b"
	SERVER_PUPPET_OPEN_BOX  = "7d7b"
	SERVER_PUPPET_USE_FIGHT = "7d7f"
)

// ---- 131 MONOPOLY ----------------------------------------------------------

type MonopolyConfig struct {
	UseStaminaItem   bool `json:"use_stamina_item"`
	AutoMatch3Event  bool `json:"auto_match3_event"`
	AutoRescueAssist bool `json:"auto_rescue_assist"`
	AutoBlessing     bool `json:"auto_blessing"`
	BuyJadePacks     bool `json:"buy_jade_packs"`
	SpePathMinCount  int  `json:"spe_path_min_count"` // 0=tắt (không tiêu Như Ý Bàn), 1..3=ngưỡng Mảnh Đỏ tối thiểu để dùng Như Ý Bàn trong Thượng Cổ Linh Trận
}

func defaultMonopolyConfig() MonopolyConfig {
	return MonopolyConfig{AutoMatch3Event: true, AutoRescueAssist: true, AutoBlessing: true, BuyJadePacks: true}
}

type MonopolySnapshot struct {
	Synced         bool
	Position       int32
	Strength       int32
	Score          int32
	DoubleCount    int32
	Trapped        bool
	UnionRank      int32
	UnionScore     int32
	HasMatch3      bool
	Match3Tiles    []MonoBlessingTile
	HasMonster       bool
	MonsterEventID   int32
	HasDarkGrid      bool
	DarkGridPlayerOn int32
	DarkGridRewards  []string
	ActiveEventID    int32
	LastSyncStr      string
}

type monoPuppetState struct {
	mu                  sync.Mutex
	monoSnap            MonopolySnapshot
	monoMapEvents       map[int32]int32
	monoEventIDByType   map[int32]int32
	monoSpePathRareIDs  map[int32]bool
	monoSpePathMinCount int
	monoBlessingEventID int32
	puppetSnap          PuppetSnapshot
	puppetEquips        []PuppetEquipInfo
	puppetEquipMeta     map[int32]PuppetEquipMeta
	puppetSmeltDemands  []int32
	puppetForgeLimit    int32
}

func (p *Player) mpEnsure() *monoPuppetState {
	p.MPMu.Lock()
	defer p.MPMu.Unlock()
	if p.MP == nil {
		p.MP = &monoPuppetState{}
	}
	return p.MP
}

func (p *Player) MonopolySnapshotOf() MonopolySnapshot {
	st := p.mpEnsure()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.monoSnap
}

func (p *Player) MonopolySync() string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok {
		return "Tứ Thánh Bảo Vực (131) chưa mở"
	}
	raw, err := p.phase2RoundTrip(MONO_ENTER_MAP_CMD, SERVER_MONO_ENTER_MAP, tylooReqActID(aid), 5*time.Second)
	if err != nil {
		return "Đồng bộ Tứ Thánh Bảo Vực: timeout"
	}
	var snap MonopolySnapshot
	snap.Synced = true
	snap.LastSyncStr = time.Now().In(ictZone).Format("15:04:05")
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
						snap.Position = int32(v)
					case 6:
						snap.Strength = int32(v)
					case 9:
						snap.Trapped = int64(v) > time.Now().UnixMilli()
					case 10:
						snap.DoubleCount = int32(v)
					case 11:
						snap.Score = int32(v)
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
		case num == 4 && typ == protowire.BytesType:
			// MonopolyEventDoingInfoEntity: 1=monsterInfo, 2=blessingMsg (12-tile match-3), 3=darkGridRewardList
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
				if styp == protowire.BytesType {
					inner, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					switch sn {
					case 1: // monsterInfo -> MonopolyMonsterMsg (eventId = 6)
						if len(inner) > 0 {
							snap.HasMonster = true
							mb := inner
							for len(mb) > 0 {
								mn, mtyp, mnn := protowire.ConsumeTag(mb)
								if mnn < 0 {
									break
								}
								mb = mb[mnn:]
								if mn == 6 && mtyp == protowire.VarintType {
									v, mk := protowire.ConsumeVarint(mb)
									if mk < 0 {
										break
									}
									snap.MonsterEventID = int32(v)
									mb = mb[mk:]
								} else {
									mk := protowire.ConsumeFieldValue(mn, mtyp, mb)
									if mk < 0 {
										break
									}
									mb = mb[mk:]
								}
							}
						}
					case 2: // blessingMsg -> Tiên Thú Ban Phước (12-tile match-3)
						tiles, rwd := decodeMonoBlessingMsg(inner)
						snap.Match3Tiles = tiles
						snap.HasMatch3 = (rwd == "")
					case 3: // darkGridRewardList -> MonopolyDarkGridRewardMsg{playerOn=1, repeated string reward=2}
						if len(inner) > 0 {
							snap.HasDarkGrid = true
							snap.DarkGridPlayerOn, snap.DarkGridRewards = decodeMonoDarkGridMsg(inner)
						}
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
		case num == 10 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.UnionRank = int32(v)
			b = b[m:]
		case num == 11 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.UnionScore = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	st := p.mpEnsure()
	st.mu.Lock()
	st.monoSnap = snap
	st.mu.Unlock()
	return fmt.Sprintf("Ô %d · Lực %d · Điểm %d · Hạng bang #%d", snap.Position, snap.Strength, snap.Score, snap.UnionRank)
}

func (p *Player) MonopolyRemoteDice(steps int32) string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok {
		return "Tứ Thánh Bảo Vực (131) chưa mở"
	}
	if steps < 1 || steps > 6 {
		steps = 6
	}
	raw, err := p.phase2RoundTrip(MONO_REMOTE_DICE_CMD, SERVER_MONO_REMOTE, tylooReqUseItem(aid, steps), 5*time.Second)
	if err != nil {
		return "Xúc xắc điều khiển: timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 2)
	if ret != 0 {
		return fmt.Sprintf("Xúc xắc điều khiển (%d bước): từ chối (ret=%d — có thể hết xúc xắc điều khiển)", steps, ret)
	}
	_, _ = p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE, tylooReqActID(aid), 3*time.Second)
	return fmt.Sprintf("Đã tung Xúc xắc điều khiển %d bước!", steps)
}

func (p *Player) MonopolyAssistAndRescue() string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok {
		return "Tứ Thánh Bảo Vực (131) chưa mở"
	}
	raw, err := p.phase2RoundTrip(MONO_ASSIST_LIST_CMD, SERVER_MONO_ASSIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return "Hỗ trợ đồng minh Tứ Thánh: timeout"
	}
	rescued, attacked := 0, 0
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
			var pid int64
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
					pid = int64(v)
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if pid > 0 {
				p.write(pack.Pack(MONO_RESCUE_TRAP_CMD, tylooReqRecordID(aid, pid), p.UID))
				rescued++
				time.Sleep(120 * time.Millisecond)
			}
		} else if num == 3 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var muid int64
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
					muid = int64(v)
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if muid > 0 {
				p.write(pack.Pack(MONO_ASSIST_ATK_CMD, tylooReqRecordID(aid, muid), p.UID))
				attacked++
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
	return fmt.Sprintf("Đã cứu %d đồng đội dính bẫy, đánh hỗ trợ %d quái", rescued, attacked)
}

// ---- 321 PUPPET WARFARE ----------------------------------------------------

type PuppetConfig struct {
	UseStaminaItem    bool   `json:"use_stamina_item"`
	UseFightNumItem   bool   `json:"use_fight_num_item"`
	AutoWearEquip     bool   `json:"auto_wear_equip"`
	AutoOptimizeSlots bool   `json:"auto_optimize_slots"`
	AutoResolveEquip  bool   `json:"auto_resolve_equip"`
	AutoForge3Times   bool   `json:"auto_forge_3_times"`
	ForgePriorityMode string `json:"forge_priority_mode"` // "appearance_quality_level" | "appearance_low_level"
	AutoOpenBox       bool   `json:"auto_open_box"`
	AutoRescueAssist  bool   `json:"auto_rescue_assist"`
	AutoSparWelfare   bool   `json:"auto_spar_welfare"`
	BuyJadePacks      bool   `json:"buy_jade_packs"`
}

func defaultPuppetConfig() PuppetConfig {
	return PuppetConfig{
		AutoWearEquip:     true,
		AutoOptimizeSlots: true,
		AutoResolveEquip:  true,
		AutoForge3Times:   true,
		ForgePriorityMode: "appearance_quality_level",
		AutoOpenBox:       true,
		AutoRescueAssist:  true,
		AutoSparWelfare:   true,
		BuyJadePacks:      true,
	}
}

type PuppetSnapshot struct {
	Synced        bool
	Position      int32
	Strength      int32
	PuppetLevel   int32
	Power         string
	BattleNum     int32
	Exp           int32
	Trapped       bool
	EquippedCount int
	BagCount      int
	ResolveNum       int32
	ResolveTimes     int32
	ActiveEventID    int32
	HasUnDealMonster bool
	FixTimes         int32
	FreeChalls       int32
	LastSyncStr      string
}

func (p *Player) PuppetSnapshotOf() PuppetSnapshot {
	st := p.mpEnsure()
	st.mu.Lock()
	snap := st.puppetSnap
	st.mu.Unlock()
	c := p.puppetEx()
	c.mu.Lock()
	snap.FreeChalls = c.freeChalls
	c.mu.Unlock()
	return snap
}

func (p *Player) PuppetSync() string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	raw, err := p.phase2RoundTrip(PUPPET_ENTER_MAP_CMD, SERVER_PUPPET_ENTER_MAP, tylooReqActID(aid), 5*time.Second)
	if err != nil {
		return "Đồng bộ Ngự Khôi: timeout"
	}
	var snap PuppetSnapshot
	var equips []PuppetEquipInfo
	snap.Synced = true
	snap.LastSyncStr = time.Now().In(ictZone).Format("15:04:05")
	// Parse top-level PuppetEnterMapResp fields: 2=playerData, 12=eventId, 16=fixTimes
	top := raw
	for len(top) > 0 {
		num, typ, n := protowire.ConsumeTag(top)
		if n < 0 {
			break
		}
		top = top[n:]
		switch {
		case num == 2 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(top)
			if m < 0 {
				break
			}
			top = top[m:]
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
						snap.Position = int32(v)
					case 4:
						snap.Strength = int32(v)
					case 9:
						snap.PuppetLevel = int32(v)
					case 13:
						snap.Trapped = int64(v) > time.Now().UnixMilli()
					case 15:
						snap.Exp = int32(v)
					case 16:
						snap.ResolveNum = int32(v)
					case 17:
						snap.ResolveTimes = int32(v)
					case 18:
						snap.BattleNum = int32(v)
					}
					sub = sub[k:]
				} else if sn == 7 && styp == protowire.BytesType {
					s, k := protowire.ConsumeString(sub)
					if k < 0 {
						break
					}
					snap.Power = s
					sub = sub[k:]
				} else if sn == 10 && styp == protowire.BytesType {
					eqBytes, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					eq := decodePuppetEquipMsg(eqBytes)
					if eq.ID != 0 {
						equips = append(equips, eq)
						if puppetIsEquipped(eq) {
							snap.EquippedCount++
						} else {
							snap.BagCount++
						}
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
		case num == 12 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(top)
			if m < 0 {
				break
			}
			snap.ActiveEventID = int32(v)
			top = top[m:]
		case num == 13 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(top)
			if m < 0 {
				break
			}
			if len(sub) > 0 {
				snap.HasUnDealMonster = true
			}
			top = top[m:]
		case num == 16 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(top)
			if m < 0 {
				break
			}
			snap.FixTimes = int32(v)
			top = top[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, top)
			if m < 0 {
				break
			}
			top = top[m:]
		}
	}
	st := p.mpEnsure()
	st.mu.Lock()
	st.puppetSnap = snap
	st.puppetEquips = equips
	st.mu.Unlock()
	return fmt.Sprintf("Ô %d · Khôi Lỗi Lv.%d · Lực %d · Đồ %d mặc/%d túi · Tách %d",
		snap.Position, snap.PuppetLevel, snap.Strength, snap.EquippedCount, snap.BagCount, snap.ResolveNum)
}

func (p *Player) PuppetOpenBox() string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	p.write(pack.Pack(PUPPET_OPEN_BOX_CMD, tylooReqActID(aid), p.UID))
	return "Đã gửi lệnh mở rương Ngự Khôi"
}

func (p *Player) PuppetUseFightItem(count int32) string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	if count <= 0 {
		count = 1
	}
	p.write(pack.Pack(PUPPET_USE_FIGHT_CMD, tylooReqUseItem(aid, count), p.UID))
	return fmt.Sprintf("Đã gửi lệnh dùng ×%d item thêm lượt khiêu chiến Ngự Khôi", count)
}

func (p *Player) PuppetAssistAndRescue() string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	raw, err := p.phase2RoundTrip(PUPPET_ASSIST_LIST_CMD, SERVER_PUPPET_ASSIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return "Hỗ trợ đồng minh Ngự Khôi: timeout"
	}
	rescued, attacked := 0, 0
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
			var pid int64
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
					pid = int64(v)
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if pid > 0 {
				p.write(pack.Pack(PUPPET_RESCUE_TRAP_CMD, tylooReqRecordID(aid, pid), p.UID))
				rescued++
				time.Sleep(120 * time.Millisecond)
			}
		} else if num == 3 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var muid int64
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
					muid = int64(v)
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if muid > 0 {
				p.write(pack.Pack(PUPPET_ASSIST_ATK_CMD, tylooReqRecordID(aid, muid), p.UID))
				attacked++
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
	return fmt.Sprintf("Đã cứu %d đồng đội dính bẫy, đánh hỗ trợ %d quái", rescued, attacked)
}

// ---- Web Handlers for /ev/tuthanh & /ev/ngukhoi ----------------------------

func (t *TeleBot) webMonopolyPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webMonopolyAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/tuthanh", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, monoActivityType, 0)
	cfg := defaultMonopolyConfig()
	if len(accs) > 0 {
		accs[0].LoadEventConfig("tuthanh", &cfg)
	}
	type row struct {
		U      model.User
		Online bool
		AutoOn bool
		Snap   MonopolySnapshot
	}
	var rows []row
	var robTargets []MonoRobUnion
	var firstOnline *Player
	onN, auN := 0, 0
	for _, a := range accs {
		var snap MonopolySnapshot
		online := false
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					online = true
					onN++
					if firstOnline == nil {
						firstOnline = pl
					}
					var acfg MonopolyConfig
					a.LoadEventConfig("tuthanh", &acfg)
					pl.SetMonopolySpePathMinCount(acfg.SpePathMinCount)
					snap = pl.MonopolySnapshotOf()
					if len(robTargets) == 0 {
						robTargets = pl.MonopolyRobTargetsOf()
					}
				}
			}
		}
		if a.AutoMonopoly {
			auN++
		}
		rows = append(rows, row{U: a, Online: online, AutoOn: a.AutoMonopoly, Snap: snap})
	}
	if len(robTargets) == 0 && firstOnline != nil && open {
		robTargets = firstOnline.MonopolySyncRobList()
	}
	t.webRender(w, r, "ev_monopoly", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Cfg": cfg, "Rows": rows,
		"OnlineN": onN, "AutoN": auN, "TotalN": len(rows), "RobTargets": robTargets,
	})
}

func (t *TeleBot) webMonopolyAction(r *http.Request, chatID int64, leaderID string) string {
	d := t.ydb.GetDB()
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	targetUnionID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_union_id")), 10, 64)
	cnt, _ := strconv.Atoi(r.FormValue("count"))
	if cnt <= 0 {
		cnt = 1
	}
	steps, _ := strconv.Atoi(r.FormValue("steps"))
	if steps < 0 || steps > 6 {
		steps = 0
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Tứ Thánh): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}
	switch act {
	case "save_spepath_all":
		minCnt, _ := strconv.Atoi(r.FormValue("spe_path_min_count"))
		if minCnt < 0 || minCnt > 3 {
			minCnt = 0
		}
		for i := range accs {
			c := defaultMonopolyConfig()
			accs[i].LoadEventConfig("tuthanh", &c)
			c.SpePathMinCount = minCnt
			accs[i].SaveEventConfig("tuthanh", c)
			_ = model.CreateUser(d, &accs[i])
			if pl, _ := getOnline(accs[i].ID); pl != nil {
				pl.SetMonopolySpePathMinCount(minCnt)
			}
		}
		if minCnt == 0 {
			return fmt.Sprintf("Đã TẮT dùng Như Ý Bàn trong Thượng Cổ Linh Trận cho %d tài khoản", len(accs))
		}
		return fmt.Sprintf("Đã bật tự dùng Như Ý Bàn khi gặp ≥%d Mảnh Đỏ trong Thượng Cổ Linh Trận cho %d tài khoản", minCnt, len(accs))
	case "save_strategy_all":
		cfg := MonopolyConfig{
			UseStaminaItem:   r.FormValue("use_stamina_item") == "on",
			AutoMatch3Event:  r.FormValue("auto_match3_event") == "on",
			AutoRescueAssist: r.FormValue("auto_rescue_assist") == "on",
			AutoBlessing:     r.FormValue("auto_blessing") == "on",
			BuyJadePacks:     r.FormValue("buy_jade_packs") == "on",
		}
		for i := range accs {
			accs[i].SaveEventConfig("tuthanh", cfg)
			accs[i].SetEventFlag("tuthanh", func(f *model.EventFlag) { f.UseItem = cfg.UseStaminaItem })
			_ = model.CreateUser(d, &accs[i])
		}
		return fmt.Sprintf("Đã lưu chiến lược Tứ Thánh Bảo Vực cho %d tài khoản", len(accs))
	case "toggle_all_on", "toggle_all_off":
		on := act == "toggle_all_on"
		for i := range accs {
			t.setEventToggleForAccount("tuthanh", &accs[i], on)
		}
		return "Đã cập nhật Auto Tứ Thánh Bảo Vực cho tất cả tài khoản"
	case "toggle_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		t.setEventToggleForAccount("tuthanh", a, r.FormValue("on") == "1")
		return "Đã cập nhật Auto Tứ Thánh cho " + a.Username
	case "sync_all":
		return forAll("đồng bộ Tứ Thánh + DS bang địch", func(p *Player) string {
			_ = p.MonopolySyncRobList()
			return p.MonopolySync()
		})
	case "drain_all", "roll_all":
		return forAll("xả hết thể lực hiện có (không tiêu item)", func(p *Player) string { return p.MonopolyDrainStamina() })
	case "missions_all":
		return forAll("làm nhiệm vụ & nhận thành tựu Tứ Thánh", func(p *Player) string { return p.DoEventDailyMissions(monoActivityType) })
	case "welfare_all":
		return forAll("tế lễ + Phúc Duyên + mua gói Free/Ngọc", func(p *Player) string { return p.MonopolyDailyWelfare() })
	case "sync_rob_list":
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				list := pl.MonopolySyncRobList()
				return fmt.Sprintf("Đã tải %d bang địch có thể cướp", len(list))
			}
		}
		return "!!chưa có tài khoản nào online để tải danh sách bang địch"
	case "rob_all":
		return forAll(fmt.Sprintf("cướp điểm bang địch ×%d", cnt), func(p *Player) string { return p.MonopolyRobEnemyCount(targetUnionID, cnt) })
	case "rob_drain_all":
		return forAll("xả hết Túi Càn Khôn cướp điểm", func(p *Player) string { return p.MonopolyRobEnemyCount(targetUnionID, 0) })
	case "guess_all":
		return forAll("đặt cược & nhận thưởng cược", func(p *Player) string { return p.MonopolyGuessClaim(targetUnionID) })
	case "remote_dice_all":
		lbl := "xúc xắc điều khiển (tự chọn ô ngon)"
		if steps > 0 {
			lbl = fmt.Sprintf("xúc xắc điều khiển %d bước", steps)
		}
		return forAll(lbl, func(p *Player) string { return p.MonopolySmartRemoteDice(int32(steps)) })
	case "match3_all":
		return forAll("chọn 3/12 ô giống nhau", func(p *Player) string { return p.MonopolyPlayMatch3() })
	case "assist_all":
		return forAll("cứu bẫy & đánh quái hỗ trợ bang", func(p *Player) string { return p.MonopolyAssistAndRescue() })
	case "use_stamina_all":
		return forAll(fmt.Sprintf("dùng ×%d bình thể lực (213105)", cnt), func(p *Player) string { return p.UseEventItem("tuthanh", int32(cnt)) })
	case "drain_one":
		pl, a := getOnline(accID)
		if pl == nil {
			return "!!tài khoản chưa online"
		}
		go func() { t.pushNotify(chatID, a.Username+" (Tứ Thánh): "+pl.MonopolyDrainStamina()) }()
		return "Đang xả thể lực (không tiêu item) cho " + a.Username
	case "rob_one":
		pl, a := getOnline(accID)
		if pl == nil {
			return "!!tài khoản chưa online"
		}
		go func() { t.pushNotify(chatID, a.Username+" (Tứ Thánh): "+pl.MonopolyRobEnemy(targetUnionID)) }()
		return "Đang cướp điểm bang địch cho " + a.Username
	case "welfare_one":
		pl, a := getOnline(accID)
		if pl == nil {
			return "!!tài khoản chưa online"
		}
		go func() { t.pushNotify(chatID, a.Username+" (Tứ Thánh): "+pl.MonopolyDailyWelfare()) }()
		return "Đang nhận Phúc lợi + Gói Free/Ngọc cho " + a.Username
	case "sync_one", "roll_one", "remote_dice_one", "match3_one", "assist_one", "use_stamina_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		go func() {
			var res string
			switch act {
			case "sync_one":
				res = pl.MonopolySync()
			case "roll_one":
				res = pl.RunPhase2Welfare(monoActivityType)
			case "remote_dice_one":
				res = pl.MonopolyRemoteDice(int32(steps))
			case "match3_one":
				res = pl.MonopolyPlayMatch3()
			case "assist_one":
				res = pl.MonopolyAssistAndRescue()
			case "use_stamina_one":
				res = pl.UseEventItem("tuthanh", int32(cnt))
			}
			t.pushNotify(chatID, a.Username+" (Tứ Thánh): "+res)
		}()
		return "Đã gửi lệnh cho " + a.Username + "…"
	}
	return "!!thao tác không hợp lệ"
}

func (t *TeleBot) webPuppetPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webPuppetAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/ngukhoi", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, puppetActivityType, 0)
	cfg := defaultPuppetConfig()
	if len(accs) > 0 {
		accs[0].LoadEventConfig("ngukhoi", &cfg)
	}
	type row struct {
		U      model.User
		Online bool
		AutoOn bool
		Snap   PuppetSnapshot
	}
	var rows []row
	var unions []SkyTradeChallengeUnion
	var firstOnline *Player
	onN, auN := 0, 0
	for _, a := range accs {
		var snap PuppetSnapshot
		online := false
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					online = true
					onN++
					if firstOnline == nil {
						firstOnline = pl
					}
					snap = pl.PuppetSnapshotOf()
					if len(unions) == 0 {
						unions = pl.PuppetChallengeUnionsOf()
					}
				}
			}
		}
		if a.AutoPuppetWarfare {
			auN++
		}
		rows = append(rows, row{U: a, Online: online, AutoOn: a.AutoPuppetWarfare, Snap: snap})
	}
	if len(unions) == 0 && firstOnline != nil && open {
		unions = firstOnline.PuppetSyncChallengeList()
	}
	t.webRender(w, r, "ev_puppet", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Cfg": cfg, "Rows": rows,
		"OnlineN": onN, "AutoN": auN, "TotalN": len(rows), "Unions": unions,
	})
}

func (t *TeleBot) webPuppetAction(r *http.Request, chatID int64, leaderID string) string {
	d := t.ydb.GetDB()
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	targetUnionID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_union_id")), 10, 64)
	cnt, _ := strconv.Atoi(r.FormValue("count"))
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Ngự Khôi): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}
	switch act {
	case "save_strategy_all":
		forgeMode := r.FormValue("forge_priority_mode")
		if forgeMode != "appearance_low_level" {
			forgeMode = "appearance_quality_level"
		}
		cfg := PuppetConfig{
			UseStaminaItem:    r.FormValue("use_stamina_item") == "on",
			UseFightNumItem:   r.FormValue("use_fight_num_item") == "on",
			AutoWearEquip:     r.FormValue("auto_wear_equip") == "on",
			AutoOptimizeSlots: r.FormValue("auto_optimize_slots") == "on",
			AutoResolveEquip:  r.FormValue("auto_resolve_equip") == "on",
			AutoForge3Times:   r.FormValue("auto_forge_3_times") == "on",
			ForgePriorityMode: forgeMode,
			AutoOpenBox:       r.FormValue("auto_open_box") == "on",
			AutoRescueAssist:  r.FormValue("auto_rescue_assist") == "on",
			AutoSparWelfare:   r.FormValue("auto_spar_welfare") == "on",
			BuyJadePacks:      r.FormValue("buy_jade_packs") == "on",
		}
		for i := range accs {
			accs[i].SaveEventConfig("ngukhoi", cfg)
			accs[i].SetEventFlag("ngukhoi", func(f *model.EventFlag) { f.UseItem = cfg.UseStaminaItem })
			_ = model.CreateUser(d, &accs[i])
		}
		return fmt.Sprintf("Đã lưu chiến lược Ngự Khôi Tranh Phong cho %d tài khoản", len(accs))
	case "toggle_all_on", "toggle_all_off":
		on := act == "toggle_all_on"
		for i := range accs {
			t.setEventToggleForAccount("ngukhoi", &accs[i], on)
		}
		return "Đã cập nhật Auto Ngự Khôi cho tất cả tài khoản"
	case "toggle_one":
		_, a := getOnline(accID)
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		t.setEventToggleForAccount("ngukhoi", a, r.FormValue("on") == "1")
		return "Đã cập nhật Auto Ngự Khôi cho " + a.Username
	case "sync_all":
		return forAll("đồng bộ Ngự Khôi + DS bang địch", func(p *Player) string {
			_ = p.PuppetSyncChallengeList()
			return p.PuppetSync()
		})
	case "sync_challenge_list":
		for _, a := range accs {
			if pl, _ := getOnline(a.ID); pl != nil {
				list := pl.PuppetSyncChallengeList()
				return fmt.Sprintf("Đã tải %d bang địch có thể khiêu chiến", len(list))
			}
		}
		return "!!chưa có tài khoản nào online"
	case "drain_all", "roll_all":
		cfg := defaultPuppetConfig()
		if len(accs) > 0 {
			accs[0].LoadEventConfig("ngukhoi", &cfg)
		}
		return forAll("xả hết thể lực hiện có (không tiêu item)", func(p *Player) string { return p.PuppetDrainStamina(cfg.ForgePriorityMode) })
	case "missions_all":
		return forAll("làm nhiệm vụ & nhận thành tựu Ngự Khôi", func(p *Player) string { return p.DoEventDailyMissions(puppetActivityType) })
	case "welfare_all":
		return forAll("phúc lợi + linh dịch + thành tựu + gói Free/Ngọc", func(p *Player) string { return p.PuppetDailyWelfare() })
	case "challenge_all":
		return forAll("khiêu chiến bang địch (lượt free)", func(p *Player) string { return p.PuppetChallengeDrain(targetUnionID) })
	case "wear_opt_all":
		return forAll("mặc trang bị, xếp ô tối ưu LC & tách quà", func(p *Player) string {
			r1 := p.PuppetWearAndOptimize()
			r2 := p.PuppetResolveAndClaimBox()
			return r1 + " · " + r2
		})
	case "resolve_all":
		return forAll("tách trang bị thừa & nhận quà tách", func(p *Player) string { return p.PuppetResolveAndClaimBox() })
	case "forge_all":
		cfg := defaultPuppetConfig()
		if len(accs) > 0 {
			accs[0].LoadEventConfig("ngukhoi", &cfg)
		}
		return forAll("rèn đồ 3 lượt (ưu tiên 4 đồ ngoại hình)", func(p *Player) string { return p.PuppetForge3Turns(cfg.ForgePriorityMode) })
	case "open_box_all":
		return forAll("mở rương Ngự Khôi", func(p *Player) string { return p.PuppetOpenBox() })
	case "assist_all":
		return forAll("cứu bẫy & hỗ trợ đồng minh", func(p *Player) string { return p.PuppetAssistAndRescue() })
	case "use_stamina_all":
		return forAll(fmt.Sprintf("hồi thể lực ×%d", cnt), func(p *Player) string { return p.UseEventItem("ngukhoi", int32(cnt)) })
	case "use_fight_all":
		return forAll(fmt.Sprintf("thêm lượt chiến ×%d", cnt), func(p *Player) string { return p.PuppetUseFightItem(int32(cnt)) })
	case "sync_one", "drain_one", "roll_one", "welfare_one", "challenge_one", "wear_opt_one", "resolve_one", "forge_one", "open_box_one", "assist_one", "use_stamina_one", "use_fight_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		cfg := defaultPuppetConfig()
		a.LoadEventConfig("ngukhoi", &cfg)
		go func() {
			var res string
			switch act {
			case "sync_one":
				res = pl.PuppetSync()
			case "drain_one", "roll_one":
				res = pl.PuppetDrainStamina(cfg.ForgePriorityMode)
			case "welfare_one":
				res = pl.PuppetDailyWelfare()
			case "challenge_one":
				res = pl.PuppetChallengeDrain(targetUnionID)
			case "wear_opt_one":
				res = pl.PuppetWearAndOptimize() + " · " + pl.PuppetResolveAndClaimBox()
			case "resolve_one":
				res = pl.PuppetResolveAndClaimBox()
			case "forge_one":
				res = pl.PuppetForge3Turns(cfg.ForgePriorityMode)
			case "open_box_one":
				res = pl.PuppetOpenBox()
			case "assist_one":
				res = pl.PuppetAssistAndRescue()
			case "use_stamina_one":
				res = pl.UseEventItem("ngukhoi", int32(cnt))
			case "use_fight_one":
				res = pl.PuppetUseFightItem(int32(cnt))
			}
			t.pushNotify(chatID, a.Username+" (Ngự Khôi): "+res)
		}()
		return "Đã gửi lệnh cho " + a.Username + "…"
	}
	return "!!thao tác không hợp lệ"
}
