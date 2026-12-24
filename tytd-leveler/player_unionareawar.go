package tytd_go

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"

	"google.golang.org/protobuf/encoding/protowire"
)

// 60 Công Thành Chiến Bang (UNION_AREA_WAR) — verified from h5_extracted/protobuf_decoded/UnionAreaWar.proto
// & h5_extracted/beautified/script.js + MALL_TYPE_UNION_AREA_WAR_GIFT = 40.
const (
	UAW_DEFENDERS_CMD     = "000324b4" // 206004 -> 1774 (UnionAreaWarDefendersReqMsg{activityId, unionId})
	UAW_AREA_LIST_CMD     = "000324b6" // 206006 -> 1776 (UnionAreWarListReqMsg{activityId, groupId, rankId})
	UAW_PLAYER_INFO_CMD   = "000324b8" // 206008 -> 1778 (UnionAreaWarPlayerInfoReqMsg{activityId})
	UAW_ATTACK_CMD        = "000324b9" // 206009 -> 1779 (UnionAreaWarAttackReqMsg{activityId, defendUnionId, defendId})
	UAW_TREASURE_INFO_CMD = "000324bd" // 206013 -> 177d (UnionAreaWarTreasuryReqMsg{activityId})
	UAW_TREASURE_DRAW_CMD = "000324be" // 206014 -> 177e (UnionAreaWarTreasuryDrawReqMsg{activityId, idx})
	UAW_SUMMON_DRAGON_CMD = "000324bf" // 206015 -> 177f (UnionAreaWarSummonDragonReqMsg{activityId, targetUnionId?})

	SERVER_UAW_DEFENDERS     = "1774"
	SERVER_UAW_AREA_LIST     = "1776"
	SERVER_UAW_PLAYER_INFO   = "1778"
	SERVER_UAW_ATTACK        = "1779"
	SERVER_UAW_TREASURE_INFO = "177d"
	SERVER_UAW_TREASURE_DRAW = "177e"
	SERVER_UAW_SUMMON_DRAGON = "177f"

	mallTypeUnionAreaWar = int32(40) // MALL_TYPE_UNION_AREA_WAR_GIFT
)

type UAWEnemyUnion struct {
	UnionID int64
	Name    string
	Level   int32
	CurHP   string
	MaxHP   string
}

type UnionAreaWarSnapshot struct {
	Synced       bool
	ActivityID   int32
	SelfRank     int32
	Group        int32
	RankID       int32
	UnionID      int64
	DragonTarget int64
	CanWorship   bool
	Energy       int32
	AttackCount  int32
	Score        string
	Enemies      []UAWEnemyUnion
	LastSyncStr  string
}

type unionAreaWarState struct {
	mu   sync.Mutex
	snap UnionAreaWarSnapshot
}

func (p *Player) uawEnsure() *unionAreaWarState {
	p.UawMu.Lock()
	defer p.UawMu.Unlock()
	if p.Uaw == nil {
		p.Uaw = &unionAreaWarState{}
	}
	return p.Uaw
}

func (p *Player) UnionAreaWarSnapshotOf() UnionAreaWarSnapshot {
	st := p.uawEnsure()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.snap
}

func uawReqActUnion(aid int32, uid int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(uid))
	return b
}

func uawReqAreaList(aid, groupID, rankID int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	if groupID > 0 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(groupID))
	}
	if rankID > 0 {
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(rankID))
	}
	return b
}

func uawReqDevelop(aid, donateID, count int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(donateID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(count))
	return b
}

func uawReqAttack(aid int32, defendUnionID, defendPlayerID int64) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(defendUnionID))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(defendPlayerID))
	return b
}

func uawReqTreasureDraw(aid, idx int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(aid))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(idx))
	return b
}

