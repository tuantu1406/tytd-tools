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
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

// Vạn Minh Tranh Phong (PeakDuel — SystemName-381, opcodes 238101..238125)
// + Vạn Minh Đạo Đài (TopFeastTime — SystemName-387, opcodes 238701..238713).
const (
	PEAKDUEL_ENTER_CMD          = "0003a215" // 238101 -> 94d5
	PEAKDUEL_BATTLE_INFO_CMD    = "0003a21a" // 238106 -> 94da
	PEAKDUEL_CONTRIBUTION_CMD   = "0003a21e" // 238110 -> 94de
	PEAKDUEL_LIKE_CMD           = "0003a21f" // 238111 -> 94df
	PEAKDUEL_CLAIM_RECHARGE_CMD = "0003a221" // 238113 -> 94e1
	PEAKDUEL_GUESS_INFO_CMD     = "0003a222" // 238114 -> 94e2
	PEAKDUEL_RECEIVE_COIN_CMD   = "0003a223" // 238115 -> 94e3
	PEAKDUEL_GUESS_CMD          = "0003a224" // 238116 -> 94e4
	PEAKDUEL_CELEBRATION_CMD    = "0003a228" // 238120 -> 94e8
	PEAKDUEL_WORSHIP_CMD        = "0003a229" // 238121 -> 94e9

	TOPFEAST_ENTER_CMD = "0003a46d" // 238701 -> 972d
	TOPFEAST_CLAIM_CMD = "0003a470" // 238704 -> 9730

	SERVER_PEAKDUEL_ENTER          = "94d5"
	SERVER_PEAKDUEL_BATTLE_INFO    = "94da"
	SERVER_PEAKDUEL_CONTRIBUTION   = "94de"
	SERVER_PEAKDUEL_LIKE           = "94df"
	SERVER_PEAKDUEL_CLAIM_RECHARGE = "94e1"
	SERVER_PEAKDUEL_GUESS_INFO     = "94e2"
	SERVER_PEAKDUEL_RECEIVE_COIN   = "94e3"
	SERVER_PEAKDUEL_GUESS          = "94e4"
	SERVER_PEAKDUEL_CELEBRATION    = "94e8"
	SERVER_PEAKDUEL_WORSHIP        = "94e9"
	SERVER_TOPFEAST_ENTER          = "972d"
	SERVER_TOPFEAST_CLAIM          = "9730"
)

type PeakDuelGuessOption struct {
	BattleID  int64
	UnionID   int64
	UnionName string
	Power     string
	Heat      int64
	Odds      int32
	MyBet     int32
}

type PeakDuelSnapshot struct {
	Synced         bool
	Joined         bool
	GroupType      int32 // 1=Thăng Cấp, 2=Đỉnh Cao, 3=Tiềm Long
	GroupName      string
	GroupID        int64
	BattleID       int64
	WeekIndex      int32
	MatchIndex     int32
	MyUnionName    string
	MyUnionScore   int64
	MyUnionRank    int32
	OppUnionName   string
	OppUnionScore  int64
	WeekScore      int64
	TotalScore     int64
	SeasonCoin     int64
	GuessCoin      int32
	CanReceiveCoin bool
	CanWorship     bool
	Worshiped      bool
	LikedIDs       map[int64]bool
	MemberIDs      []int64
	GuessOptions   []PeakDuelGuessOption
	UpdatedAt      time.Time
}

var peakDuelStore sync.Map // *Player -> *PeakDuelSnapshot

func (p *Player) PeakDuelSnapshotOf() PeakDuelSnapshot {
	if v, ok := peakDuelStore.Load(p); ok {
		if s, ok := v.(*PeakDuelSnapshot); ok && s != nil {
			cp := *s
			return cp
		}
	}
	return PeakDuelSnapshot{}
}

func peakDuelGroupLabel(gt int32) string {
	switch gt {
	case 1:
		return "GĐ Thăng Cấp"
	case 2:
		return "Nhóm Đỉnh Cao"
	case 3:
		return "Nhóm Tiềm Long"
	default:
		return "Chưa vào giải"
	}
}

