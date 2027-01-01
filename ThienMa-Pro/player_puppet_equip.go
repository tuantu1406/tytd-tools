package tytd_go

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

// Deep gameplay mechanics for:
//   - 321 Ngự Khôi Tranh Phong (PUPPET_WARFARE):
//       * Parse PuppetConfigSyncMsg (21003 uniqueConfig): equipmentConfigs (chara > 0 = 4 appearance equips, buffType, buff), smeltConfigs, forgeLimit
//       * Auto wear stronger equips (232114 S_PUPPET_WEAR_EQUIP)
//       * Auto rearrange equipped grid slots to maximize server-calculated power (232116 S_PUPPET_EQUIP_CHANGE)
//       * Auto resolve surplus equips (232115 S_PUPPET_RESOLVE_EQUIP) & open resolve reward box (232123 S_PUPPET_OPEN_BOX)
//       * Auto handle 3-turn Forge event (232113 S_PUPPET_EVENT_HANDLE): prioritize 4 appearance equips -> quality -> level
//   - 131 Tứ Thánh Bảo Vực (MONOPOLY):
//       * Parse MonopolyConfigSyncMsg (21003 uniqueConfig): mapConfigs, eventConfigs
//       * Auto play 12-tile Match-3 event (MonopolyBlessingMsg via 213123 MonopolyEventHandleReq + MonopolyDrawReq)
//       * Auto handle dark-grid move (213122) & quick-move (213121)

const (
	PUPPET_WEAR_EQUIP_CMD    = "00038ab2" // 232114 -> 7d72
	PUPPET_RESOLVE_EQUIP_CMD = "00038ab3" // 232115 -> 7d73
	PUPPET_EQUIP_CHANGE_CMD  = "00038ab4" // 232116 -> 7d74
	SERVER_PUPPET_WEAR       = "7d72"
	SERVER_PUPPET_RESOLVE    = "7d73"
	SERVER_PUPPET_CHANGE     = "7d74"

	MONO_QUICK_MOVE_CMD  = "00034081" // 213121 -> 3341
	MONO_DARK_GRID_CMD   = "00034082" // 213122 -> 3342
	SERVER_MONO_QUICK    = "3341"
	SERVER_MONO_DARKGRID = "3342"
)

// PuppetEquipInfo holds a single PuppetEquipMsg decoded from wire.
type PuppetEquipInfo struct {
	ID         int64
	EquipID    int32
	EquipLevel int32
	Quality    int32
	Part       int32
	Power      string
	XLine      int32
	YLine      int32
	BasePower  string
}

// PuppetEquipMeta holds static metadata from PuppetEquipmentConfigMsg (21003).
type PuppetEquipMeta struct {
	ID       int32
	Quality  int32
	Type     int32
	Name     string
	BuffType string
	Buff     int32
	Chara    int32 // > 0 means one of the 4 appearance-changing equipments
}

// MonoBlessingTile holds one revealed tile in the 12-tile match-3 event.
type MonoBlessingTile struct {
	Index int32
	Type  int32
}