func (p *Player) UAWSync() string {
	aid, ok := p.activeIDForType(uawActivityType)
	if !ok || aid <= 0 {
		return "Công Thành Chiến Bang (60) hiện chưa mở"
	}
	snap := UnionAreaWarSnapshot{Synced: true, ActivityID: aid, LastSyncStr: time.Now().Format("15:04:05")}
	if raw, err := p.phase2RoundTrip(UAW_BASE_INFO_CMD, SERVER_UAW_BASE_INFO, tylooReqActID(aid), 4*time.Second); err == nil {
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
				b = b[m:]
				switch num {
				case 3:
					snap.SelfRank = int32(v)
				case 5:
					snap.Group = int32(v)
				case 6:
					snap.RankID = int32(v)
				case 9:
					snap.CanWorship = v != 0
				case 12:
					snap.UnionID = int64(v)
				case 15:
					snap.DragonTarget = int64(v)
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
	if raw, err := p.phase2RoundTrip(UAW_PLAYER_INFO_CMD, SERVER_UAW_PLAYER_INFO, tylooReqActID(aid), 3*time.Second); err == nil {
		_, pi := tylooExtractFieldBytes(raw, 2)
		for len(pi) > 0 {
			sn, st, snn := protowire.ConsumeTag(pi)
			if snn < 0 {
				break
			}
			pi = pi[snn:]
			if st == protowire.VarintType {
				v, k := protowire.ConsumeVarint(pi)
				if k < 0 {
					break
				}
				pi = pi[k:]
				if sn == 1 {
					snap.Energy = int32(v)
				} else if sn == 4 {
					snap.AttackCount = int32(v)
				}
			} else if sn == 3 && st == protowire.BytesType {
				s, k := protowire.ConsumeString(pi)
				if k < 0 {
					break
				}
				pi = pi[k:]
				snap.Score = s
			} else {
				k := protowire.ConsumeFieldValue(sn, st, pi)
				if k < 0 {
					break
				}
				pi = pi[k:]
			}
		}
	}
	if raw, err := p.phase2RoundTrip(UAW_AREA_LIST_CMD, SERVER_UAW_AREA_LIST, uawReqAreaList(aid, snap.Group, snap.RankID), 4*time.Second); err == nil {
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
				var eu UAWEnemyUnion
				for len(sub) > 0 {
					sn, st, snn := protowire.ConsumeTag(sub)
					if snn < 0 {
						break
					}
					sub = sub[snn:]
					switch {
					case sn == 1 && st == protowire.BytesType: // UnionBaseData { f1=unionId, f2=name }
						bd, k := protowire.ConsumeBytes(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						for len(bd) > 0 {
							bn, bt, bnn := protowire.ConsumeTag(bd)
							if bnn < 0 {
								break
							}
							bd = bd[bnn:]
							if bn == 1 && bt == protowire.VarintType {
								v, bm := protowire.ConsumeVarint(bd)
								if bm < 0 {
									break
								}
								bd = bd[bm:]
								eu.UnionID = int64(v)
							} else if bn == 2 && bt == protowire.BytesType {
								s, bm := protowire.ConsumeString(bd)
								if bm < 0 {
									break
								}
								bd = bd[bm:]
								eu.Name = s
							} else {
								bm := protowire.ConsumeFieldValue(bn, bt, bd)
								if bm < 0 {
									break
								}
								bd = bd[bm:]
							}
						}
					case sn == 2 && st == protowire.VarintType:
						v, k := protowire.ConsumeVarint(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						eu.Level = int32(v)
					case sn == 3 && st == protowire.BytesType:
						s, k := protowire.ConsumeString(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						eu.MaxHP = s
					case sn == 4 && st == protowire.BytesType:
						s, k := protowire.ConsumeString(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						eu.CurHP = s
					default:
						k := protowire.ConsumeFieldValue(sn, st, sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
					}
				}
				if eu.UnionID > 0 && eu.UnionID != snap.UnionID {
					snap.Enemies = append(snap.Enemies, eu)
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
	st := p.uawEnsure()
	st.mu.Lock()
	st.snap = snap
	st.mu.Unlock()
	return fmt.Sprintf("Hạng #%d · Thể lực %d · Đã đánh %d · Điểm %s · %d bang địch",
		snap.SelfRank, snap.Energy, snap.AttackCount, snap.Score, len(snap.Enemies))
}

func (p *Player) UAWDailyWelfare() string {
	aid, ok := p.activeIDForType(uawActivityType)
	if !ok || aid <= 0 {
		return "Công Thành Chiến Bang (60) hiện chưa mở"
	}
	_, _ = p.phase2RoundTrip(UAW_WORSHIP_CMD, SERVER_UAW_WORSHIP, tylooReqActID(aid), 3*time.Second)
	_, _ = p.phase2RoundTrip(UAW_BET_REWARD_CMD, SERVER_UAW_BET_REWARD, tylooReqActID(aid), 3*time.Second)
	shopB, condC := p.phase2RunGeneric21003(uawActivityType, aid)
	freeB, jadeB, _ := p.BuyBackendMallFreeAndJade(mallTypeUnionAreaWar, 0)
	msg := fmt.Sprintf("Tế lễ + Nhận cược + shop21005 %d/mốc %d + Mall#40 Free %d/Ngọc %d", shopB, condC, freeB, jadeB)
	p.phase2SetStatus(uawActivityType, msg)
	return msg
}

func (p *Player) UAWDevelop(donateID, count int32) string {
	aid, ok := p.activeIDForType(uawActivityType)
	if !ok || aid <= 0 {
		return "Công Thành Chiến Bang hiện chưa mở"
	}
	if donateID <= 0 {
		donateID = 1
	}
	if count <= 0 {
		count = 1
	}
	raw, err := p.phase2RoundTrip(UAW_DEVELOP_CMD, SERVER_UAW_DEVELOP, uawReqDevelop(aid, donateID, count), 3*time.Second)
	if err != nil {
		return "Đóng góp xây thành: timeout"
	}
	ret, _ := tylooExtractFieldBytes(raw, 1)
	if ret != 0 {
		return fmt.Sprintf("Đóng góp không thành công (mã %d — đã hết lượt hoặc thiếu vật phẩm)", ret)
	}
	if donateID == 2 {
		return fmt.Sprintf("Đã đóng góp Đạo Cụ xây thành ×%d", count)
	}
	return fmt.Sprintf("Đã đóng góp Linh Thạch xây thành ×%d", count)
}

// UAWDevelopStoneAll donates all remaining Linh Thạch turns (id=1) for this round.
func (p *Player) UAWDevelopStoneAll() string {
	aid, ok := p.activeIDForType(uawActivityType)
	if !ok || aid <= 0 {
		return "Công Thành Chiến Bang hiện chưa mở"
	}
	done := 0
	for i := 0; i < 20; i++ {
		raw, err := p.phase2RoundTrip(UAW_DEVELOP_CMD, SERVER_UAW_DEVELOP, uawReqDevelop(aid, 1, 1), 3*time.Second)
		if err != nil {
			break
		}
		if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
			break
		}
		done++
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Sprintf("Đã đóng góp Linh Thạch xây thành %d lượt (hết giới hạn vòng)", done)
}

// UAWSummonDragon manually summons Thần Long using Vảy Rồng (206015):
// targetUnionID > 0 = Phi Long Tại Thiên (targeted); 0 = Sấm Vang Chớp Giật (random).
func (p *Player) UAWSummonDragon(targetUnionID int64) string {
	aid, ok := p.activeIDForType(uawActivityType)
	if !ok || aid <= 0 {
		return "Công Thành Chiến Bang hiện chưa mở"
	}
	var req []byte
	req = pwVarintField(req, 1, uint64(aid))
	if targetUnionID > 0 {
		req = pwVarintField(req, 2, uint64(targetUnionID))
	}
	raw, err := p.phase2RoundTrip(UAW_SUMMON_DRAGON_CMD, SERVER_UAW_SUMMON_DRAGON, req, 4*time.Second)
	if err != nil {
		return "Triệu hồi Thần Long: timeout"
	}
	if ret, _ := tylooExtractFieldBytes(raw, 1); ret != 0 {
		return fmt.Sprintf("Triệu hồi Thần Long thất bại (mã %d — thiếu Vảy Rồng hoặc đang nghỉ chiến)", ret)
	}
	_ = p.UAWSync()
	if targetUnionID > 0 {
		return fmt.Sprintf("🐉 Đã triệu hồi Phi Long Tại Thiên đánh Bang #%d!", targetUnionID)
	}
	return "🐉 Đã triệu hồi Sấm Vang Chớp Giật (ngẫu nhiên)!"
}

func (p *Player) UAWTreasureDraw(maxDraws int) string {
	aid, ok := p.activeIDForType(uawActivityType)
	if !ok || aid <= 0 {
		return "Công Thành Chiến Bang (60) hiện chưa mở"
	}
	if maxDraws <= 0 || maxDraws > 25 {
		maxDraws = 5
	}
	opened := map[int32]bool{}
	if raw, err := p.phase2RoundTrip(UAW_TREASURE_INFO_CMD, SERVER_UAW_TREASURE_INFO, tylooReqActID(aid), 3*time.Second); err == nil {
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
					sn, st, snn := protowire.ConsumeTag(sub)
					if snn < 0 {
						break
					}
					sub = sub[snn:]
					if sn == 1 && st == protowire.VarintType {
						v, k := protowire.ConsumeVarint(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						opened[int32(v)] = true
					} else {
						k := protowire.ConsumeFieldValue(sn, st, sub)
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
	done := 0
	for idx := int32(1); idx <= 25 && done < maxDraws; idx++ {
		if opened[idx] {
			continue
		}
		raw, err := p.phase2RoundTrip(UAW_TREASURE_DRAW_CMD, SERVER_UAW_TREASURE_DRAW, uawReqTreasureDraw(aid, idx), 3*time.Second)
		if err != nil {
			break
		}
		ret, _ := tylooExtractFieldBytes(raw, 1)
		if ret != 0 {
			break
		}
		done++
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Sprintf("Đã mở %d ô Kho Báu Công Thành (206014)", done)
}

func (p *Player) UAWAttackEnemy(targetUnionID int64, times int) string {
	aid, ok := p.activeIDForType(uawActivityType)
	if !ok || aid <= 0 {
		return "Công Thành Chiến Bang hiện chưa mở"
	}
	_ = p.UAWSync()
	snap := p.UnionAreaWarSnapshotOf()
	if times <= 0 {
		// 0 = xả hết Thể Lực hiện có (miễn phí, không tiêu vật phẩm)
		times = int(snap.Energy)
		if times <= 0 {
			return "Hết Thể Lực công thành (0 lực)"
		}
	}
	if times > 30 {
		times = 30
	}
	if targetUnionID <= 0 {
		if snap.DragonTarget > 0 {
			targetUnionID = snap.DragonTarget
		} else if len(snap.Enemies) > 0 {
			// Pick enemy with lowest CurHP (non-zero)
			best := snap.Enemies[0]
			for _, e := range snap.Enemies[1:] {
				if e.CurHP != "" && e.CurHP != "0" && (best.CurHP == "" || best.CurHP == "0" || swCmpFightValue(e.CurHP, best.CurHP) < 0) {
					best = e
				}
			}
			targetUnionID = best.UnionID
		}
	}
	if targetUnionID <= 0 {
		return "Chưa có danh sách bang địch (hãy bấm 🔄 Đồng bộ trước)"
	}
	// Fetch defenders (206004) and pick weakest defender with leftHp > 0
	var defenders []int64
	if raw, err := p.phase2RoundTrip(UAW_DEFENDERS_CMD, SERVER_UAW_DEFENDERS, uawReqActUnion(aid, targetUnionID), 4*time.Second); err == nil {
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
				var leftHp string
				for len(sub) > 0 {
					sn, st, snn := protowire.ConsumeTag(sub)
					if snn < 0 {
						break
					}
					sub = sub[snn:]
					if sn == 1 && st == protowire.BytesType { // UnionAreaWarShowMsg { f1=playerId }
						info, k := protowire.ConsumeBytes(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						for len(info) > 0 {
							in, it, inn := protowire.ConsumeTag(info)
							if inn < 0 {
								break
							}
							info = info[inn:]
							if in == 1 && it == protowire.VarintType {
								v, im := protowire.ConsumeVarint(info)
								if im < 0 {
									break
								}
								info = info[im:]
								pid = int64(v)
							} else {
								im := protowire.ConsumeFieldValue(in, it, info)
								if im < 0 {
									break
								}
								info = info[im:]
							}
						}
					} else if sn == 4 && st == protowire.BytesType {
						s, k := protowire.ConsumeString(sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
						leftHp = s
					} else {
						k := protowire.ConsumeFieldValue(sn, st, sub)
						if k < 0 {
							break
						}
						sub = sub[k:]
					}
				}
				if pid > 0 && leftHp != "0" {
					defenders = append(defenders, pid)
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
	if len(defenders) == 0 {
		return fmt.Sprintf("Bang địch #%d không còn thủ thành sống", targetUnionID)
	}
	done, lastRet := 0, int32(0)
	for i := 0; i < times; i++ {
		defID := defenders[i%len(defenders)]
		raw, err := p.phase2RoundTrip(UAW_ATTACK_CMD, SERVER_UAW_ATTACK, uawReqAttack(aid, targetUnionID, defID), 4*time.Second)
		if err != nil {
			break
		}
		r, _ := tylooExtractFieldBytes(raw, 1)
		lastRet = int32(r)
		if r != 0 {
			break
		}
		done++
		time.Sleep(400 * time.Millisecond)
	}
	return fmt.Sprintf("Công thành bang #%d: đánh %d lượt (lastRet=%d)", targetUnionID, done, lastRet)
}

// ---- Web Page & Multi-Account Actions (/ev/congthanh) ----------------------

type uawAccRow struct {
	M      model.User
	Online bool
	Snap   UnionAreaWarSnapshot
	Status string
}

func (t *TeleBot) webUnionAreaWarPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webUnionAreaWarAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/congthanh", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, uawActivityType, 0)
	var rows []uawAccRow
	var enemies []UAWEnemyUnion
	var firstOnline *Player
	onN, auN := 0, 0
	for _, m := range accs {
		row := uawAccRow{M: m}
		if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					row.Online = true
					onN++
					if firstOnline == nil {
						firstOnline = p
					}
					row.Snap = p.UnionAreaWarSnapshotOf()
					row.Status = p.Phase2StatusLine(uawActivityType)
					if len(enemies) == 0 && len(row.Snap.Enemies) > 0 {
						enemies = row.Snap.Enemies
					}
				}
			}
		}
		if m.AutoUnionAreaWar {
			auN++
		}
		rows = append(rows, row)
	}
	if len(enemies) == 0 && firstOnline != nil && open {
		_ = firstOnline.UAWSync()
		enemies = firstOnline.UnionAreaWarSnapshotOf().Enemies
	}
	t.webRender(w, r, "ev_unionareawar", chatID, u, webCSRFOf(r), map[string]any{
		"Open": open, "Window": win, "Rows": rows, "Enemies": enemies,
		"OnlineN": onN, "AutoN": auN, "TotalN": len(rows),
	})
}

func (t *TeleBot) webUnionAreaWarAction(r *http.Request, chatID int64, leaderID string) string {
	act := r.FormValue("action")
	if act == "toggle_all_on" || act == "toggle_all_off" {
		on := act == "toggle_all_on"
		if db := t.ydb.GetDB(); db != nil {
			for _, m := range t.allManagedAccounts(leaderID) {
				m.AutoUnionAreaWar = on
				_ = model.UpdateUser(db, &m)
				if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
					if v, ok := t.session.Load(id); ok {
						if p, ok := v.(*Player); ok && p.Running {
							p.AutoUnionAreaWar = on
						}
					}
				}
			}
		}
		if on {
			return "Đã bật Auto Công Thành Chiến Bang (60) cho toàn bộ tài khoản"
		}
		return "Đã tắt Auto Công Thành Chiến Bang (60) cho toàn bộ tài khoản"
	}
	if act == "toggle_one" {
		accID := strings.TrimSpace(r.FormValue("acc_id"))
		on := r.FormValue("on") == "1"
		if db := t.ydb.GetDB(); db != nil {
			for _, m := range t.allManagedAccounts(leaderID) {
				if m.ID == accID {
					m.AutoUnionAreaWar = on
					_ = model.UpdateUser(db, &m)
					if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
						if v, ok := t.session.Load(id); ok {
							if p, ok := v.(*Player); ok && p.Running {
								p.AutoUnionAreaWar = on
							}
						}
					}
					return "Đã cập nhật Auto Công Thành Chiến Bang cho " + m.Username
				}
			}
		}
		return "!!không tìm thấy tài khoản"
	}
	targetUID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_union_id")), 10, 64)
	donateID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("donate_id")))
	cnt, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))

	runOnPlayer := func(p *Player, a string) string {
		switch a {
		case "sync":
			return p.UAWSync()
		case "missions":
			return p.DoEventDailyMissions(uawActivityType)
		case "welfare":
			return p.UAWDailyWelfare()
		case "develop", "develop_stone":
			if donateID == 2 {
				if cnt <= 0 {
					cnt = 1
				}
				return p.UAWDevelop(2, int32(cnt))
			}
			return p.UAWDevelopStoneAll()
		case "develop_prop":
			if cnt <= 0 {
				cnt = 1
			}
			return p.UAWDevelop(2, int32(cnt))
		case "attack":
			return p.UAWAttackEnemy(targetUID, cnt)
		case "summon_dragon":
			return p.UAWSummonDragon(targetUID)
		case "treasure":
			return p.UAWTreasureDraw(cnt)
		}
		return ""
	}

	if strings.HasSuffix(act, "_all") {
		base := strings.TrimSuffix(act, "_all")
		sent := 0
		for _, m := range t.allManagedAccounts(leaderID) {
			if id, err := strconv.ParseInt(m.ID, 10, 64); err == nil {
				if v, ok := t.session.Load(id); ok {
					if p, ok := v.(*Player); ok && p.Running {
						sent++
						pl := p
						go func() {
							if res := runOnPlayer(pl, base); res != "" {
								t.pushNotify(chatID, fmt.Sprintf("%s (Công Thành 60): %s", pl.Username, res))
							}
						}()
					}
				}
			}
		}
		return fmt.Sprintf("Đã gửi lệnh [%s] cho %d tài khoản online", base, sent)
	}

	accID := strings.TrimSpace(r.FormValue("acc_id"))
	id, err := strconv.ParseInt(accID, 10, 64)
	if err != nil {
		return "!!thiếu mã tài khoản"
	}
	v, ok := t.session.Load(id)
	p, ok := v.(*Player)
	if !ok || !p.Running {
		return "!!tài khoản chưa ONLINE"
	}
	base := strings.TrimSuffix(act, "_one")
	go func() {
		if res := runOnPlayer(p, base); res != "" {
			t.pushNotify(chatID, fmt.Sprintf("%s (Công Thành 60): %s", p.Username, res))
		}
	}()
	return fmt.Sprintf("Đã gửi lệnh [%s] cho %s", base, p.Username)
}