func pdParseUnionBrief(raw []byte) (uid int64, name, power string, rank int32, rankScore int64) {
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
			uid = int64(v)
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return
			}
			name = s
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return
			}
			power = s
			b = b[m:]
		case num == 6 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			rank = int32(v)
			b = b[m:]
		case num == 7 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			rankScore = int64(v)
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

func pdParsePlayerMsg(raw []byte) (weekScore, totalScore, seasonCoin int64) {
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
			case 1:
				weekScore = int64(v)
			case 2:
				totalScore = int64(v)
			case 3:
				seasonCoin = int64(v)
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
	return
}

func pdExtractMemberPlayerID(raw []byte) int64 {
	// PeakDuelMemberScoreMsg: field 1 = PlayerHeadAndNameMsg (field 1 = playerId)
	b := raw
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
			sb := sub
			for len(sb) > 0 {
				snum, styp, sn := protowire.ConsumeTag(sb)
				if sn < 0 {
					break
				}
				sb = sb[sn:]
				if snum == 1 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm >= 0 {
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

func pdParseGuessOption(raw []byte) (PeakDuelGuessOption, bool) {
	var opt PeakDuelGuessOption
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
				return opt, false
			}
			uid, uname, upow, _, _ := pdParseUnionBrief(sub)
			opt.UnionID, opt.UnionName, opt.Power = uid, uname, upow
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return opt, false
			}
			opt.Heat = int64(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return opt, false
			}
			opt.MyBet = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return opt, false
			}
			opt.Odds = int32(v)
			b = b[m:]
		case num == 7 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return opt, false
			}
			opt.BattleID = int64(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return opt, false
			}
			b = b[m:]
		}
	}
	return opt, opt.UnionID > 0
}