// mpMergeConfig extracts static configs for 131 Monopoly & 321 Puppet Warfare
// from the 21003 RspGetActivityDetail uniqueConfig payload.
func (p *Player) mpMergeConfig(raw []byte) {
	var resp proto.RspGetActivityDetail
	if err := pb.Unmarshal(raw, &resp); err != nil {
		return
	}
	dc := resp.GetActivity().GetDetailConfig()
	mc := dc.GetCommonConfig().GetMainConfig()
	if mc == nil || len(dc.GetUniqueConfig()) == 0 {
		return
	}
	st := p.mpEnsure()
	actType := mc.GetType()
	uc := dc.GetUniqueConfig()
	switch actType {
		case puppetActivityType:
			eqMeta := map[int32]PuppetEquipMeta{}
			smeltDemands := []int32{}
			forgeLimit := int32(3)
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
				case 6: // repeated PuppetEquipmentConfigMsg equipmentConfigs
					var em PuppetEquipMeta
					s := sub
					for len(s) > 0 {
						sn, styp, snn := protowire.ConsumeTag(s)
						if snn < 0 {
							break
						}
						s = s[snn:]
						if styp == protowire.VarintType {
							v, k := protowire.ConsumeVarint(s)
							if k < 0 {
								break
							}
							switch sn {
							case 2:
								em.ID = int32(v)
							case 3:
								em.Quality = int32(v)
							case 4:
								em.Type = int32(v)
							case 8:
								em.Buff = int32(v)
							case 9:
								em.Chara = int32(v)
							}
							s = s[k:]
						} else if styp == protowire.BytesType && (sn == 5 || sn == 7) {
							str, k := protowire.ConsumeString(s)
							if k < 0 {
								break
							}
							if sn == 5 {
								em.Name = str
							} else {
								em.BuffType = str
							}
							s = s[k:]
						} else {
							k := protowire.ConsumeFieldValue(sn, styp, s)
							if k < 0 {
								break
							}
							s = s[k:]
						}
					}
					if em.ID > 0 {
						eqMeta[em.ID] = em
					}
				case 7: // repeated PuppetLevelConfigMsg levelConfigs (forgeLimit = 7)
					s := sub
					for len(s) > 0 {
						sn, styp, snn := protowire.ConsumeTag(s)
						if snn < 0 {
							break
						}
						s = s[snn:]
						if sn == 7 && styp == protowire.VarintType {
							v, k := protowire.ConsumeVarint(s)
							if k < 0 {
								break
							}
							if int32(v) > forgeLimit {
								forgeLimit = int32(v)
							}
							s = s[k:]
						} else {
							k := protowire.ConsumeFieldValue(sn, styp, s)
							if k < 0 {
								break
							}
							s = s[k:]
						}
					}
				case 12: // repeated PuppetSmeltConfigMsg smeltConfigs (demand = 3)
					s := sub
					for len(s) > 0 {
						sn, styp, snn := protowire.ConsumeTag(s)
						if snn < 0 {
							break
						}
						s = s[snn:]
						if sn == 3 && styp == protowire.VarintType {
							v, k := protowire.ConsumeVarint(s)
							if k < 0 {
								break
							}
							if int32(v) > 0 {
								smeltDemands = append(smeltDemands, int32(v))
							}
							s = s[k:]
						} else {
							k := protowire.ConsumeFieldValue(sn, styp, s)
							if k < 0 {
								break
							}
							s = s[k:]
						}
					}
				}
			}
			sort.Slice(smeltDemands, func(i, j int) bool { return smeltDemands[i] < smeltDemands[j] })
			st.mu.Lock()
			if len(eqMeta) > 0 {
				st.puppetEquipMeta = eqMeta
			}
			if len(smeltDemands) > 0 {
				st.puppetSmeltDemands = smeltDemands
			}
			st.puppetForgeLimit = forgeLimit
			st.mu.Unlock()

		case monoActivityType:
			rareIDs := map[int32]bool{}
			for _, pc := range dc.GetCommonConfig().GetParamConfig() {
				if pc.GetParam() == "QILINGAREA_SECRET_BIG_REWARD_POOL" {
					for _, part := range strings.Split(pc.GetValue(), ";") {
						if id, _ := parseMonoRewardPair(part); id > 0 {
							rareIDs[id] = true
						}
					}
				}
			}
			mapEvents := map[int32]int32{}
			evIDByType := map[int32]int32{}
			var blessingEventID int32
			b := uc
			for len(b) > 0 {
				num, typ, n := protowire.ConsumeTag(b)
				if n < 0 {
					break
				}
				b = b[n:]
				if num == 1 && typ == protowire.BytesType {
					// repeated MonopolyEventConfigMsg eventConfigs: id=2, type=3, drawParam=7
					sub, m := protowire.ConsumeBytes(b)
					if m < 0 {
						break
					}
					b = b[m:]
					var evID, evType int32
					var drawParam string
					s := sub
					for len(s) > 0 {
						sn, styp, snn := protowire.ConsumeTag(s)
						if snn < 0 {
							break
						}
						s = s[snn:]
						if sn == 2 && styp == protowire.VarintType {
							v, k := protowire.ConsumeVarint(s)
							if k < 0 {
								break
							}
							evID = int32(v)
							s = s[k:]
						} else if sn == 3 && styp == protowire.VarintType {
							v, k := protowire.ConsumeVarint(s)
							if k < 0 {
								break
							}
							evType = int32(v)
							s = s[k:]
						} else if sn == 7 && styp == protowire.BytesType {
							str, k := protowire.ConsumeString(s)
							if k < 0 {
								break
							}
							drawParam = str
							s = s[k:]
						} else {
							k := protowire.ConsumeFieldValue(sn, styp, s)
							if k < 0 {
								break
							}
							s = s[k:]
						}
					}
					if evID > 0 && evType > 0 {
						if _, exists := evIDByType[evType]; !exists {
							evIDByType[evType] = evID
						}
					}
					if evID > 0 && (evType == monoEvDraw || strings.TrimSpace(drawParam) != "") {
						blessingEventID = evID
					}
				} else if num == 2 && typ == protowire.BytesType {
					sub, m := protowire.ConsumeBytes(b)
					if m < 0 {
						break
					}
					b = b[m:]
					var pos, ev int32
					s := sub
					for len(s) > 0 {
						sn, styp, snn := protowire.ConsumeTag(s)
						if snn < 0 {
							break
						}
						s = s[snn:]
						if styp == protowire.VarintType {
							v, k := protowire.ConsumeVarint(s)
							if k < 0 {
								break
							}
							if sn == 2 {
								pos = int32(v)
							} else if sn == 3 {
								ev = int32(v)
							}
							s = s[k:]
						} else {
							k := protowire.ConsumeFieldValue(sn, styp, s)
							if k < 0 {
								break
							}
							s = s[k:]
						}
					}
					if pos > 0 && ev > 0 {
						mapEvents[pos] = ev
					}
				} else {
					m := protowire.ConsumeFieldValue(num, typ, b)
					if m < 0 {
						break
					}
					b = b[m:]
				}
			}
			if len(mapEvents) > 0 || len(evIDByType) > 0 || len(rareIDs) > 0 || blessingEventID > 0 {
				st.mu.Lock()
				if len(mapEvents) > 0 {
					st.monoMapEvents = mapEvents
				}
				if len(evIDByType) > 0 {
					st.monoEventIDByType = evIDByType
				}
				if len(rareIDs) > 0 {
					st.monoSpePathRareIDs = rareIDs
				}
				if blessingEventID > 0 {
					st.monoBlessingEventID = blessingEventID
				}
				st.mu.Unlock()
			}
	}
}

