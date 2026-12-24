package tytd_go

import (
	"fmt"
	"log"
	"strings"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

// Attribute / Chop equipment protocol (from h5_extracted/protobuf_decoded/Attribute.proto):
//   - 20201 -> 00c9 S_ATTRIBUTE_DATA_SYNC_MSG      (PlayerAttributeDataMsg: f3 = fightValue)
//   - 20202 -> 00ca S_ATTRIBUTE_EQUIPMENT_DEAL_MSG (ReqDealEquipmentMsg / RspDealEquipmentMsg)
//       DealEquipmentEnum: 0 = Equip, 1 = Resolve (huỷ), 2 = EquipAndResolveOld (mặc mới + huỷ cũ)
//   - 20203 -> 00cb S_ATTRIBUTE_DREAM_MSG          (RspDreamMsg: f2 = repeated DropReward, f3 = PlayerAttributeDataMsg)
//   - 20207 -> 00cf S_DREAM_DATA_SYNC              (DreamDataMsg: f2 = repeated UnDealEquipmentDataMsg)
//   - 20209 -> 00d1 S_ATTRIBUTE_GET_UNDEAL_EQUIPMENT_MSG (GetUnDealEquipmentMsgResp: f2 = repeated UnDealEquipmentDataMsg)
const (
	SERVER_ATTR_DATA_SYNC  = "00c9"
	SERVER_EQUIP_DEAL_RESP = "00ca"

	dealEquipWear          int32 = 0 // DealEquipmentEnum_Equip
	dealEquipResolve       int32 = 1 // DealEquipmentEnum_Resolve
	dealEquipAndResolveOld int32 = 2 // DealEquipmentEnum_EquipAndResolveOld
)

type chopEquipDrop struct {
	ID         int64
	EquipID    int32
	Quality    int32
	Level      int32
	FightValue string // server-computed new Yêu Lực if this item is equipped
}

func (p *Player) setFightValue(fv string) {
	fv = strings.TrimSpace(fv)
	if fv == "" || fv == "0" {
		return
	}
	p.dreamMu.Lock()
	p.fightValue = fv
	p.dreamMu.Unlock()
}

func (p *Player) getFightValue() string {
	p.dreamMu.Lock()
	defer p.dreamMu.Unlock()
	return p.fightValue
}

// extractPlayerAttrFightValue reads field 3 (fightValue string) from PlayerAttributeDataMsg.
func extractPlayerAttrFightValue(raw []byte) string {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 3 && typ == protowire.BytesType {
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return ""
			}
			return strings.TrimSpace(s)
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return ""
}

// handleAttrDataSync consumes 00c9 (S_ATTRIBUTE_DATA_SYNC_MSG) pushed at login and on stat updates.
func (p *Player) handleAttrDataSync(data []byte) {
	if fv := extractPlayerAttrFightValue(data); fv != "" {
		p.setFightValue(fv)
	}
}

// handleEquipDealResp consumes 00ca (RspDealEquipmentMsg) to refresh the authoritative fightValue.
func (p *Player) handleEquipDealResp(data []byte) {
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 3 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			if fv := extractPlayerAttrFightValue(sub); fv != "" {
				p.setFightValue(fv)
			}
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
}

// parseUnDealEquipMsg parses one UnDealEquipmentDataMsg:
//   f1 = EquipmentDataMsg { f1=id(int64), f2=equipId(int32), f3=quality(int32), f4=level(int32) }
//   f3 = fightValue (string) — new character Yêu Lực if equipped
func parseUnDealEquipMsg(raw []byte) (chopEquipDrop, bool) {
	var d chopEquipDrop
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
				return d, d.ID > 0
			}
			b = b[m:]
			for len(sub) > 0 {
				sn, st, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if st == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					switch sn {
					case 1:
						d.ID = int64(v)
					case 2:
						d.EquipID = int32(v)
					case 3:
						d.Quality = int32(v)
					case 4:
						d.Level = int32(v)
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, st, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
		case num == 3 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return d, d.ID > 0
			}
			b = b[m:]
			d.FightValue = strings.TrimSpace(s)
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return d, d.ID > 0
			}
			b = b[m:]
		}
	}
	return d, d.ID > 0
}

