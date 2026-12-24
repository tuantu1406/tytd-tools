package tytd_go

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type relayKey struct {
	bot   *TeleBot
	owner int64
	scope string
}
type relayState struct {
	Stage                                                        int32
	Staged, Staging                                              int
	MoveMS, EnemyMS                                              int64
	Measured, Fighting                                           bool
	RelaySpeed                                                   bool
	Boosts                                                       int
	Second                                                       *relayState
	Running, Emergency                                           bool
	Goal                                                         int32
	WaveSize, StaggerSec, OnSite, EnRoute, Ready, Waiting, Total int
	Next, Note                                                   string
}
type relayMember struct {
	origin                                  int32
	toStage                                 time.Time
	rush                                    bool
	prepared                                time.Time
	p                                       *EventPlayer
	id                                      string
	power                                   int64
	pending, actionAt, failedUntil, retryAt time.Time
	atMine, dead, attacked                  bool
	syncing                                 atomic.Bool
}
type relay struct {
	stage       int32
	stageCount  int
	durations   map[int32]int64
	wave        time.Time
	activeFight bool
	stageLast   time.Time
	speed       bool
	boosts      int
	peer        *relay
	key         relayKey
	ctx         context.Context
	cancel      context.CancelFunc
	q           []*relayMember
	goal        int32
	k, seconds  int
	fruit, home bool
	last        time.Time
	travel      int
	mu          sync.Mutex
	state       relayState
}

var relayRegistry = struct {
	sync.Mutex
	m map[relayKey]*relay
}{m: map[relayKey]*relay{}}