// ---- Wire Helpers ----------------------------------------------------------

func parseBigPower(s string) *big.Int {
	s = strings.TrimSpace(s)
	if s == "" {
		return big.NewInt(0)
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return big.NewInt(0)
	}
	return v
}

func decodePuppetEquipMsg(b []byte) PuppetEquipInfo {
	var e PuppetEquipInfo
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch typ {
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return e
			}
			switch num {
			case 1:
				e.ID = int64(v)
			case 2:
				e.EquipID = int32(v)
			case 3:
				e.EquipLevel = int32(v)
			case 4:
				e.Quality = int32(v)
			case 5:
				e.Part = int32(v)
			case 7:
				e.XLine = int32(v)
			case 8:
				e.YLine = int32(v)
			}
			b = b[m:]
		case protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return e
			}
			if num == 6 {
				e.Power = s
			} else if num == 9 {
				e.BasePower = s
			}
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return e
			}
			b = b[m:]
		}
	}
	return e
}

func decodePuppetEquipList(raw []byte, fieldNum protowire.Number) (ret int32, equips []PuppetEquipInfo, power string) {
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
		} else if num == fieldNum && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			eq := decodePuppetEquipMsg(sub)
			if eq.ID != 0 {
				equips = append(equips, eq)
			}
		} else if num == 3 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				break
			}
			power = s
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return ret, equips, power
}

func puppetReqWearEquip(aid int32, equipID int64, x, y int32, takeDown1 int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(equipID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(x))
	b = protowire.AppendTag(b, 4, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(y))
	if takeDown1 > 0 {
		b = protowire.AppendTag(b, 5, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(takeDown1))
	}
	return b
}

func puppetReqResolve(aid int32, ids []int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	for _, id := range ids {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(id))
	}
	return b
}

func puppetReqEquipChange(aid, srcX, srcY, dstX, dstY int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(srcX))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(srcY))
	b = protowire.AppendTag(b, 4, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(dstX))
	b = protowire.AppendTag(b, 5, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(dstY))
	return b
}

func puppetReqForgeHandle(aid, eventID int32, equipUniqueID int64, isLeave int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(eventID))
	if equipUniqueID > 0 {
		b = protowire.AppendTag(b, 7, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(equipUniqueID))
	}
	if isLeave > 0 {
		b = protowire.AppendTag(b, 8, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(isLeave))
	}
	return b
}