// PeakDuelSync fetches 238101 (Enter), 238106 (BattleInfo), 238114 (GuessInfo),
// and 238120 (Celebration) to populate the live snapshot.
func (p *Player) PeakDuelSync() string {
	raw, err := p.dailyRoundTrip(PEAKDUEL_ENTER_CMD, SERVER_PEAKDUEL_ENTER, nil, 5*time.Second)
	if err != nil {
		return "Đồng bộ Vạn Minh lỗi: " + err.Error()
	}
	snap := &PeakDuelSnapshot{
		Synced:    true,
		LikedIDs:  map[int64]bool{},
		UpdatedAt: time.Now(),
	}
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			ret, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			if ret != 0 {
				return fmt.Sprintf("Vạn Minh Tranh Phong chưa mở (mã %d)", ret)
			}
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.Joined = v != 0
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.GroupType = int32(v)
			b = b[m:]
		case num == 4 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.GroupID = int64(v)
			b = b[m:]
		case num == 5 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			_, name, _, rank, _ := pdParseUnionBrief(sub)
			snap.MyUnionName, snap.MyUnionRank = name, rank
			b = b[m:]
		case num == 6 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			_, name, _, _, _ := pdParseUnionBrief(sub)
			snap.OppUnionName = name
			b = b[m:]
		case num == 8 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			snap.WeekScore, snap.TotalScore, snap.SeasonCoin = pdParsePlayerMsg(sub)
			b = b[m:]
		case num == 10 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.BattleID = int64(v)
			b = b[m:]
		case num == 11 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.WeekIndex = int32(v)
			b = b[m:]
		case num == 12 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			snap.MatchIndex = int32(v)
			b = b[m:]
		case num == 16 && typ == protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			// PeakDuelLikeRecordMsg: field 1 = targetId
			sb := sub
			for len(sb) > 0 {
				snum, styp, sn := protowire.ConsumeTag(sb)
				if sn < 0 {
					break
				}
				sb = sb[sn:]
				if snum == 1 && styp == protowire.VarintType {
					v, sm := protowire.ConsumeVarint(sb)
					if sm >= 0 {
						snap.LikedIDs[int64(v)] = true
					}
					break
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
				break
			}
			b = b[m:]
		}
	}
	snap.GroupName = peakDuelGroupLabel(snap.GroupType)

	// 2. Fetch BattleInfo (238106) for match scores & member IDs to Like.
	if snap.BattleID > 0 {
		var req []byte
		req = pwVarintField(req, 1, uint64(snap.BattleID))
		if snap.GroupID > 0 {
			req = pwVarintField(req, 2, uint64(snap.GroupID))
		}
		if braw, berr := p.dailyRoundTrip(PEAKDUEL_BATTLE_INFO_CMD, SERVER_PEAKDUEL_BATTLE_INFO, req, 4*time.Second); berr == nil {
			bb := braw
			seenMem := map[int64]bool{}
			for len(bb) > 0 {
				num, typ, n := protowire.ConsumeTag(bb)
				if n < 0 {
					break
				}
				bb = bb[n:]
				switch {
				case num == 5 && typ == protowire.VarintType:
					v, m := protowire.ConsumeVarint(bb)
					if m >= 0 {
						snap.MyUnionScore = int64(v)
						bb = bb[m:]
					}
				case num == 6 && typ == protowire.VarintType:
					v, m := protowire.ConsumeVarint(bb)
					if m >= 0 {
						snap.OppUnionScore = int64(v)
						bb = bb[m:]
					}
				case num == 7 && typ == protowire.BytesType:
					sub, m := protowire.ConsumeBytes(bb)
					if m >= 0 {
						if pid := pdExtractMemberPlayerID(sub); pid > 0 && pid != int64(p.UID) && !seenMem[pid] {
							seenMem[pid] = true
							snap.MemberIDs = append(snap.MemberIDs, pid)
						}
						bb = bb[m:]
					}
				default:
					m := protowire.ConsumeFieldValue(num, typ, bb)
					if m < 0 {
						break
					}
					bb = bb[m:]
				}
			}
		}
	}

	// 3. Fetch GuessInfo (238114) for Thiên Mệnh Ngọc & guess match list.
	{
		var req []byte
		if snap.GroupID > 0 {
			req = pwVarintField(req, 1, uint64(snap.GroupID))
		}
		if graw, gerr := p.dailyRoundTrip(PEAKDUEL_GUESS_INFO_CMD, SERVER_PEAKDUEL_GUESS_INFO, req, 4*time.Second); gerr == nil {
			gb := graw
			for len(gb) > 0 {
				num, typ, n := protowire.ConsumeTag(gb)
				if n < 0 {
					break
				}
				gb = gb[n:]
				switch {
				case num == 2 && typ == protowire.VarintType:
					v, m := protowire.ConsumeVarint(gb)
					if m >= 0 {
						snap.GuessCoin = int32(v)
						gb = gb[m:]
					}
				case num == 3 && typ == protowire.VarintType:
					v, m := protowire.ConsumeVarint(gb)
					if m >= 0 {
						snap.CanReceiveCoin = v != 0
						gb = gb[m:]
					}
				case num == 4 && typ == protowire.BytesType:
					sub, m := protowire.ConsumeBytes(gb)
					if m >= 0 {
						if opt, ok := pdParseGuessOption(sub); ok {
							snap.GuessOptions = append(snap.GuessOptions, opt)
						}
						gb = gb[m:]
					}
				default:
					m := protowire.ConsumeFieldValue(num, typ, gb)
					if m < 0 {
						break
					}
					gb = gb[m:]
				}
			}
		}
	}

	// 4. Fetch Celebration (238120) for Worship status.
	{
		var req []byte
		if snap.GroupID > 0 {
			req = pwVarintField(req, 1, uint64(snap.GroupID))
		}
		if craw, cerr := p.dailyRoundTrip(PEAKDUEL_CELEBRATION_CMD, SERVER_PEAKDUEL_CELEBRATION, req, 4*time.Second); cerr == nil {
			cb := craw
			for len(cb) > 0 {
				num, typ, n := protowire.ConsumeTag(cb)
				if n < 0 {
					break
				}
				cb = cb[n:]
				switch {
				case num == 3 && typ == protowire.VarintType:
					v, m := protowire.ConsumeVarint(cb)
					if m >= 0 {
						snap.CanWorship = v != 0
						cb = cb[m:]
					}
				case num == 4 && typ == protowire.VarintType:
					v, m := protowire.ConsumeVarint(cb)
					if m >= 0 {
						snap.Worshiped = v != 0
						cb = cb[m:]
					}
				default:
					m := protowire.ConsumeFieldValue(num, typ, cb)
					if m < 0 {
						break
					}
					cb = cb[m:]
				}
			}
		}
	}

	peakDuelStore.Store(p, snap)
	return fmt.Sprintf("Đã đồng bộ Vạn Minh (%s · điểm tuần %d · tổng %d · Xu %d · Ngọc Dự Đoán %d)",
		snap.GroupName, snap.WeekScore, snap.TotalScore, snap.SeasonCoin, snap.GuessCoin)
}

