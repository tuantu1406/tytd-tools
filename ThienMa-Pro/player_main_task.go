package tytd_go

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"sync"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	pb "google.golang.org/protobuf/proto"
)

// Main-Line Task Auto Runner (Nhiệm Vụ Chính Tuyến 100000..109999)
// Controlled per-account via pdBits["autoMainTask"] (bit 1<<31 = 2147483648) in tab "📋 Hàng ngày".
//   - Automatically claims every completed main-line task (S_TASK_GET_REWARD = 20503) immediately when
//     progress >= target (unblocking the next task in the chain for Đào Tiên + Tiên Ngọc).
//   - Automatically executes safe 0-Jade main-line actions when the active main-line task needs them:
//       * cond 28: Khiêu chiến Đấu Pháp (20410/20412, free turns only)
//       * cond 3 / 51: Vượt ải / Khiêu chiến ải (VENTURE_CMD 20402)
//       * cond 31: Vượt ải Trấn Yêu Tháp (ATTACK_YEUTHAP_CMD 20762)
//       * cond 27: Khiêu chiến Yêu Vương (WILDBOSS_CHALLENGE_CMD 20732)
//       * cond 39: Khiêu chiến Dị Thú Xâm Lược (DAILY_INVADE_CHALLENGE_CMD 21401)
//     (Chặt cây / Tách đồ / Độ kiếp are handled by autoPeach / autoDoKiep so we respect user peach limits.)
//   - Strict anti-spam backoff: backs off 10-15 minutes if an action fails or makes no progress after 2 tries.

const (
	pdBitMainTask int64 = 2147483648 // 1 << 31

	mainTaskFirstDelay = 28 * time.Second
	mainTaskPollPeriod = 45 * time.Second
)

type playerMainTaskState struct {
	mu           sync.Mutex
	kick         chan struct{}
	lastClaimID  int32
	lastClaimAt  time.Time
	backoffUntil map[int32]time.Time // cond -> backoff deadline
	stallCount   map[string]int      // "tid:val" -> consecutive no-progress tries
}

var playerMainTaskStore = struct {
	mu sync.Mutex
	by map[*Player]*playerMainTaskState
}{
	by: map[*Player]*playerMainTaskState{},
}

func (p *Player) mainTaskState() *playerMainTaskState {
	playerMainTaskStore.mu.Lock()
	defer playerMainTaskStore.mu.Unlock()
	st := playerMainTaskStore.by[p]
	if st == nil {
		st = &playerMainTaskState{
			kick:         make(chan struct{}, 1),
			backoffUntil: map[int32]time.Time{},
			stallCount:   map[string]int{},
		}
		playerMainTaskStore.by[p] = st
	}
	return st
}

func (p *Player) mainTaskKickNotify() {
	if p == nil {
		return
	}
	st := p.mainTaskState()
	select {
	case st.kick <- struct{}{}:
	default:
	}
}

type activeMainTask struct {
	ID     int32
	Cond   int32
	Value  int64
	Target int64
	Done   bool
}

