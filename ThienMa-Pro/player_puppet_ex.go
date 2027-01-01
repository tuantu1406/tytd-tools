package tytd_go

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// 321 Ngự Khôi Tranh Phong (PUPPET_WARFARE) — extended protocol verified from
// h5_extracted/protobuf_decoded/PuppetWarfare.proto.
const (
	PUPPET_CHALLENGE_LIST_CMD = "00038ab6" // 232118 -> 7d76 (PuppetChallengeListReq)
	PUPPET_CHALLENGE_CMD      = "00038ab7" // 232119 -> 7d77 (PuppetChallengeReq{activityId, unionId})
	PUPPET_SEND_WELFARE_CMD   = "00038ac3" // 232131 -> 7d83 (PuppetSendWelfareReq{activityId, itemId, num})
	PUPPET_BLESSING_LIST_CMD  = "00038ac7" // 232135 -> 7d87 (PuppetBlessingListReq)
	PUPPET_RECV_BLESSING_CMD  = "00038ac6" // 232134 -> 7d86 (PuppetReceiveBlessingReq{activityId, recordId})

	SERVER_PUPPET_CHALLENGE_LIST = "7d76"
	SERVER_PUPPET_CHALLENGE      = "7d77"
	SERVER_PUPPET_SEND_WELFARE   = "7d83"
	SERVER_PUPPET_BLESSING_LIST  = "7d87"
	SERVER_PUPPET_RECV_BLESSING  = "7d86"

	mallTypePuppet = int32(127) // MALL_TYPE_PUPPET_WARFARE
)

type puppetExState struct {
	mu              sync.Mutex
	challengeUnions []SkyTradeChallengeUnion
	freeChalls      int32
}

var puppetExStore sync.Map // *Player -> *puppetExState

func (p *Player) puppetEx() *puppetExState {
	if v, ok := puppetExStore.Load(p); ok {
		return v.(*puppetExState)
	}
	c := &puppetExState{}
	actual, _ := puppetExStore.LoadOrStore(p, c)
	return actual.(*puppetExState)
}

func (p *Player) PuppetChallengeUnionsOf() []SkyTradeChallengeUnion {
	c := p.puppetEx()
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]SkyTradeChallengeUnion(nil), c.challengeUnions...)
}

// decodePuppetChallengeList parses PuppetChallengeListResp:
// field 1 = ret, field 2 = repeated PuppetUnionChallengeMsg, field 3 = repeated int64 advanced,
// field 4 = optional int32 battleNum (actual remaining free challenges).
func decodePuppetChallengeList(raw []byte) ([]SkyTradeChallengeUnion, int32) {
	unions, _ := decodeSkyTradeChallengeList(raw)
	var battleNum int32
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 4 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			battleNum = int32(v)
			b = b[m:]
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return unions, battleNum
}

// PuppetSyncChallengeList fetches 232118 (PuppetChallengeListReq) for the union challenge dropdown.
func (p *Player) PuppetSyncChallengeList() []SkyTradeChallengeUnion {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok || aid <= 0 {
		return nil
	}
	raw, err := p.phase2RoundTrip(PUPPET_CHALLENGE_LIST_CMD, SERVER_PUPPET_CHALLENGE_LIST, tylooReqActID(aid), 4*time.Second)
	if err != nil {
		return nil
	}
	unions, free := decodePuppetChallengeList(raw)
	c := p.puppetEx()
	c.mu.Lock()
	c.challengeUnions = unions
	c.freeChalls = free
	c.mu.Unlock()
	return unions
}