// peakDuelClaimAllReadyTasks batch-claims every unclaimed non-select task in p.tasks
// (which includes all Vạn Minh Tranh Phong tasks: COPY 64, ACTIVE 65, ACHI 67)
// via S_TASK_GET_REWARD (20503) so Điểm Vạn Minh immediately adds to Union total.
func (p *Player) peakDuelClaimAllReadyTasks() int {
	p.TaskMu.Lock()
	var ids []int32
	for id, e := range p.tasks {
		if e == nil || e.hadSelect || e.data.GetState() == 1 {
			continue
		}
		val, err := strconv.ParseInt(strings.TrimSpace(e.data.GetValue()), 10, 64)
		if err != nil || val <= 0 {
			continue
		}
		ids = append(ids, id)
	}
	p.TaskMu.Unlock()
	if len(ids) == 0 {
		return 0
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	// Send in safe batches of 20 task IDs per packet.
	sent := 0
	for i := 0; i < len(ids); i += 20 {
		end := i + 20
		if end > len(ids) {
			end = len(ids)
		}
		reqMSG, _ := pb.Marshal(&proto.TaskGetRewardReqMsg{TaskId: ids[i:end]})
		p.write(pack.Pack(TASK_GET_REWARD_CMD, reqMSG, p.UID))
		sent += end - i
		time.Sleep(80 * time.Millisecond)
	}
	return sent
}

// PeakDuelDoBasicMissions runs the 6 core daily missions (Đấu Pháp free, Huyết Mạch
// + auto-dissolve, Dị Thú Xâm Lược, Phúc Địa bản thân 10 lần không thăm dò,
// Huyền Quyết Thế Giới Nhỏ, Chặt cây), then immediately sweeps all completed
// tasks (20503) + recharge batch (238113) so Điểm Vạn Minh counts for the Union.
func (p *Player) PeakDuelDoBasicMissions() string {
	p.evLog("peakduel", "📋 Bắt đầu chạy song song 6 Nhiệm Vụ Cơ Bản (tích Điểm Vạn Minh)...")
	var rb, bl, inv, hl, us, ch int
	var wg sync.WaitGroup
	wg.Add(6)
	go func() { defer wg.Done(); rb = p.dailyTaskRankBattle5() }()
	go func() { defer wg.Done(); bl = p.dailyTaskBloodline3() }()
	go func() { defer wg.Done(); inv = p.dailyTaskInvade3() }()
	go func() { defer wg.Done(); hl = p.dailyTaskHomelandSelf10() }()
	go func() { defer wg.Done(); us = p.dailyTaskUniverseSkill2() }()
	go func() { defer wg.Done(); ch = p.dailyTaskChop500() }()
	wg.Wait()

	// Wait briefly for 20502 task progress pushes, then claim all ready tasks & recharge batch.
	time.Sleep(250 * time.Millisecond)
	claimedTasks := p.peakDuelClaimAllReadyTasks()
	_, _ = p.dailyRoundTrip(PEAKDUEL_CLAIM_RECHARGE_CMD, SERVER_PEAKDUEL_CLAIM_RECHARGE, nil, 3*time.Second)
	_ = p.PeakDuelSync()

	msg := fmt.Sprintf("NV Cơ Bản xong: Đấu Pháp %d · Huyết Mạch %d · Dị Thú %d · Phúc Địa %d · Huyền Quyết %d · Chặt cây %d · Quét nhận %d NV",
		rb, bl, inv, hl, us, ch, claimedTasks)
	p.evLog("peakduel", "✅ "+msg)
	return msg
}

// PeakDuelRunWelfare claims all ready tasks/achievements (20503), recharge batch (238113),
// likes unliked match members (238111), worships Bảng Vàng (238121), receives free
// Thiên Mệnh Ngọc (238115), and harvests Vạn Minh Đạo Đài (238704).
func (p *Player) PeakDuelRunWelfare() string {
	_ = p.PeakDuelSync()
	snap := p.PeakDuelSnapshotOf()

	claimedTasks := p.peakDuelClaimAllReadyTasks()
	_, _ = p.dailyRoundTrip(PEAKDUEL_CLAIM_RECHARGE_CMD, SERVER_PEAKDUEL_CLAIM_RECHARGE, nil, 3*time.Second)

	// Auto-Like unliked match members (up to 5 per run; server enforces daily cap).
	liked := 0
	if snap.BattleID > 0 {
		for _, pid := range snap.MemberIDs {
			if snap.LikedIDs[pid] || liked >= 5 {
				continue
			}
			var req []byte
			req = pwVarintField(req, 1, uint64(pid))
			if snap.GroupID > 0 {
				req = pwVarintField(req, 2, uint64(snap.GroupID))
			}
			req = pwVarintField(req, 3, uint64(snap.BattleID))
			raw, err := p.dailyRoundTrip(PEAKDUEL_LIKE_CMD, SERVER_PEAKDUEL_LIKE, req, 3*time.Second)
			if err != nil {
				break
			}
			// Check ret == 0
			if len(raw) > 0 {
				num, typ, n := protowire.ConsumeTag(raw)
				if n > 0 && num == 1 && typ == protowire.VarintType {
					if ret, m := protowire.ConsumeVarint(raw[n:]); m > 0 && ret != 0 {
						break // daily limit reached
					}
				}
			}
			liked++
			time.Sleep(80 * time.Millisecond)
		}
	}

	// Worship Bảng Vàng Vạn Minh (238121)
	worshipped := false
	if snap.CanWorship && !snap.Worshiped {
		var req []byte
		if snap.GroupID > 0 {
			req = pwVarintField(req, 1, uint64(snap.GroupID))
		}
		if _, err := p.dailyRoundTrip(PEAKDUEL_WORSHIP_CMD, SERVER_PEAKDUEL_WORSHIP, req, 3*time.Second); err == nil {
			worshipped = true
		}
	}

	// Receive free Thiên Mệnh Ngọc (238115)
	gotCoin := false
	if snap.CanReceiveCoin {
		var req []byte
		if snap.GroupID > 0 {
			req = pwVarintField(req, 1, uint64(snap.GroupID))
		}
		if _, err := p.dailyRoundTrip(PEAKDUEL_RECEIVE_COIN_CMD, SERVER_PEAKDUEL_RECEIVE_COIN, req, 3*time.Second); err == nil {
			gotCoin = true
		}
	}

	// Harvest Vạn Minh Đạo Đài (TopFeastTime 238704)
	feastClaimed := false
	if _, err := p.dailyRoundTrip(TOPFEAST_CLAIM_CMD, SERVER_TOPFEAST_CLAIM, nil, 3*time.Second); err == nil {
		feastClaimed = true
	}

	_ = p.PeakDuelSync()
	msg := fmt.Sprintf("Phúc lợi Vạn Minh xong (quét %d NV/mốc · Like %d · Bái lạy %v · Ngọc Dự Đoán %v · Đạo Đài %v)",
		claimedTasks, liked, worshipped, gotCoin, feastClaimed)
	p.evLog("peakduel", "🎁 "+msg)
	return msg
}

// PeakDuelPlaceGuess bets `betCoin` Thiên Mệnh Ngọc (0 = all available) on target battleID+unionID.
func (p *Player) PeakDuelPlaceGuess(battleID, unionID int64, betCoin int32) string {
	_ = p.PeakDuelSync()
	snap := p.PeakDuelSnapshotOf()
	if snap.CanReceiveCoin {
		var req []byte
		if snap.GroupID > 0 {
			req = pwVarintField(req, 1, uint64(snap.GroupID))
		}
		_, _ = p.dailyRoundTrip(PEAKDUEL_RECEIVE_COIN_CMD, SERVER_PEAKDUEL_RECEIVE_COIN, req, 3*time.Second)
		_ = p.PeakDuelSync()
		snap = p.PeakDuelSnapshotOf()
	}
	if snap.GuessCoin <= 0 {
		return "Không có Thiên Mệnh Ngọc để đặt cược"
	}
	if betCoin <= 0 || betCoin > snap.GuessCoin {
		betCoin = snap.GuessCoin
	}
	if unionID <= 0 && len(snap.GuessOptions) > 0 {
		battleID = snap.GuessOptions[0].BattleID
		unionID = snap.GuessOptions[0].UnionID
	}
	if unionID <= 0 {
		return "Chưa có cặp đấu dự đoán (chỉ mở trong GĐ Đỉnh Cao)"
	}
	var req []byte
	req = pwVarintField(req, 1, uint64(battleID))
	req = pwVarintField(req, 2, uint64(unionID))
	req = pwVarintField(req, 3, uint64(betCoin))
	if snap.GroupID > 0 {
		req = pwVarintField(req, 4, uint64(snap.GroupID))
	}
	raw, err := p.dailyRoundTrip(PEAKDUEL_GUESS_CMD, SERVER_PEAKDUEL_GUESS, req, 4*time.Second)
	if err != nil {
		return "Đặt cược lỗi: " + err.Error()
	}
	if len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n > 0 && num == 1 && typ == protowire.VarintType {
			if ret, m := protowire.ConsumeVarint(raw[n:]); m > 0 && ret != 0 {
				return fmt.Sprintf("Đặt cược bị từ chối (mã %d)", ret)
			}
		}
	}
	_ = p.PeakDuelSync()
	return fmt.Sprintf("Đã đặt cược %d Thiên Mệnh Ngọc thành công!", betCoin)
}