// monoReqEventHandle encodes outer MonopolyEventHandleReq{activityId=1, eventId=2, index=3 (mapPos), req=4}.
// Verified from remoteMonopolyEx.js: reqEventHandle(view, eventId, reqBytes) ALWAYS puts
// selfPlayerData.currentPosition (mapPos) into outer field 3 (index).
func monoReqEventHandle(aid, eventID, mapPos int32, inner []byte) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(eventID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(int64(mapPos)))
	b = protowire.AppendTag(b, 4, protowire.BytesType)
	b = protowire.AppendBytes(b, inner)
	return b
}

func monoReqEventAction(aid, eventID, mapPos, action int32) []byte {
	// Inner MonopolyEventActionReqMsg{activityId=1, action=2} (1=attack monster, 2=ask help)
	var inner []byte
	inner = protowire.AppendTag(inner, 1, protowire.VarintType)
	inner = protowire.AppendVarint(inner, uint64(aid))
	inner = protowire.AppendTag(inner, 2, protowire.VarintType)
	inner = protowire.AppendVarint(inner, uint64(action))
	return monoReqEventHandle(aid, eventID, mapPos, inner)
}

func monoReqBreakFree(aid, eventID, mapPos, askHelp int32) []byte {
	// Inner MonopolyBreakFreeReq{activityId=1, askHelp=2} (0=self break, 1=ask help)
	var inner []byte
	inner = protowire.AppendTag(inner, 1, protowire.VarintType)
	inner = protowire.AppendVarint(inner, uint64(aid))
	inner = protowire.AppendTag(inner, 2, protowire.VarintType)
	inner = protowire.AppendVarint(inner, uint64(askHelp))
	return monoReqEventHandle(aid, eventID, mapPos, inner)
}

func monoReqDrawEvent(aid, eventID, mapPos, tileIdx int32) []byte {
	// Inner MonopolyDrawReq{activityId=1, index=2}
	// tileIdx = -1 resolves all 12 tiles immediately (auto-draw); 0..11 flips a specific tile.
	var inner []byte
	inner = protowire.AppendTag(inner, 1, protowire.VarintType)
	inner = protowire.AppendVarint(inner, uint64(aid))
	inner = protowire.AppendTag(inner, 2, protowire.VarintType)
	inner = protowire.AppendVarint(inner, uint64(int64(tileIdx)))
	return monoReqEventHandle(aid, eventID, mapPos, inner)
}

func decodeMonoDrawResp(b []byte) (reward string, tileType int32) {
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
			reward = s
			b = b[m:]
		} else if num == 2 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			tileType = int32(v)
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return reward, tileType
}

// ---- 321 Puppet Warfare: Equip, Slot Optimization, Resolve & 3-Turn Forge --

// isAppearanceEquip returns true if an equipment is one of the 4 appearance-changing pieces.
func (p *Player) puppetIsAppearanceEquip(eq PuppetEquipInfo) bool {
	st := p.mpEnsure()
	st.mu.Lock()
	meta, ok := st.puppetEquipMeta[eq.EquipID]
	st.mu.Unlock()
	if ok {
		return meta.Chara > 0
	}
	// Fallback before 21003 config arrives: parts 1..4 are the 4 main appearance slots.
	return eq.Part >= 1 && eq.Part <= 4
}

func puppetEquipEffectivePower(eq PuppetEquipInfo) *big.Int {
	bp := parseBigPower(eq.BasePower)
	if bp.Sign() > 0 {
		return bp
	}
	return parseBigPower(eq.Power)
}

func puppetIsEquipped(eq PuppetEquipInfo) bool {
	return eq.XLine > 0 || eq.YLine > 0
}

// selectBestForgeEquip picks the best equipment for the 3-turn forge tile:
// Priority 1: 4 appearance-changing equipments (chara > 0)
// Priority 2: equipment quality (higher first)
// Priority 3: equipment level (higher first, or lower first if mode == "appearance_low_level")
func (p *Player) selectBestForgeEquip(equips []PuppetEquipInfo, mode string) (PuppetEquipInfo, bool) {
	var equipped []PuppetEquipInfo
	for _, eq := range equips {
		if puppetIsEquipped(eq) {
			equipped = append(equipped, eq)
		}
	}
	pool := equipped
	if len(pool) == 0 {
		pool = equips
	}
	if len(pool) == 0 {
		return PuppetEquipInfo{}, false
	}
	sort.SliceStable(pool, func(i, j int) bool {
		ai := p.puppetIsAppearanceEquip(pool[i])
		aj := p.puppetIsAppearanceEquip(pool[j])
		if ai != aj {
			return ai // 4 appearance-changing equips ALWAYS first
		}
		if pool[i].Quality != pool[j].Quality {
			return pool[i].Quality > pool[j].Quality
		}
		if mode == "appearance_low_level" {
			if pool[i].EquipLevel != pool[j].EquipLevel {
				return pool[i].EquipLevel < pool[j].EquipLevel
			}
		} else {
			if pool[i].EquipLevel != pool[j].EquipLevel {
				return pool[i].EquipLevel > pool[j].EquipLevel
			}
		}
		return puppetEquipEffectivePower(pool[i]).Cmp(puppetEquipEffectivePower(pool[j])) > 0
	})
	return pool[0], true
}