// parseDreamRespDrops extracts current fightValue (f3) and every dropped equipment (f2 -> DropReward.f2)
// from RspDreamMsg (00cb).
func parseDreamRespDrops(raw []byte) (curFV string, drops []chopEquipDrop) {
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
				return
			}
			b = b[m:]
			// DropReward: f2 = UnDealEquipmentDataMsg
			for len(sub) > 0 {
				sn, st, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 2 && st == protowire.BytesType {
					eqBytes, k := protowire.ConsumeBytes(sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
					if d, ok := parseUnDealEquipMsg(eqBytes); ok {
						drops = append(drops, d)
					}
				} else {
					k := protowire.ConsumeFieldValue(sn, st, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
		case num == 3 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if fv := extractPlayerAttrFightValue(sub); fv != "" {
				curFV = fv
			}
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

// parseUnDealListDrops extracts repeated UnDealEquipmentDataMsg (f2) from
// DreamDataMsg (00cf) or GetUnDealEquipmentMsgResp (00d1).
func parseUnDealListDrops(raw []byte) []chopEquipDrop {
	var drops []chopEquipDrop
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
			if d, ok := parseUnDealEquipMsg(sub); ok {
				drops = append(drops, d)
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return drops
}

// encodeDealEquipmentReq encodes ReqDealEquipmentMsg { type=f1, idList=f2 (int64) }.
func encodeDealEquipmentReq(dealType int32, ids []int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(dealType))
	for _, id := range ids {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(id))
	}
	return b
}

func (p *Player) dealEquipmentRaw(dealType int32, ids []int64) {
	if !p.pdResolve.Load() || p.pdPaused.Load() || p.pdHeld.Load() {
		p.pdHold("Giữ trang bị chưa xử lý")
		return
	}
	if len(ids) == 0 {
		return
	}
	p.write(pack.Pack(S_HUY_DO_CHAT_CAY, encodeDealEquipmentReq(dealType, ids), p.UID))
}

// equipSlotKey groups items of the same equipment slot (e.g. 101..199 -> slot 1, 201..299 -> slot 2).
// If EquipID == 0 (synthetic test payloads), slot 0 picks the single highest-power upgrade in the batch.
func equipSlotKey(equipID int32) int32 {
	if equipID <= 0 {
		return 0
	}
	if equipID >= 1000 {
		return equipID / 1000
	}
	return equipID / 100
}

// dealChopDrops equips any dropped gear that strictly increases Yêu Lực (fightValue)
// via DealEquipmentEnum_EquipAndResolveOld (type=2), and resolves all other drops (type=1).
// Returns the pending IDs slice for stall recovery.
func (p *Player) dealChopDrops(drops []chopEquipDrop) []int32 {
	if len(drops) == 0 {
		return nil
	}
	if !p.pdCanProcess(drops) {
		return nil
	}
	allIDs := make([]int32, 0, len(drops))
	for _, d := range drops {
		allIDs = append(allIDs, int32(d.ID))
	}
	if !p.AutoEquipPower {
		ids64 := make([]int64, len(drops))
		for i, d := range drops {
			ids64[i] = d.ID
		}
		p.dealEquipmentRaw(dealEquipResolve, ids64)
		return allIDs
	}

	curFV := p.getFightValue()
	// Pick at most ONE best upgrade per equipment slot in this chop batch.
	bestBySlot := map[int32]chopEquipDrop{}
	var slotOrder []int32
	for _, d := range drops {
		if d.FightValue == "" || d.FightValue == "0" {
			continue
		}
		// Only equip if server-computed new fightValue strictly exceeds current fightValue.
		// If curFV is not yet known (empty), do NOT blindly equip; wait until curFV is synced.
		if curFV == "" || swCmpFightValue(d.FightValue, curFV) <= 0 {
			continue
		}
		slot := equipSlotKey(d.EquipID)
		prev, exists := bestBySlot[slot]
		if !exists {
			bestBySlot[slot] = d
			slotOrder = append(slotOrder, slot)
		} else if swCmpFightValue(d.FightValue, prev.FightValue) > 0 ||
			(swCmpFightValue(d.FightValue, prev.FightValue) == 0 && (d.Quality > prev.Quality || d.Level > prev.Level)) {
			bestBySlot[slot] = d
		}
	}

	equippedIDs := map[int64]bool{}
	for _, slot := range slotOrder {
		best := bestBySlot[slot]
		// Re-check against updated curFV in case multiple slots upgraded in sequence.
		if curFV != "" && swCmpFightValue(best.FightValue, curFV) <= 0 {
			continue
		}
		oldFV := curFV
		p.dealEquipmentRaw(dealEquipAndResolveOld, []int64{best.ID})
		equippedIDs[best.ID] = true
		curFV = best.FightValue
		p.setFightValue(best.FightValue)
		p.dreamMu.Lock()
		p.equipUpgraded++
		p.dreamMu.Unlock()
		log.Printf("[%s] [ChopEquip] mặc đồ #%d (equipId=%d, Q=%d, Lv=%d) tăng Yêu Lực: %s -> %s",
			p.Username, best.ID, best.EquipID, best.Quality, best.Level, oldFV, best.FightValue)
		p.sendNotify(fmt.Sprintf("⬆️ Mặc đồ mới tăng Yêu Lực: %s → %s (Lv.%d)", oldFV, best.FightValue, best.Level))
	}

	var resolveIDs []int64
	for _, d := range drops {
		if !equippedIDs[d.ID] {
			resolveIDs = append(resolveIDs, d.ID)
		}
	}
	if len(resolveIDs) > 0 {
		p.dealEquipmentRaw(dealEquipResolve, resolveIDs)
	}
	return allIDs
}