// ---- Web Page & Actions (/ev/peakduel) -------------------------------------

func (t *TeleBot) webPeakDuelPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	if r.Method == http.MethodPost {
		msg := t.webPeakDuelAction(r, chatID, leaderID)
		t.webRedirectMsg(w, r, "/ev/peakduel", msg)
		return
	}
	accs := t.allManagedAccounts(leaderID)
	type row struct {
		U      model.User
		Online bool
		Snap   PeakDuelSnapshot
	}
	var rows []row
	onN := 0
	var sharedOptions []PeakDuelGuessOption
	seenOpt := map[int64]bool{}
	var sampleCat PeakDuelCatalogSnapshot
	for _, a := range accs {
		var pl *Player
		var snap PeakDuelSnapshot
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if p, ok := v.(*Player); ok && p.Running {
					pl = p
					onN++
					snap = p.PeakDuelSnapshotOf()
					if len(sampleCat.Tasks) == 0 {
						sampleCat = p.PeakDuelCatalogOf()
					}
					for _, opt := range snap.GuessOptions {
						if !seenOpt[opt.UnionID] {
							seenOpt[opt.UnionID] = true
							sharedOptions = append(sharedOptions, opt)
						}
					}
				}
			}
		}
		rows = append(rows, row{U: a, Online: pl != nil, Snap: snap})
	}
	acOn, acLast := peakDuelAutoClaimState(leaderID)
	t.webRender(w, r, "ev_peakduel", chatID, u, webCSRFOf(r), map[string]any{
		"Rows": rows, "OnlineN": onN, "TotalN": len(rows), "GuessOptions": sharedOptions,
		"SampleCatalog": sampleCat, "AutoClaimOn": acOn, "AutoClaimLast": acLast,
	})
}