func relayHalt(key relayKey) {
	relayRegistry.Lock()
	defer relayRegistry.Unlock()
	if r := relayRegistry.m[key]; r != nil {
		r.cancel()
		delete(relayRegistry.m, key)
	}
}
func (r *relay) read() relayState {
	r.mu.Lock()
	s := r.state
	r.mu.Unlock()
	if r.peer != nil {
		b := r.peer.read()
		s.Second = &b
	}
	return s
}
func (r *relay) split(second int32) {
	b := &relay{key: r.key, goal: second, speed: r.speed, k: r.k, seconds: r.seconds, fruit: r.fruit, home: r.home}
	var first []*relayMember
	for i, a := range r.q {
		if i%2 == 0 {
			first = append(first, a)
		} else {
			b.q = append(b.q, a)
		}
	}
	r.q = first
	b.state = relayState{Running: true, Goal: b.goal, WaveSize: b.k, Total: len(b.q), StaggerSec: b.gap()}
	r.peer = b
}
func (t *TeleBot) relayAPI(w http.ResponseWriter, id int64, req tmBulk) {
	enc := json.NewEncoder(w)
	fail := func(s string) { w.WriteHeader(400); enc.Encode(obj{"error": s}) }
	key := relayKey{t, id, req.Scope}
	if req.Scope == "" {
		fail("Chưa chọn trận")
		return
	}
	switch req.Mode {
	case "halt":
		relayHalt(key)
		enc.Encode(relayState{})
		return
	case "status":
		relayRegistry.Lock()
		r := relayRegistry.m[key]
		relayRegistry.Unlock()
		if r == nil {
			enc.Encode(relayState{})
		} else {
			enc.Encode(r.read())
		}
		return
	case "defend":
	default:
		fail("Sai chế độ")
		return
	}
	n := len(req.Commands)
	k := req.WaveSize
	if k == 0 {
		k = 1
	}
	if n < 1 || n > 500 || k < 1 || k > n || req.StaggerSec != 0 && (req.StaggerSec < 1 || req.StaggerSec > 15) || tmRoads[req.Goal] == nil {
		fail("Chọn mỏ, số acc giữ mỏ K hợp lệ (1–số TK) và nhịp 1–15 giây")
		return
	}
	allowed, err := t.tmAllowedIDs(id)
	if err != nil {
		fail("Không đọc được đội")
		return
	}
	r := &relay{key: key, goal: req.Goal, k: k, seconds: req.StaggerSec, fruit: req.AllowFruit == nil || *req.AllowFruit, home: req.HomeFirst, speed: req.RelaySpeed}
	if req.SecondGoal != 0 && (req.Goal == req.SecondGoal || tmRoads[req.SecondGoal] == nil || n < 2 || k > n/2) {
		fail("Chọn hai mỏ khác nhau và đủ người dự bị")
		return
	}
	seen := map[*EventPlayer]bool{}
	reachable := false
	for _, cmd := range req.Commands {
		uid, ok := allowed[cmd.Account]
		if !ok {
			fail("Tài khoản ngoài đội")
			return
		}
		x, _ := t.session.Load(uid)
		p := tmPlayer(x)
		if p == nil || seen[p] || p.tmSeat().scope() != key.scope {
			fail("Trùng tài khoản hoặc đã đổi trận")
			return
		}
		seen[p] = true
		v := p.tmPollView()
		if req.SecondGoal != 0 {
			c2 := v.Cities[req.SecondGoal]
			if req.SecondGoal == v.Home || c2.Owner == "" || c2.Owner != v.Own && v.Friends[c2.Owner] || !v.Reach[req.SecondGoal] && v.Location != req.SecondGoal {
				fail("Kiểm tra mỏ thứ hai và đường đi")
				return
			}
		}
		c := v.Cities[r.goal]
		if v.Home == r.goal || c.Owner == "" || c.Owner != v.Own && v.Friends[c.Owner] {
			fail("Chọn mỏ có dữ liệu, ngoài nhà và không thuộc đồng minh")
			return
		}
		if v.Reach[r.goal] || v.Location == r.goal {
			reachable = true
		}
		r.q = append(r.q, &relayMember{p: p, id: cmd.Account})
	}
	if !reachable {
		fail("Đường đến mỏ đang bị chặn")
		return
	}
	if req.StageCount == 0 {
		req.StageCount = 1
	}
	if req.StageCount < 1 || req.StageCount > 2 || req.SecondStage != 0 && req.SecondGoal == 0 {
		fail("Mỗi mỏ đệm giữ 1–2 tài khoản")
		return
	}
	all := r.q
	if req.SecondGoal != 0 {
		r.split(req.SecondGoal)
		r.peer.stage = req.SecondStage
	}
	r.stage = req.Stage
	for _, team := range []*relay{r, r.peer} {
		if team == nil {
			continue
		}
		if team.k < 1 {
			team.k = 1
		}
		if team.k > len(team.q) {
			team.k = len(team.q)
		}
		team.stageCount = req.StageCount
		if team.stage == 0 {
			continue
		}
		v := team.q[0].p.tmPollView()
		if team.stage == req.Goal || team.stage == req.SecondGoal || team.stage == v.Home || tmRoads[team.stage][team.goal] <= 0 || v.Cities[team.stage].Owner != v.Own || !v.Reach[team.stage] || len(team.q) <= team.stageCount {
			fail("Mỏ đệm phải thuộc bang, kề chốt, có đường và đủ quân")
			return
		}
	}
	r.state = relayState{Running: true, Goal: r.goal, WaveSize: r.k, Total: len(r.q), StaggerSec: r.gap(), Note: "Đang xếp hàng"}
	if req.CheckOnly {
		r.state.Running = false
		if r.peer != nil {
			r.peer.state.Running = false
		}
		enc.Encode(r.read())
		return
	}
	relayRegistry.Lock()
	if old := relayRegistry.m[key]; old != nil {
		relayRegistry.Unlock()
		fail("Đã có đội xoay tua, hãy dừng trước khi đổi mỏ")
		return
	}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	if r.peer != nil {
		r.peer.ctx = r.ctx
		r.peer.last = time.Now().Add(-time.Duration(r.peer.gap()-2) * time.Second)
	}
	for _, a := range all {
		p := a.p
		p.GodIslandMu.Lock()
		if e := p.GiEvents[GIEventPeak]; e != nil {
			e.tmDefend = r.ctx.Done()
			for _, name := range []string{"route", "autorefill"} {
				if ch := e.tmTimers[name]; ch != nil {
					close(ch)
					delete(e.tmTimers, name)
				}
			}
			e.tmStrategyStatus = ""
		}
		p.GodIslandMu.Unlock()
	}
	relayRegistry.m[key] = r
	relayRegistry.Unlock()
	enc.Encode(r.read())
	go r.run()
}
func (r *relay) gap() int {
	if r.seconds >= 1 && r.seconds <= 15 {
		return r.seconds
	}
	return 2
}
func (r *relay) run() {
	defer func() {
		r.cancel()
		relayRegistry.Lock()
		if relayRegistry.m[r.key] == r {
			delete(relayRegistry.m, r.key)
		}
		relayRegistry.Unlock()
	}()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		if r.ctx.Err() != nil {
			return
		}
		now := time.Now()
		active := r.step(now)
		if r.peer != nil && r.ctx.Err() == nil {
			active = r.peer.step(now) || active
		}
		if !active {
			return
		}
		select {
		case <-r.ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (r *relay) tail(a *relayMember) {
	for i, m := range r.q {
		if a == m {
			copy(r.q[i:], r.q[i+1:])
			r.q[len(r.q)-1] = a
			return
		}
	}
}
func (r *relay) canSend(s relayState, attacked bool, now time.Time) bool {
	if s.Emergency || s.EnRoute >= r.k || !(attacked && s.OnSite == r.k && s.EnRoute == 0) && now.Sub(r.last) < time.Duration(r.gap())*time.Second {
		return false
	}
	return s.OnSite+s.EnRoute < r.k || attacked && s.OnSite == r.k && s.EnRoute == 0
}
func (r *relay) order(a *relayMember, v tmView, action string, target int32, count int32) error {
	if r.ctx.Err() != nil {
		return r.ctx.Err()
	}
	owner := v.Cities[target].Owner
	return a.p.tmExecute(tmCmd{Activity: v.Activity, Account: a.id, Scope: r.key.scope, Action: action, From: v.Location, Target: target, Goal: target, GoalOwner: owner, Owner: owner, Level: 36, Count: count, Exact: true, travel: r.ctx.Done()})
}
func (r *relay) restore(a *relayMember, v tmView, now time.Time) string {
	if a.syncing.Load() || now.Sub(a.actionAt) < 5500*time.Millisecond {
		return "Đang đồng bộ hồi lực"
	}
	if !v.BallKnown || v.Epoch-v.BallTime >= 75000 {
		a.actionAt = now
		a.syncing.Store(true)
		go func() {
			defer a.syncing.Store(false)
			if r.ctx.Err() != nil {
				return
			}
			e, aid, err := a.p.godIslandActivity(GIEventPeak)
			if err == nil && aid == v.Activity {
				_ = a.p.tmFreshBall(e, tmCmd{Activity: aid, Scope: r.key.scope})
			}
		}()
		return "Đang cập nhật Bóng"
	}
	action := "heal"
	count := int32(0)
	if v.Ball <= 0 {
		count = int32(tmNeeded(v, 36, v.Bag[105342]))
		if !r.fruit || count <= 0 {
			return "Chờ hồi tự nhiên > 35%"
		}
		action = "fruit"
	}
	a.actionAt = now
	if err := r.order(a, v, action, v.Home, count); err != nil {
		return err.Error()
	}
	if count > 0 {
		return fmt.Sprintf("Đang dùng %d Quy Linh", count)
	}
	return "Đang hút Bóng"
}
func (r *relay) step(now time.Time) bool {
	s := relayState{RelaySpeed: r.speed, Boosts: r.boosts, Running: true, Goal: r.goal, Total: len(r.q), WaveSize: r.k, StaggerSec: r.gap()}
	views := map[*relayMember]tmView{}
	var next, swap *relayMember
	var rotate []*relayMember
	alive, pressure := 0, false
	var latest int64
	var friendly, pushed bool
	s.Stage = r.stage
	if r.durations == nil {
		r.durations = map[int32]int64{}
	}
	for _, a := range r.q {
		if a.p.ctx.Err() != nil || !a.p.Running || a.p.tmSeat().scope() != r.key.scope {
			s.Waiting++
			continue
		}
		alive++
		v := a.p.tmPollView()
		if v.scope() != r.key.scope {
			s.Waiting++
			continue
		}
		views[a] = v
		if v.Ready && v.MapTime >= latest {
			if v.MapTime > latest {
				latest = v.MapTime
				friendly = v.Cities[r.goal].Owner == v.Own
			}
		}
		if v.Ready && v.Cities[r.goal].Owner == v.Own && v.Cities[r.goal].Fight {
			s.Fighting = true
		}
		if v.Ready {
			s.EnemyMS = nearestHostile(v, r.goal, s.EnemyMS)
		}
		if r.home && v.Cities[v.Home].Fight {
			s.Emergency = true
		}
		if v.Dead || v.Out {
			if !a.dead {
				rotate = append(rotate, a)
			}
			a.toStage = time.Time{}
			a.dead = true
			a.rush = false
			a.attacked = false
			a.atMine = false
			a.pending = time.Time{}
			s.Waiting++
			continue
		}
		a.dead = false
		if v.Moving {
			if r.stage != 0 && v.Route == r.stage {
				s.Staging++
				a.toStage = time.Time{}
				continue
			}
			if v.Route == r.goal {
				s.EnRoute++
				if a.rush && (v.Route != r.goal || now.Sub(a.pending) > 5*time.Second) {
					a.rush = false
				}
				if a.rush && v.Ready && v.Arrival > v.Epoch {
					a.rush = false
					if r.speed && v.Arrival-v.Epoch >= 10000 && !v.Cities[v.Home].Fight && v.Cities[r.goal].Owner == v.Own {
						err := a.p.giAccelerateChecked(GIEventPeak, func(e *giEvent) bool {
							return r.ctx.Err() == nil && e.tmDefend == r.ctx.Done() && e.ActivityID == v.Activity && e.Moving && e.RouteTo == r.goal && e.TMArrival == v.Arrival && e.SpeedUp == v.SpeedUp && time.Since(e.AccelPressAt) >= giAccelDedupGap && time.Since(e.TMMall) < 10*time.Minute && tmSpeedReady(e.TMParams, e.SpeedUp, e.TMArrival-time.Now().UnixMilli())
						})
						if err == nil {
							r.boosts++
							s.Boosts = r.boosts
							s.Note = "Đã gửi tăng tốc dự bị"
						} else {
							s.Note = err.Error()
						}
					}
				}
				if !a.pending.IsZero() && v.Arrival > v.Epoch {
					if elapsed := v.Arrival - a.pending.UnixMilli(); elapsed > 0 && elapsed < 3600000 && a.origin > 0 {
						r.durations[a.origin] = elapsed
					}
				}
			} else {
				s.Waiting++
			}
			a.pending = time.Time{}
			continue
		}
		if r.stage != 0 && v.Location == r.stage && a.pending.IsZero() {
			a.toStage = time.Time{}
			s.Staged++
			continue
		}
		if !a.toStage.IsZero() && now.Sub(a.toStage) < 15*time.Second {
			s.Staging++
			continue
		}
		a.toStage = time.Time{}
		if v.Location == r.goal {
			a.rush = false
			a.pending = time.Time{}
			s.OnSite++
			a.p.GodIslandMu.Lock()
			var seen int64
			if e := a.p.GiEvents[GIEventPeak]; e != nil {
				seen = e.FightSeen[r.goal]
			}
			a.p.GodIslandMu.Unlock()
			pushed = pushed || seen >= v.MapTime && seen <= v.Epoch+1000 && v.Epoch-seen < 5000
			hit := v.Cities[r.goal].Owner == v.Own && (v.Cities[r.goal].Fight || pushed)
			if hit && !a.attacked {
				pressure = true
			}
			if swap == nil || a.attacked || hit && !swap.attacked {
				swap = a
			}
			a.atMine = true
			a.power = v.Power
			continue
		}
		if a.atMine {
			rotate = append(rotate, a)
			a.atMine = false
		}
		if !a.pending.IsZero() && now.Sub(a.pending) < 15*time.Second {
			s.EnRoute++
			continue
		}
		a.pending = time.Time{}
		if v.Ready && v.Known && v.Location == v.Home && v.aboveMin() && v.Reach[r.goal] && now.After(a.failedUntil) {
			s.Ready++

		} else {
			s.Waiting++
		}
	}
	s.Fighting = s.Fighting || pushed || (!friendly && latest > 0)
	if !friendly {
		s.EnemyMS = 0
	}
	if !s.Fighting {
		pressure = false
		for _, a := range r.q {
			a.attacked = false
		}
	}
	if alive == 0 {
		return false
	}
	for _, a := range rotate {
		r.tail(a)
	}
	// Pick from the reordered queue, not from the seats that just returned.
	next = nil
	s.Next = ""
	for _, a := range r.q {
		v := views[a]
		if v.Ready && v.Known && !v.Out && !v.Moving && !v.Dead && v.Location == v.Home && v.aboveMin() && v.Reach[r.goal] && a.toStage.IsZero() && a.pending.IsZero() && now.After(a.failedUntil) {
			next = a
			s.Next = a.id
			break
		}
	}
	homeNext := next
	if r.stage != 0 {
		for _, a := range r.q {
			v := views[a]
			if v.Location == r.stage && v.Cities[r.stage].Owner == v.Own && v.Ready && v.aboveMin() && !v.Moving && !v.Dead && !v.Out && v.Reach[r.goal] && a.pending.IsZero() && now.After(a.failedUntil) {
				next = a
				s.Next = a.id
				break
			}
		}
	}
	if next != nil {
		from := views[next].Location
		s.MoveMS = r.durations[from]
		s.Measured = s.MoveMS > 0
		if !s.Measured {
			s.MoveMS = relayEstimateMoveMS(views[next], from, r.goal)
		}
	}
	for _, a := range append([]*relayMember(nil), r.q...) {
		v, ok := views[a]
		if !ok || !v.Ready || v.Dead || v.Moving || v.Out || !v.Known || !a.pending.IsZero() {
			continue
		}
		if v.Location == v.Home {
			if !v.aboveMin() {
				note := r.restore(a, v, now)
				if s.Note == "" {
					s.Note = note
				}
			}
			continue
		}
		if v.Location == 0 {
			continue
		}
		withdraw := s.Emergency || v.Location == r.stage && (!v.aboveMin() || v.Cities[r.stage].Owner != v.Own) || v.Location == r.goal && (!v.aboveMin() || !s.Fighting && s.EnemyMS == 0 && a == swap && s.OnSite > 1)
		// A finished march may clear auto-attack before the mine changes hands.
		if !withdraw && v.Location == r.goal && v.AutoCity == 0 && !now.Before(a.retryAt) {
			city := v.Cities[r.goal]
			if city.Owner != "" && city.Owner != v.Own && !v.Friends[city.Owner] && v.aboveMin() {
				action := "fight"
				if city.Owner == "0" {
					action = "guard"
				}
				a.retryAt = now.Add(8 * time.Second)
				if err := r.order(a, v, action, r.goal, 0); err != nil {
					s.Note = err.Error()
				}
			}
		}
		if withdraw && now.Sub(a.actionAt) > 3*time.Second {
			a.actionAt = now
			if err := r.order(a, v, "return", v.Home, 0); err != nil {
				s.Note = err.Error()
			} else {
				r.tail(a)
				a.atMine = false
				s.Note = "Rút về nhà"
			}
		}
	}
	if s.Emergency {
		s.Note = "Đại Bản Doanh bị đánh · ngừng xuất kích, kéo về nhà"
	}
	if next != nil && r.speed && now.Sub(next.prepared) > time.Minute {
		next.prepared = now
		p := next.p
		v := views[next]
		p.GodIslandMu.Lock()
		e := p.GiEvents[GIEventPeak]
		stale := e != nil && time.Since(e.TMMall) > 5*time.Minute
		p.GodIslandMu.Unlock()
		if stale {
			go p.tmSupply(tmCmd{Action: "catalog", Activity: v.Activity, Scope: r.key.scope})
		}
	}
	surprise := s.Fighting && !r.activeFight && s.EnRoute == 0 && s.EnemyMS == 0
	send := r.lockSend(s, pressure, now)
	r.activeFight = s.Fighting
	if r.stage != 0 && friendly && !s.Emergency && !s.Fighting && s.EnemyMS == 0 && s.OnSite == 1 && s.EnRoute == 0 && homeNext != nil && s.Staged+s.Staging < r.stageCount && now.Sub(r.stageLast) >= lockGap {
		v := views[homeNext]
		if v.Cities[r.stage].Owner == v.Own && v.Reach[r.stage] {
			r.stageLast = now
			if err := r.order(homeNext, v, "move", r.stage, 0); err == nil {
				homeNext.toStage = now
				r.tail(homeNext)
				s.Staging++
				s.Ready--
			} else {
				s.Note = err.Error()
			}
		}
	}
	if next != nil && send {
		v := views[next]
		city := v.Cities[r.goal]
		action := "move"
		if city.Owner == "" || city.Owner != v.Own && v.Friends[city.Owner] {
			s.Note = "Mỏ thuộc đồng minh hoặc thiếu dữ liệu"
		} else {
			if city.Owner != v.Own && v.AutoCity != r.goal {
				action = "fight"
				if city.Owner == "0" {
					action = "guard"
				}
			}
			if err := r.order(next, v, action, r.goal, 0); err != nil {
				s.Note = err.Error()
				next.failedUntil = now.Add(3 * time.Second)
			} else {
				r.last = now
				next.pending = now
				next.origin = v.Location
				next.rush = r.speed && surprise && city.Owner == v.Own
				if s.Fighting || s.EnemyMS > 0 {
					r.wave = now
				}
				next.attacked = false
				if swap != nil && pressure {
					swap.attacked = true
				}
				s.EnRoute++
				if v.Location == v.Home {
					s.Ready--
				} else {
					s.Staged--
				}
				s.Next = ""
				s.Note = "Đã gửi một tài khoản tới mỏ"
			}
			r.tail(next)
		}
	}
	r.mu.Lock()
	r.state = s
	r.mu.Unlock()
	return true
}

const lockGap = 2 * time.Second

func relayEstimateMoveMS(v tmView, from, goal int32) int64 {
	if from == goal {
		return 0
	}
	if w := tmRoads[from][goal]; w > 0 {
		return int64(w) * 5000
	}
	path := tmPath(v, goal, true, false)
	if len(path) >= 2 {
		var total int64
		for i := 0; i < len(path)-1; i++ {
			w := tmRoads[path[i]][path[i+1]]
			if w <= 0 {
				w = 1
			}
			total += int64(w) * 5000
		}
		if total > 0 {
			return total
		}
	}
	return 10000
}

func nearestHostile(v tmView, goal int32, best int64) int64 {
	for _, p := range v.People {
		if p.To != goal || p.From == goal || p.Arrival <= v.Epoch || p.Union == "" || p.Union == "0" || p.Union == v.Own || v.Friends[p.Union] {
			continue
		}
		if eta := p.Arrival - v.Epoch; best == 0 || eta < best {
			best = eta
		}
	}
	return best
}
func (r *relay) lockSend(s relayState, newHit bool, now time.Time) bool {
	if s.Emergency {
		return false
	}
	step := time.Duration(r.gap()) * time.Second
	k := r.k
	if k < 1 {
		k = 1
	}
	if !s.Fighting {
		if s.OnSite+s.EnRoute == 0 {
			return now.Sub(r.last) >= step
		}
		return s.OnSite+s.EnRoute < k+1 && s.EnemyMS > 0 && s.EnemyMS+step.Milliseconds() <= s.MoveMS && now.Sub(r.wave) >= step
	}
	if now.Sub(r.wave) < step {
		return false
	}
	gap := step.Milliseconds()
	if s.MoveMS <= gap {
		return s.OnSite+s.EnRoute < k || s.EnRoute == 0 && (newHit || s.OnSite == 0 || !r.activeFight)
	}
	pipeline := int((s.MoveMS + gap - 1) / gap)
	if s.OnSite < k {
		return s.OnSite+s.EnRoute < k+pipeline
	}
	return s.EnRoute < pipeline
}