// pickActiveMainTask finds the current unclaimed main-line task (lowest taskID in 100000..109999).
func (p *Player) pickActiveMainTask() (activeMainTask, bool) {
	p.TaskMu.Lock()
	defer p.TaskMu.Unlock()
	if !p.taskSynced || len(p.tasks) == 0 {
		return activeMainTask{}, false
	}
	var ids []int32
	for id, e := range p.tasks {
		if id < 100000 || id >= 110000 || e == nil || e.hadSelect || e.data.GetState() == 1 {
			continue
		}
		if _, ok := mainTaskCatalog[id]; ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return activeMainTask{}, false
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	id := ids[0]
	e := p.tasks[id]
	def := mainTaskCatalog[id]
	val, _ := strconv.ParseInt(e.data.GetValue(), 10, 64)
	return activeMainTask{
		ID:     id,
		Cond:   def.Cond,
		Value:  val,
		Target: def.Target,
		Done:   val >= def.Target,
	}, true
}

func (p *Player) mainTaskTryStep() (claimed bool) {
	mt, ok := p.pickActiveMainTask()
	if !ok {
		return false
	}
	st := p.mainTaskState()
	now := time.Now()

	// 1. If already completed -> claim reward immediately (with 6s duplicate guard).
	if mt.Done {
		st.mu.Lock()
		if st.lastClaimID == mt.ID && now.Sub(st.lastClaimAt) < 6*time.Second {
			st.mu.Unlock()
			return false
		}
		st.lastClaimID = mt.ID
		st.lastClaimAt = now
		st.mu.Unlock()

		reqMSG, _ := pb.Marshal(&proto.TaskGetRewardReqMsg{TaskId: []int32{mt.ID}})
		p.write(pack.Pack(TASK_GET_REWARD_CMD, reqMSG, p.UID))
		log.Printf("[%s] [MainTask] nhận thưởng NV chính tuyến #%d (%d/%d)", p.Username, mt.ID, mt.Value, mt.Target)
		return true
	}

	// 2. Otherwise execute safe 0-Jade action for supported condition types.
	st.mu.Lock()
	if until := st.backoffUntil[mt.Cond]; !until.IsZero() && now.Before(until) {
		st.mu.Unlock()
		return false
	}
	stallKey := fmt.Sprintf("%d:%d", mt.ID, mt.Value)
	st.stallCount[stallKey]++
	tries := st.stallCount[stallKey]
	if tries > 2 {
		// No progress after 2 tries (e.g. stage wall / out of free tries) -> back off 12 min.
		st.backoffUntil[mt.Cond] = now.Add(12 * time.Minute)
		st.stallCount[stallKey] = 0
		st.mu.Unlock()
		return false
	}
	st.mu.Unlock()

	switch mt.Cond {
	case 28: // Khiêu chiến Đấu Pháp (1 lượt free mỗi nhịp)
		_, _ = p.dailyRoundTrip(DAILY_RANK_BATTLE_LIST_CMD, SERVER_RANK_BATTLE_LIST, []byte{}, 3*time.Second)
		req := pwVarintField(nil, 1, 0)
		raw, err := p.dailyRoundTrip(DAILY_RANK_BATTLE_FIGHT_CMD, SERVER_RANK_BATTLE_CHALLENGE, req, 4*time.Second)
		if err != nil {
			st.mu.Lock()
			st.backoffUntil[mt.Cond] = time.Now().Add(10 * time.Minute)
			st.mu.Unlock()
			return false
		}
		if ret, has := extractFirstVarint(raw, 1); has && ret != 0 {
			st.mu.Lock()
			st.backoffUntil[mt.Cond] = time.Now().Add(15 * time.Minute)
			st.mu.Unlock()
		}

	case 3, 51: // Vượt ải / Khiêu chiến ải chính tuyến
		p.write(pack.Pack(VENTURE_CMD, []byte{}, p.UID))

	case 31: // Vượt ải Trấn Yêu Tháp
		p.write(pack.Pack(ATTACK_YEUTHAP_CMD, []byte{}, p.UID))

	case 27: // Đánh bại Yêu Vương (Khiêu Chiến Yêu Vương)
		raw, err := p.dailyRoundTrip(WILDBOSS_CHALLENGE_CMD, SERVER_WILDBOSS_CHALLENGE, []byte{}, 4500*time.Millisecond)
		if err != nil {
			st.mu.Lock()
			st.backoffUntil[mt.Cond] = time.Now().Add(10 * time.Minute)
			st.mu.Unlock()
			return false
		}
		if ret, has := extractFirstVarint(raw, 1); has && ret != 0 {
			st.mu.Lock()
			st.backoffUntil[mt.Cond] = time.Now().Add(15 * time.Minute)
			st.mu.Unlock()
		}

	case 39: // Khiêu chiến Dị Thú Xâm Lược
		raw, err := p.dailyRoundTrip(DAILY_INVADE_CHALLENGE_CMD, SERVER_INVADE_CHALLENGE, []byte{}, 4500*time.Millisecond)
		if err != nil {
			st.mu.Lock()
			st.backoffUntil[mt.Cond] = time.Now().Add(10 * time.Minute)
			st.mu.Unlock()
			return false
		}
		if ret, has := extractFirstVarint(raw, 1); has && ret != 0 {
			st.mu.Lock()
			st.backoffUntil[mt.Cond] = time.Now().Add(15 * time.Minute)
			st.mu.Unlock()
		}
	}
	return false
}

func (p *Player) autoMainTaskLoop() {
	select {
	case <-p.ctx.Done():
		return
	case <-time.After(mainTaskFirstDelay):
	}
	st := p.mainTaskState()
	for {
		if !p.pdWait(pdBitMainTask) {
			return
		}
		if p.Running && !p.pdPaused.Load() && p.pdDailyEnabled(pdBitMainTask) {
			claimed := p.mainTaskTryStep()
			if claimed {
				// Short pause so 01f6 push of next task can land and chain quickly.
				select {
				case <-p.ctx.Done():
					return
				case <-st.kick:
					select {
					case <-p.ctx.Done():
						return
					case <-time.After(450 * time.Millisecond):
					}
					continue
				case <-time.After(2500 * time.Millisecond):
					continue
				}
			}
		}
		select {
		case <-p.ctx.Done():
			return
		case <-st.kick:
			select {
			case <-p.ctx.Done():
				return
			case <-time.After(600 * time.Millisecond):
			}
		case <-time.After(mainTaskPollPeriod):
		}
	}
}