func (t *TeleBot) webPeakDuelAction(r *http.Request, chatID int64, leaderID string) string {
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
			go func(p *Player, un string) { t.pushNotify(chatID, un+" (Vạn Minh): "+fn(p)) }(pl, a.Username)
		}
		if n == 0 {
			return "!!chưa có tài khoản nào online"
		}
		return fmt.Sprintf("Đang %s cho %d tài khoản online…", lbl, n)
	}
	parseTarget := func(val string) (int64, int64) {
		parts := strings.Split(strings.TrimSpace(val), ":")
		if len(parts) == 2 {
			bid, _ := strconv.ParseInt(parts[0], 10, 64)
			uid, _ := strconv.ParseInt(parts[1], 10, 64)
			return bid, uid
		}
		return 0, 0
	}

	switch act {
	case "sync_all":
		return forAll("đồng bộ Vạn Minh & quét NV 20809", func(p *Player) string {
			s := p.PeakDuelSync()
			if cat, err := p.PeakDuelFetchTaskCatalog(); err == nil {
				s += fmt.Sprintf(" · NV20809: %d (sẵn sàng %d · auto %d)", len(cat.Tasks), cat.ReadyCount, cat.AutoCount)
			}
			return s
		})
	case "autoclaim_on":
		return t.peakDuelToggleAutoClaimer(chatID, leaderID, true)
	case "autoclaim_off":
		return t.peakDuelToggleAutoClaimer(chatID, leaderID, false)
	case "smart_all":
		return forAll("chạy Thông Minh đủ bộ M1→M5", func(p *Player) string { return p.PeakDuelRunSmartAll() })
	case "basic_tasks_all":
		return forAll("chạy Module 2 (NV Cơ Bản đúng lượt thiếu)", func(p *Player) string {
			cat, _ := p.PeakDuelFetchTaskCatalog()
			res := p.PeakDuelRunDailyModules(cat)
			claimed := p.peakDuelClaimAllReadyTasks()
			return fmt.Sprintf("M2 xong (%s) · nhận %d NV", res, claimed)
		})
	case "union_social_all":
		return forAll("chạy Module 3 (Bang & Xã Hội)", func(p *Player) string { return p.PeakDuelRunUnionSocial() })
	case "event_bridge_all":
		return forAll("chạy Module 4 (Cầu nối Sự Kiện 0 Ngọc)", func(p *Player) string { return p.PeakDuelRunEventBridge() })
	case "welfare_all":
		return forAll("chạy Module 5 (Chốt Điểm & Phúc lợi đủ)", func(p *Player) string { return p.PeakDuelRunWelfare() })
	case "guess_all":
		bid, uid := parseTarget(r.FormValue("guess_target"))
		bet, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("bet_coin")))
		return forAll("đặt cược Thiên Mệnh Ngọc", func(p *Player) string { return p.PeakDuelPlaceGuess(bid, uid, int32(bet)) })
	case "guess_smart_all":
		return forAll("cược An Toàn (Max Heat)", func(p *Player) string { return p.PeakDuelPlaceGuessSmart() })
	case "feast_all":
		return forAll("Vạn Minh Đạo Đài (Xin chỗ + Thu Khí Vận)", func(p *Player) string { return p.PeakDuelRunTopFeast(false) })
	case "feast_open_all":
		return forAll("Vạn Minh Đạo Đài (+ Mở Rương)", func(p *Player) string { return p.PeakDuelRunTopFeast(true) })
	case "smart_one", "basic_tasks_one", "welfare_one", "guess_one", "feast_one":
		pl, a := getOnline(accID)
		if a == nil || pl == nil {
			return "!!tài khoản chưa online"
		}
		switch act {
		case "smart_one":
			go func() { t.pushNotify(chatID, a.Username+" (Vạn Minh): "+pl.PeakDuelRunSmartAll()) }()
			return "Đang chạy Smart All (M1→M5) cho " + a.Username + "…"
		case "basic_tasks_one":
			go func() { t.pushNotify(chatID, a.Username+" (Vạn Minh): "+pl.PeakDuelDoBasicMissions()) }()
			return "Đang chạy chuỗi NV Cơ Bản cho " + a.Username + "…"
		case "welfare_one":
			go func() { t.pushNotify(chatID, a.Username+" (Vạn Minh): "+pl.PeakDuelRunWelfare()) }()
			return "Đang nhận điểm & phúc lợi Vạn Minh cho " + a.Username + "…"
		case "feast_one":
			go func() { t.pushNotify(chatID, a.Username+" (Vạn Minh): "+pl.PeakDuelRunTopFeast(true)) }()
			return "Đang chạy Vạn Minh Đạo Đài cho " + a.Username + "…"
		case "guess_one":
			bid, uid := parseTarget(r.FormValue("guess_target"))
			bet, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("bet_coin")))
			go func() { t.pushNotify(chatID, a.Username+" (Vạn Minh): "+pl.PeakDuelPlaceGuess(bid, uid, int32(bet))) }()
			return "Đang đặt cược Thiên Mệnh Ngọc cho " + a.Username + "…"
		}
	}
	return "!!thao tác không hợp lệ"
}