// PuppetWearStrongerOnly wears stronger bag equips (232114) WITHOUT running
// pairwise 232116 slot-swap probes (safe & fast for mid-roll bag cleanup, avoids ret=30 rate-limit).
func (p *Player) PuppetWearStrongerOnly() (worn int, equips []PuppetEquipInfo, curPower *big.Int) {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return 0, nil, big.NewInt(0)
	}
	_ = p.PuppetSync()
	st := p.mpEnsure()
	st.mu.Lock()
	equips = append([]PuppetEquipInfo(nil), st.puppetEquips...)
	curPower = parseBigPower(st.puppetSnap.Power)
	st.mu.Unlock()

	var bag, equipped []PuppetEquipInfo
	for _, eq := range equips {
		if puppetIsEquipped(eq) {
			equipped = append(equipped, eq)
		} else {
			bag = append(bag, eq)
		}
	}
	sort.Slice(bag, func(i, j int) bool {
		return puppetEquipEffectivePower(bag[i]).Cmp(puppetEquipEffectivePower(bag[j])) > 0
	})
	for _, bEq := range bag {
		bPow := puppetEquipEffectivePower(bEq)
		weakIdx := -1
		for i, eEq := range equipped {
			if bEq.Part > 0 && eEq.Part > 0 && bEq.Part != eEq.Part {
				continue
			}
			if weakIdx < 0 || puppetEquipEffectivePower(eEq).Cmp(puppetEquipEffectivePower(equipped[weakIdx])) < 0 {
				weakIdx = i
			}
		}
		if weakIdx < 0 && len(equipped) < 9 {
			occ := map[[2]int32]bool{}
			for _, eEq := range equipped {
				occ[[2]int32{eEq.XLine, eEq.YLine}] = true
			}
			var fx, fy int32
			for y := int32(1); y <= 3 && fx == 0; y++ {
				for x := int32(1); x <= 3; x++ {
					if !occ[[2]int32{x, y}] {
						fx, fy = x, y
						break
					}
				}
			}
			if fx > 0 && fy > 0 {
				raw, err := p.phase2RoundTrip(PUPPET_WEAR_EQUIP_CMD, SERVER_PUPPET_WEAR,
					puppetReqWearEquip(aid, bEq.ID, fx, fy, 0), 4*time.Second)
				if err == nil {
					ret, newEqs, newPowStr := decodePuppetEquipList(raw, 2)
					if ret == 0 {
						worn++
						if len(newEqs) > 0 {
							equips = newEqs
						}
						if newPowStr != "" {
							curPower = parseBigPower(newPowStr)
						}
						equipped = equipped[:0]
						for _, eq := range equips {
							if puppetIsEquipped(eq) {
								equipped = append(equipped, eq)
							}
						}
					}
				}
				time.Sleep(250 * time.Millisecond)
			}
			continue
		}
		if weakIdx >= 0 && bPow.Cmp(puppetEquipEffectivePower(equipped[weakIdx])) > 0 {
			target := equipped[weakIdx]
			raw, err := p.phase2RoundTrip(PUPPET_WEAR_EQUIP_CMD, SERVER_PUPPET_WEAR,
				puppetReqWearEquip(aid, bEq.ID, target.XLine, target.YLine, target.ID), 4*time.Second)
			if err == nil {
				ret, newEqs, newPowStr := decodePuppetEquipList(raw, 2)
				if ret == 0 {
					worn++
					if len(newEqs) > 0 {
						equips = newEqs
					}
					if newPowStr != "" {
						curPower = parseBigPower(newPowStr)
					}
					equipped = equipped[:0]
					for _, eq := range equips {
						if puppetIsEquipped(eq) {
							equipped = append(equipped, eq)
						}
					}
				}
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	st.mu.Lock()
	st.puppetEquips = equips
	if curPower.Sign() > 0 {
		st.puppetSnap.Power = curPower.String()
	}
	st.mu.Unlock()
	return worn, equips, curPower
}

// PuppetWearAndOptimize wears stronger bag equips (232114) and then runs
// gentle pairwise slot-swapping (232116) against the server's real power calculation
// to maximize combat power without triggering ret=30 rate limits.
func (p *Player) PuppetWearAndOptimize() string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	worn, equips, curPower := p.PuppetWearStrongerOnly()
	var equipped []PuppetEquipInfo
	for _, eq := range equips {
		if puppetIsEquipped(eq) {
			equipped = append(equipped, eq)
		}
	}

	// Step 2: Gentle pairwise slot-swapping (maxProbes=8, 350ms spacing) to avoid ret=30 rate limit.
	swapsKept := 0
	if len(equipped) >= 2 {
		probes := 0
		maxProbes := 8
		for i := 0; i < len(equipped) && probes < maxProbes; i++ {
			for j := i + 1; j < len(equipped) && probes < maxProbes; j++ {
				a, bSlot := equipped[i], equipped[j]
				if a.XLine == bSlot.XLine && a.YLine == bSlot.YLine {
					continue
				}
				probes++
				raw, err := p.phase2RoundTrip(PUPPET_EQUIP_CHANGE_CMD, SERVER_PUPPET_CHANGE,
					puppetReqEquipChange(aid, a.XLine, a.YLine, bSlot.XLine, bSlot.YLine), 3*time.Second)
				if err != nil {
					continue
				}
				ret, newEqs, newPowStr := decodePuppetEquipList(raw, 2)
				if ret == 30 {
					time.Sleep(1500 * time.Millisecond)
					break
				}
				if ret != 0 {
					continue
				}
				newPow := parseBigPower(newPowStr)
				if newPow.Cmp(curPower) > 0 {
					curPower = newPow
					swapsKept++
					if len(newEqs) > 0 {
						equips = newEqs
						equipped = equipped[:0]
						for _, eq := range equips {
							if puppetIsEquipped(eq) {
								equipped = append(equipped, eq)
							}
						}
					}
				} else {
					time.Sleep(350 * time.Millisecond)
					_, _ = p.phase2RoundTrip(PUPPET_EQUIP_CHANGE_CMD, SERVER_PUPPET_CHANGE,
						puppetReqEquipChange(aid, bSlot.XLine, bSlot.YLine, a.XLine, a.YLine), 3*time.Second)
				}
				time.Sleep(350 * time.Millisecond)
			}
		}
	}

	st := p.mpEnsure()
	st.mu.Lock()
	st.puppetEquips = equips
	if curPower.Sign() > 0 {
		st.puppetSnap.Power = curPower.String()
	}
	st.mu.Unlock()
	return fmt.Sprintf("Đã mặc %d đồ mạnh hơn, tối ưu %d vị trí ô (LC: %s)", worn, swapsKept, curPower.String())
}

// PuppetResolveAndClaimBox resolves surplus unequipped gear (232115) and
// claims the resolve milestone reward box (232123).
func (p *Player) PuppetResolveAndClaimBox() string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	_ = p.PuppetSync()
	st := p.mpEnsure()
	st.mu.Lock()
	equips := append([]PuppetEquipInfo(nil), st.puppetEquips...)
	st.mu.Unlock()

	var toResolve []int64
	for _, eq := range equips {
		if !puppetIsEquipped(eq) && eq.ID > 0 {
			toResolve = append(toResolve, eq.ID)
		}
	}
	resolved := 0
	if len(toResolve) > 0 {
		for try := 0; try < 3; try++ {
			raw, err := p.phase2RoundTrip(PUPPET_RESOLVE_EQUIP_CMD, SERVER_PUPPET_RESOLVE,
				puppetReqResolve(aid, toResolve), 4*time.Second)
			if err != nil {
				break
			}
			ret, _ := tylooExtractFieldBytes(raw, 1)
			if ret == 30 {
				time.Sleep(1500 * time.Millisecond)
				continue
			}
			if ret == 0 {
				resolved = len(toResolve)
			}
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	// Try opening resolve reward box (232123) up to 3 times if multiple boxes are ready.
	boxes := 0
	for i := 0; i < 3; i++ {
		raw, err := p.phase2RoundTrip(PUPPET_OPEN_BOX_CMD, SERVER_PUPPET_OPEN_BOX, tylooReqActID(aid), 3*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret == 30 {
			time.Sleep(1500 * time.Millisecond)
			continue
		}
		if ret != 0 {
			break
		}
		boxes++
		time.Sleep(250 * time.Millisecond)
	}
	_ = p.PuppetSync()
	return fmt.Sprintf("Đã tách %d trang bị thừa, nhận %d rương quà tách", resolved, boxes)
}

// PuppetForge3Turns executes up to 3 forge attempts on the Forge tile (232113),
// prioritizing: 4 appearance equips -> highest quality -> highest/lowest level.
func (p *Player) PuppetForge3Turns(mode string) string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	_ = p.PuppetSync()
	st := p.mpEnsure()
	st.mu.Lock()
	equips := append([]PuppetEquipInfo(nil), st.puppetEquips...)
	eventID := st.puppetSnap.ActiveEventID
	fixTimes := st.puppetSnap.FixTimes
	limit := st.puppetForgeLimit
	st.mu.Unlock()
	if limit <= 0 {
		limit = 3
	}
	if eventID == 0 {
		return "Hiện không đứng ở ô rèn đồ"
	}
	target, found := p.selectBestForgeEquip(equips, mode)
	if !found {
		return "Chưa có trang bị để rèn"
	}
	rem := limit - fixTimes
	if rem <= 0 {
		rem = limit
	}
	forged := 0
	for i := int32(0); i < rem; i++ {
		raw, err := p.phase2RoundTrip(PUPPET_EVENT_CMD, SERVER_PUPPET_EVENT,
			puppetReqForgeHandle(aid, eventID, target.ID, 0), 4*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		forged++
		time.Sleep(200 * time.Millisecond)
	}
	// Leave forge event cleanly once done.
	p.write(pack.Pack(PUPPET_EVENT_CMD, puppetReqForgeHandle(aid, eventID, 0, 1), p.UID))
	return fmt.Sprintf("Đã rèn %d/%d lượt cho trang bị #%d (Phẩm %d · Lv.%d · Ngoại hình=%v)",
		forged, limit, target.ID, target.Quality, target.EquipLevel, p.puppetIsAppearanceEquip(target))
}

// ---- 131 Monopoly: 12-Tile Match-3 Event (MonopolyBlessingMsg) -------------

func decodeMonoBlessingMsg(b []byte) (tiles []MonoBlessingTile, reward string) {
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
			var t MonoBlessingTile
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
						t.Index = int32(v)
					} else if sn == 2 {
						t.Type = int32(v)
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
			tiles = append(tiles, t)
		} else if num == 3 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				break
			}
			reward = s
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return tiles, reward
}

// MonopolyPlayMatch3 resolves the 12-tile "Tiên Thú Ban Phước" event
// (MonopolyBlessingMsg — pick 3 matching tiles out of 12) via 213123
// (MonopolyEventHandleReq{activityId, eventId, index=mapPos, req=MonopolyDrawReq{activityId, index}}),
// trying instant auto-draw (index=-1) first and falling back to 0..11 manual tile flips,
// plus handles active Monster (MonopolyEventActionReqMsg), Trap (MonopolyBreakFreeReq),
// and Dark Grid (MonopolyDarkGridMoveReq via 213123) events so rolling never stalls.
func (p *Player) MonopolyPlayMatch3() string {
	aid, ok := p.activeIDForType(monoActivityType)
	if !ok {
		return "Tứ Thánh Bảo Vực (131) chưa mở"
	}
	_ = p.MonopolySync()
	st := p.mpEnsure()
	st.mu.Lock()
	snap := st.monoSnap
	mapPos := snap.Position
	drawEvID := int32(0)
	if st.monoEventIDByType != nil {
		drawEvID = st.monoEventIDByType[monoEvDraw]
	}
	if drawEvID == 0 {
		drawEvID = st.monoBlessingEventID
	}
	if drawEvID == 0 {
		drawEvID = snap.ActiveEventID
	}
	if drawEvID == 0 && st.monoMapEvents != nil {
		drawEvID = st.monoMapEvents[mapPos]
	}
	trapEvID := int32(0)
	if st.monoEventIDByType != nil {
		trapEvID = st.monoEventIDByType[monoEvTrap]
	}
	if trapEvID == 0 {
		trapEvID = drawEvID
	}
	speEvID := int32(0)
	if st.monoMapEvents != nil {
		speEvID = st.monoMapEvents[mapPos]
	}
	if speEvID == 0 && st.monoEventIDByType != nil {
		speEvID = st.monoEventIDByType[monoEvSpePath]
	}
	opened := map[int32]bool{}
	typeCount := map[int32]int{}
	for _, t := range snap.Match3Tiles {
		opened[t.Index] = true
		if t.Type > 0 {
			typeCount[t.Type]++
		}
	}
	hasDarkGrid := snap.HasDarkGrid
	hasMonster := snap.HasMonster
	monsterEvID := snap.MonsterEventID
	trapped := snap.Trapped
	st.mu.Unlock()

	var notes []string
	if hasDarkGrid {
		usedRemote := p.monoDoDarkGridMove(aid, speEvID, mapPos, snap)
		if usedRemote > 0 {
			notes = append(notes, fmt.Sprintf("dùng Như Ý Bàn (%d bước) nhặt Mảnh Đỏ trong Linh Trận", usedRemote))
		} else {
			notes = append(notes, "đi qua Thượng Cổ Linh Trận (213123)")
		}
	}
	if hasMonster {
		mev := monsterEvID
		if mev == 0 {
			mev = drawEvID
		}
		// Action 1: attack monster; if still alive, action 2: ask union for help.
		_, _ = p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE, monoReqEventAction(aid, mev, mapPos, 1), 4*time.Second)
		_, _ = p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE, monoReqEventAction(aid, mev, mapPos, 2), 3*time.Second)
		notes = append(notes, "đánh/cầu cứu Quái (213123)")
	}
	if trapped {
		_, _ = p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE, monoReqBreakFree(aid, trapEvID, mapPos, 1), 3*time.Second)
		notes = append(notes, "gửi cầu cứu Bẫy (213123)")
	}
	if !snap.HasMatch3 {
		if len(notes) > 0 {
			return "Đã xử lý sự kiện bàn cờ: " + strings.Join(notes, ", ")
		}
		return "Hiện không có sự kiện Tiên Thú Ban Phước (3/12 ô) đang mở"
	}

	// Step 1: Try official auto-draw shortcut (MonopolyDrawReq.index = -1, resolves in 1 request).
	if raw, err := p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE,
		monoReqDrawEvent(aid, drawEvID, mapPos, -1), 4*time.Second); err == nil {
		if ret, inner := tylooExtractFieldBytes(raw, 3); ret == 0 {
			if rwd, _ := decodeMonoDrawResp(inner); rwd != "" {
				_ = p.MonopolySync()
				return fmt.Sprintf("Tiên Thú Ban Phước: mở nhanh (index=-1) nhận quà (%s)!", rwd)
			}
		}
	}

	// Step 2: Manual fallback — flip unrevealed tiles 0..11 (0-based per RemoteMonopolyDrawView)
	// until server returns reward (3 matching tiles of type 1, 2, or 3).
	flips := 0
	var gotReward string
	var matchedType int32
	for idx := int32(0); idx < 12; idx++ {
		if opened[idx] {
			continue
		}
		raw, err := p.phase2RoundTrip(MONO_EVENT_HANDLE_CMD, SERVER_MONO_EVENT_HANDLE,
			monoReqDrawEvent(aid, drawEvID, mapPos, idx), 4*time.Second)
		if err != nil {
			break
		}
		ret, inner := tylooExtractFieldBytes(raw, 3)
		if ret != 0 {
			break
		}
		flips++
		rwd, tileType := decodeMonoDrawResp(inner)
		if rwd != "" {
			gotReward = rwd
		}
		if tileType > 0 {
			typeCount[tileType]++
			if typeCount[tileType] >= 3 {
				matchedType = tileType
			}
		}
		if gotReward != "" || matchedType > 0 {
			break
		}
		time.Sleep(180 * time.Millisecond)
	}
	_ = p.MonopolySync()
	if gotReward != "" {
		return fmt.Sprintf("Tiên Thú Ban Phước: lật %d ô trúng 3 ô cùng loại (type %d) — nhận quà (%s)!", flips, matchedType, gotReward)
	}
	if matchedType > 0 {
		return fmt.Sprintf("Tiên Thú Ban Phước: lật %d ô đủ 3 ô loại %d!", flips, matchedType)
	}
	return fmt.Sprintf("Tiên Thú Ban Phước: đã lật %d ô trong bảng 12 ô", flips)
}