// PuppetChallengeDrain spends ONLY currently available free union-challenge attempts (232119)
// against targetUnionID (or auto-picks highest-priority alive union when 0) —
// STRICTLY NEVER sends PUPPET_USE_FIGHT_CMD (232127).
func (p *Player) PuppetChallengeDrain(targetUnionID int64) string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok || aid <= 0 {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	unions := p.PuppetSyncChallengeList()
	c := p.puppetEx()
	c.mu.Lock()
	free := c.freeChalls
	c.mu.Unlock()
	if free <= 0 {
		return "Hết lượt khiêu chiến miễn phí (0 lượt — dùng nút 🎫 nếu muốn nạp lệnh)"
	}
	targetName := ""
	if targetUnionID <= 0 {
		for _, u := range unions {
			if !u.HasDefeated {
				targetUnionID = u.UnionID
				targetName = u.UnionName
				break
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
		return "Chưa có danh sách bang địch để khiêu chiến"
	}
	lbl := fmt.Sprintf("#%d", targetUnionID)
	if targetName != "" {
		lbl = fmt.Sprintf("%s (#%d)", targetName, targetUnionID)
	}
	hits := 0
	for i := int32(0); i < free && i < 20; i++ {
		raw, err := p.phase2RoundTrip(PUPPET_CHALLENGE_CMD, SERVER_PUPPET_CHALLENGE,
			monoReqActUnion(aid, targetUnionID), 4*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		hits++
		time.Sleep(1100 * time.Millisecond)
	}
	_ = p.PuppetSyncChallengeList()
	return fmt.Sprintf("Đã khiêu chiến %d lượt miễn phí vào bang %s (KHÔNG tiêu lệnh)", hits, lbl)
}

// PuppetDrainStamina spends ONLY currently available stamina (strength > 0),
// automatically handling 3-turn Forge (prioritizing 4 appearance equips -> quality -> level),
// wearing stronger equips, optimizing grid slots, and resolving surplus + opening boxes —
// STRICTLY NEVER sending PUPPET_USE_ITEM_CMD (232104) or PUPPET_USE_FIGHT_CMD (232127).
func (p *Player) PuppetDrainStamina(forgeMode string) string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok || aid <= 0 {
		return "Ngự Khôi Tranh Phong (321) chưa mở"
	}
	syncPuppet := func() (PuppetSnapshot, bool) {
		for tries := 0; tries < 4; tries++ {
			res := p.PuppetSync()
			if !strings.Contains(res, "timeout") && !strings.Contains(res, "lỗi ret=") {
				return p.PuppetSnapshotOf(), true
			}
			time.Sleep(time.Duration(600+tries*500) * time.Millisecond)
		}
		return p.PuppetSnapshotOf(), false
	}
	s0, syncOK := syncPuppet()
	if !syncOK {
		return fmt.Sprintf("Đồng bộ Ngự Khôi thất bại (tạm bỏ qua lượt này · Khôi Lỗi Lv.%d)", s0.PuppetLevel)
	}
	// Pre-roll cleanup: wear stronger equips (no swap storm!), resolve surplus & open reward boxes BEFORE rolling
	if s0.BagCount > 0 || s0.ResolveNum > 0 {
		_, _, _ = p.PuppetWearStrongerOnly()
		_ = p.PuppetResolveAndClaimBox()
		_, _ = syncPuppet()
	}
	rolls, forges, monsters := 0, 0, 0
	var lastRollRet int32
	var evTrace string
	triedForgeKey := [2]int32{-1, -1}
	retry32104 := 0
	retry30 := 0
	for step := 0; step < 150; step++ {
		snap := p.PuppetSnapshotOf()
		if snap.BagCount >= 7 || snap.ResolveNum >= 10 {
			_, _, _ = p.PuppetWearStrongerOnly()
			_ = p.PuppetResolveAndClaimBox()
			snap, _ = syncPuppet()
		}
		if snap.Trapped {
			// Bẫy (ev=1011): chờ ngắn ~3s xem đồng đội Bang có cứu miễn phí ngay không;
			// nếu vẫn bị kẹt và còn >= 2 lực -> tự phá bẫy (askHelp=0, tốn 1 lực) để xả sạch toàn bộ thể lực về 0!
			for w := 0; w < 2 && snap.Trapped; w++ {
				time.Sleep(1600 * time.Millisecond)
				snap, _ = syncPuppet()
			}
			if snap.Trapped && snap.Strength >= 2 && snap.ActiveEventID > 0 {
				var breq []byte
				breq = pwVarintField(breq, 1, uint64(aid))
				breq = pwVarintField(breq, 2, uint64(snap.ActiveEventID))
				breq = pwVarintField(breq, 4, 0) // askHelp = 0 (tự phá bẫy theo RemotePuppetWarfareEventTrapView)
				for try := 0; try < 3; try++ {
					rawB, errB := p.phase2RoundTrip(PUPPET_EVENT_CMD, SERVER_PUPPET_EVENT, breq, 4*time.Second)
					if errB == nil {
						if rB, _ := tylooExtractFieldBytes(rawB, 1); rB == 30 {
							time.Sleep(1500 * time.Millisecond)
							continue
						}
					}
					break
				}
				time.Sleep(300 * time.Millisecond)
				snap, _ = syncPuppet()
			}
			if snap.Trapped {
				lastRollRet = -32105
				break
			}
		} else if snap.HasUnDealMonster && snap.ActiveEventID > 0 {
			// Yển Giới Yêu Tà (ô quái sự kiện) — xác nhận 100% từ RemotePuppetWarfareEventMonsterView:
			//   action=3: Đánh quái (lượt đầu isUnAttack MIỄN PHÍ 0 lực! Giết được thì xong + rơi đồ)
			//   action=1: Đánh dấu / Gọi Bang hỗ trợ (chỉ mở sau khi đã đánh action=3; nếu đang có quái cũ thì server trả markMonsterData -> gọi action=4 thay thế)
			//   action=4: Thay thế quái đang gọi hỗ trợ
			//   action=2: Rời đi (fallback)
			var traces []string
			sendEv := func(tag string, action uint64) int32 {
				var mreq []byte
				mreq = pwVarintField(mreq, 1, uint64(aid))
				mreq = pwVarintField(mreq, 2, uint64(snap.ActiveEventID))
				if snap.Position > 0 {
					mreq = pwVarintField(mreq, 3, uint64(snap.Position))
				}
				mreq = pwVarintField(mreq, 5, action)
				rE := int32(-99)
				for try := 0; try < 5; try++ {
					rawE, errE := p.phase2RoundTrip(PUPPET_EVENT_CMD, SERVER_PUPPET_EVENT, mreq, 4*time.Second)
					if errE == nil {
						rE, _ = tylooExtractFieldBytes(rawE, 1)
					}
					if rE == 30 {
						time.Sleep(time.Duration(2000+try*1500) * time.Millisecond)
						continue
					}
					break
				}
				traces = append(traces, fmt.Sprintf("%s:%d", tag, rE))
				time.Sleep(450 * time.Millisecond)
				snap, _ = syncPuppet()
				return rE
			}
			// 1) Đánh lượt đầu miễn phí (action=3) — giải tỏa lỗi 32154
			sendEv("atk3", 3)
			// 2) Nếu quái còn sống -> Gọi Bang hỗ trợ (action=1)
			if snap.HasUnDealMonster {
				r1 := sendEv("mark1", 1)
				// Nếu đã có quái đang gọi hỗ trợ trước đó (ret==0 nhưng quái vẫn còn) -> thay thế (action=4)
				if snap.HasUnDealMonster && r1 == 0 {
					sendEv("rep4", 4)
				}
			}
			// 3) Fallback rời đi (action=2) nếu vẫn chưa thoát ô quái
			if snap.HasUnDealMonster {
				sendEv("lv2", 2)
			}
			monsters++
			if snap.HasUnDealMonster {
				lastRollRet = -32104
				evTrace = strings.Join(traces, ",")
				break
			}
		} else if snap.ActiveEventID > 0 {
			fk := [2]int32{snap.Position, snap.ActiveEventID}
			if fk != triedForgeKey {
				triedForgeKey = fk
				_ = p.PuppetForge3Turns(forgeMode)
				forges++
				time.Sleep(180 * time.Millisecond)
				snap, _ = syncPuppet()
				// Nếu không phải ô rèn mà là ô mở rương / lật thẻ / đập chum (EventBox / EventDraw / EventOpenCan / EventCombo):
				// client gốc gửi {activityId, eventId} không kèm trường phụ.
				if snap.ActiveEventID > 0 && !snap.HasUnDealMonster && !snap.Trapped {
					var oreq []byte
					oreq = pwVarintField(oreq, 1, uint64(aid))
					oreq = pwVarintField(oreq, 2, uint64(snap.ActiveEventID))
					for try := 0; try < 4; try++ {
						rawO, errO := p.phase2RoundTrip(PUPPET_EVENT_CMD, SERVER_PUPPET_EVENT, oreq, 4*time.Second)
						if errO == nil {
							if rO, _ := tylooExtractFieldBytes(rawO, 1); rO == 30 {
								time.Sleep(time.Duration(2000+try*1500) * time.Millisecond)
								continue
							}
						}
						break
					}
					time.Sleep(300 * time.Millisecond)
					snap, _ = syncPuppet()
				}
			}
		}
		if snap.Strength <= 0 {
			break
		}
		// Official client packet (RemotePuppetWarfareMgr.reqRollDice):
		// PuppetRollDiceReq{activityId=1, operateType=1 (normal stamina roll), diceNum=0}
		var rollReq []byte
		rollReq = pwVarintField(rollReq, 1, uint64(aid))
		rollReq = pwVarintField(rollReq, 2, 1)
		rollReq = pwVarintField(rollReq, 3, 0)
		raw, err := p.phase2RoundTrip(PUPPET_ROLL_DICE_CMD, SERVER_PUPPET_ROLL_DICE, rollReq, 4*time.Second)
		if err != nil {
			lastRollRet = -1
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			lastRollRet = ret
			// 30 = Tần suất yêu cầu quá dày -> nghỉ giãn tăng dần rồi tung tiếp!
			if ret == 30 && retry30 < 6 {
				retry30++
				time.Sleep(time.Duration(2000+retry30*1000) * time.Millisecond)
				continue
			}
			// 32120 = Túi đồ đầy, 32161 = Rương tách đồ đầy -> dọn túi nhanh (không swap lưới) + mở rương ngay!
			if ret == 32120 || ret == 32161 {
				_, _, _ = p.PuppetWearStrongerOnly()
				_ = p.PuppetResolveAndClaimBox()
				_, _ = syncPuppet()
				continue
			}
			// 32104 = Hiện còn sự kiện chưa xử lý -> đồng bộ lại để vòng sau xử lý sự kiện vừa xuất hiện!
			if ret == 32104 && retry32104 < 3 {
				retry32104++
				triedForgeKey = [2]int32{-1, -1}
				_, _ = syncPuppet()
				continue
			}
			break
		}
		retry32104 = 0
		retry30 = 0
		rolls++
		time.Sleep(650 * time.Millisecond)
		_, _ = syncPuppet()
	}
	// Post-roll: wear stronger equips (incl. empty 3x3 slots), optimize grid slots, resolve surplus & claim boxes.
	_ = p.PuppetWearAndOptimize()
	_ = p.PuppetResolveAndClaimBox()
	snap := p.PuppetSnapshotOf()
	retNote := ""
	if lastRollRet != 0 && snap.Strength > 0 {
		if evTrace != "" {
			retNote = fmt.Sprintf(" [dừng:ret=%d,pos=%d,ev=%d,bag=%d,tr=%s]", lastRollRet, snap.Position, snap.ActiveEventID, snap.BagCount, evTrace)
		} else {
			retNote = fmt.Sprintf(" [dừng:ret=%d,trapped=%v,ev=%d,bag=%d]", lastRollRet, snap.Trapped, snap.ActiveEventID, snap.BagCount)
		}
	}
	return fmt.Sprintf("Đã xả %d Tinh Bàn, rèn %d lần, gọi hỗ trợ %d quái, tối ưu đồ & tách quà (KHÔNG tiêu item) · Còn %d lực · Khôi Lỗi Lv.%d%s",
		rolls, forges, monsters, snap.Strength, snap.PuppetLevel, retNote)
}

// puppetReqSendWelfare builds PuppetSendWelfareReq{activityId=1, itemId=2, num=3}.
func puppetReqSendWelfare(aid, itemID, num int32) []byte {
	var b []byte
	b = pwVarintField(b, 1, uint64(aid))
	b = pwVarintField(b, 2, uint64(itemID))
	b = pwVarintField(b, 3, uint64(num))
	return b
}

// PuppetDailyWelfare runs full Welfare Parity for Ngự Khôi Tranh Phong in exact order:
// 1) Tế lễ + Phúc Duyên + Hỗ trợ bang
// 2) Quét Thành tựu/Mốc + Mua gói Free/QC/Tiên Ngọc (21005 + Mall #127)
// 3) Gửi hết 3 loại Khóa Linh Lung (105324/105325/105326) vào Phúc lợi Bang
// 4) Nhận toàn bộ Khóa Linh Lung (232130, id=0 forced) -> Nhận hết Tinh Bàn Thiên Diễn (232129)
func (p *Player) PuppetDailyWelfare() string {
	aid, ok := p.activeIDForType(puppetActivityType)
	if !ok || aid <= 0 {
		return "Ngự Khôi Tranh Phong chưa mở"
	}
	// 1. Worship (232109) + Blessings (232135 -> 232134) + Union Assist/Rescue
	_, _ = p.phase2RoundTrip(PUPPET_WORSHIP_CMD, SERVER_PUPPET_WORSHIP, tylooReqActID(aid), 3*time.Second)
	blessN := 0
	if raw, err := p.phase2RoundTrip(PUPPET_BLESSING_LIST_CMD, SERVER_PUPPET_BLESSING_LIST, tylooReqActID(aid), 3*time.Second); err == nil {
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
						if sn == 1 {
							recID = int64(v)
						} else if sn == 3 {
							status = int32(v)
						}
					} else {
						k := protowire.ConsumeFieldValue(sn, st, sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
					}
				}
				if recID > 0 && status == 0 {
					if rRaw, err := p.phase2RoundTrip(PUPPET_RECV_BLESSING_CMD, SERVER_PUPPET_RECV_BLESSING, tylooReqRecordID(aid, recID), 3*time.Second); err == nil {
						if rRet, _ := tylooExtractFieldBytes(rRaw, 1); rRet == 0 {
							blessN++
						}
					}
					time.Sleep(100 * time.Millisecond)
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
	_ = p.PuppetAssistAndRescue()

	// 2. Achievements/Milestones + Free/AD/Jade packs (BEFORE sending/claiming Linh Lung Khóa!)
	shopB, condC := p.phase2RunGeneric21003(puppetActivityType, aid)
	fb, jb, _ := p.BuyBackendMallFreeAndJade(mallTypePuppet, 0)
	shopB += fb + jb

	// 3. Send all owned Linh Lung Khóa (105324 Thập Xảo, 105325 Bách Xảo, 105326 Thiên Xảo)
	sentLocks := 0
	for _, lockID := range []int32{105324, 105325, 105326} {
		for tries := 0; tries < 20; tries++ {
			raw, err := p.phase2RoundTrip(PUPPET_SEND_WELFARE_CMD, SERVER_PUPPET_SEND_WELFARE,
				puppetReqSendWelfare(aid, lockID, 1), 3*time.Second)
			if err != nil {
				break
			}
			if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
				break
			}
			sentLocks++
			time.Sleep(300 * time.Millisecond)
		}
	}

	// 4. Claim all Union Khóa Linh Lung (id=0 forced per rule.md!) -> Claim all level-up Tinh Bàn (232129)
	_, _ = p.phase2RoundTrip(PUPPET_GET_WELFARE_CMD, SERVER_PUPPET_GET_WELFARE, tylooReqGetWelfareAll(aid), 3*time.Second)
	sparN := 0
	for i := 0; i < 8; i++ {
		raw, err := p.phase2RoundTrip(PUPPET_WELFARE_RWD_CMD, SERVER_PUPPET_WELFARE_RWD, tylooReqActID(aid), 3*time.Second)
		if err != nil {
			break
		}
		ret, rwdBytes := tylooExtractFieldBytes(raw, 2)
		if ret != 0 || len(rwdBytes) == 0 {
			break
		}
		sparN++
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Sprintf("Tế lễ + %d Phúc Duyên + Hỗ trợ bang + %d mốc/thành tựu + %d gói Free/Ngọc + gửi %d Khóa Linh Lung + nhận %d mốc Tinh Bàn",
		blessN, condC, shopB, sentLocks, sparN)
}
