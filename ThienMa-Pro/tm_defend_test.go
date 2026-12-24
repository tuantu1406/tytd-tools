package tytd_go

import (
	"context"
	"testing"
	"time"
)

func TestRelayGates(t *testing.T) {
	now := time.Now()
	r := relay{k: 1, seconds: 3, last: now.Add(-4 * time.Second)}
	if !r.canSend(relayState{}, false, now) || r.canSend(relayState{OnSite: 1}, false, now) || !r.canSend(relayState{OnSite: 1}, true, now) || r.canSend(relayState{EnRoute: 1}, true, now) || r.canSend(relayState{Emergency: true}, true, now) {
		t.Fatal("wave gate")
	}
	r.last = now
	if r.canSend(relayState{}, true, now) {
		t.Fatal("stagger")
	}
	a, b, c := &relayMember{id: "a"}, &relayMember{id: "b"}, &relayMember{id: "c"}
	r.q = []*relayMember{a, b, c}
	r.tail(a)
	if r.q[0] != b || r.q[1] != c || r.q[2] != a {
		t.Fatal("fifo")
	}
}

func TestRelayImmediateReturn(t *testing.T) {
	p := tmTestPlayer()
	v := p.tmSnapshot(false)
	p.tmCache.lastAction = time.Now()
	p.tmCache.previous = "fight"
	if err := p.tmExecute(tmCmd{Scope: v.scope(), Activity: v.Activity, Action: "return", Target: v.Home, Owner: v.Own}); err != nil {
		t.Fatal(err)
	}
}

func TestRelayThreeSeats(t *testing.T) {
	now := time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &relay{ctx: ctx, cancel: cancel, k: 1, seconds: 3, home: true, goal: 2022}
	for _, id := range []string{"one", "two", "three"} {
		p := tmTestPlayer()
		p.tmCache.cities[1011] = tmNode{Owner: "7"}
		p.tmCache.cities[2022] = tmNode{Owner: "7"}
		r.key.scope = p.tmSeat().scope()
		r.q = append(r.q, &relayMember{p: p, id: id})
	}
	a, b, c := r.q[0], r.q[1], r.q[2]
	ev := func(m *relayMember) *giEvent { return m.p.GiEvents[GIEventPeak] }
	ev(a).PowerCur = 350
	r.step(now)
	if len(a.p.writeChan) != 0 || len(b.p.writeChan) != 1 || len(c.p.writeChan) != 0 {
		t.Fatal("skip depleted", r.read())
	}
	r.step(now.Add(4 * time.Second))
	if len(c.p.writeChan) != 0 {
		t.Fatal("pending march double send")
	}
	ev(b).Location = r.goal
	b.p.tmCache.cities[r.goal] = tmNode{Owner: "7", Fight: true}
	r.step(now.Add(5 * time.Second))
	if len(c.p.writeChan) != 1 || len(b.p.writeChan) != 1 {
		t.Fatal("handoff", r.read())
	}
	ev(c).Moving = true
	ev(c).RouteTo = r.goal
	ev(c).TMArrival = now.Add(time.Second).UnixMilli()
	r.step(now.Add(6 * time.Second))
	if len(b.p.writeChan) != 1 {
		t.Fatal("must not recall before reserve arrives", r.read())
	}
	ev(c).Moving = false
	ev(c).Location = r.goal
	r.step(now.Add(7 * time.Second))
	if len(b.p.writeChan) != 1 {
		t.Fatal("must not recall living guard while fight is active", r.read())
	}
	b.p.tmCache.cities[r.goal] = tmNode{Owner: "7", Fight: false}
	r.step(now.Add(8 * time.Second))
	if len(b.p.writeChan) != 2 {
		t.Fatal("did not recall surplus guard once fight ended", r.read())
	}
	ev(b).Location = 1011
	a.p.tmCache.cities[1011] = tmNode{Owner: "7", Fight: true}
	r.step(now.Add(10 * time.Second))
	if !r.read().Emergency || len(c.p.writeChan) != 2 {
		t.Fatal("emergency", r.read())
	}
	cancel()
	if err := r.order(a, a.p.tmSnapshot(false), "move", r.goal, 0); err == nil {
		t.Fatal("sent after halt")
	}
}

func TestRelayExclusive(t *testing.T) {
	p := tmTestPlayer()
	e := p.GiEvents[GIEventPeak]
	ch := make(chan struct{})
	e.tmDefend = ch
	v := p.tmSnapshot(false)
	if !v.Timers["defend"] {
		t.Fatal("missing relay state")
	}
	if _, err := p.tmTimer(e, tmCmd{Action: "autorefill", Count: 1}); err == nil {
		t.Fatal("parallel refill")
	}
	close(ch)
	if p.tmSnapshot(false).Timers["defend"] {
		t.Fatal("halt not visible")
	}
}

func TestRelayDual(t *testing.T) {
	r := &relay{goal: 2031, k: 1, fruit: true}
	for i := 0; i < 63; i++ {
		r.q = append(r.q, &relayMember{})
	}
	r.split(2032)
	if len(r.q) != 32 || len(r.peer.q) != 31 || r.read().Second.Goal != 2032 {
		t.Fatal("bad partition")
	}
	seen := map[*relayMember]bool{}
	for _, a := range append(r.q, r.peer.q...) {
		if seen[a] {
			t.Fatal("duplicate")
		}
		seen[a] = true
	}
}

func TestRelayResumeMine(t *testing.T) {
	now := time.Now()
	p := tmTestPlayer()
	p.tmCache.cities[1011] = tmNode{Owner: "7"}
	p.tmCache.cities[2022] = tmNode{Owner: "8"}
	p.GiEvents[GIEventPeak].Location = 2022
	r := &relay{ctx: context.Background(), goal: 2022, k: 1, q: []*relayMember{{p: p, id: "mine"}}}
	r.key.scope = p.tmSeat().scope()
	r.step(now)
	r.step(now.Add(time.Second))
	if len(p.writeChan) != 1 {
		t.Fatal("resume once", r.read())
	}
	p.tmCache.cities[2022] = tmNode{Owner: "7"}
	r.step(now.Add(10 * time.Second))
	if len(p.writeChan) != 1 {
		t.Fatal("own mine")
	}
}

func TestRelayFiveSeconds(t *testing.T) {
	now := time.Now()
	r := relay{last: now, k: 1, travel: 15, speed: true}
	if r.gap() != 2 || !r.canSend(relayState{OnSite: 1}, true, now) || r.canSend(relayState{OnSite: 1, EnRoute: 1}, true, now) || r.canSend(relayState{OnSite: 1, Emergency: true}, true, now) {
		t.Fatal("urgent relay gate")
	}
	r.split(2028)
	if !r.peer.speed {
		t.Fatal("second mine speed")
	}
}

func TestRelaySpeedAfterPush(t *testing.T) {
	for _, cost := range []string{"100000=10", "100000=11"} {
		now := time.Now()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := &relay{ctx: ctx, k: 1, last: now, goal: 2022, speed: true}
		for _, id := range []string{"post", "reserve"} {
			p := tmTestPlayer()
			e := p.GiEvents[GIEventPeak]
			e.tmDefend = ctx.Done()
			e.TMMall = now
			e.TMParams = map[string]string{"GODISLAND_SPEEDUP_COST": cost, "GODISLAND_SPEEDUP_LIMIT": "10", "GODISLAND_SPEEDUP_MIN_TIME": "10", "GODISLAND_SPEEDUP_RATE": "500"}
			p.tmCache.cities[2022] = tmNode{Owner: "7"}
			r.key.scope = p.tmSeat().scope()
			r.q = append(r.q, &relayMember{p: p, id: id})
		}
		post, p := r.q[0].p.GiEvents[GIEventPeak], r.q[1].p
		post.Location = 2022
		post.FightSeen = map[int32]int64{2022: now.UnixMilli()}
		r.step(now)
		if len(p.writeChan) != 1 {
			t.Fatal("dispatch on push", r.read())
		}
		e := p.GiEvents[GIEventPeak]
		e.Moving = true
		e.RouteTo = 2022
		e.TMArrival = now.Add(15 * time.Second).UnixMilli()
		r.step(now.Add(time.Second))
		r.step(now.Add(2 * time.Second))
		want := 1
		if cost == "100000=10" {
			want++
		}
		if len(p.writeChan) != want {
			t.Fatal(cost, len(p.writeChan), r.read())
		}
	}
}

func TestRelayLock2sConveyor(t *testing.T) {
	now := time.Now()
	r := relay{k: 1, last: now.Add(-5 * time.Second), wave: now.Add(-5 * time.Second)}
	// Quiet with 1 acc on site: do not send extra
	if r.lockSend(relayState{OnSite: 1, MoveMS: 10000}, false, now) {
		t.Fatal("quiet should not send")
	}
	// Enemy marching with ETA 7s + 2s <= 10s MoveMS: pre-dispatch 1 acc
	if !r.lockSend(relayState{OnSite: 1, MoveMS: 10000, EnemyMS: 7000}, false, now) {
		t.Fatal("should pre-dispatch on enemy ETA")
	}
	// Enemy marching too far (ETA 9s + 2s > 10s): wait
	if r.lockSend(relayState{OnSite: 1, MoveMS: 10000, EnemyMS: 9000}, false, now) {
		t.Fatal("too early for enemy ETA")
	}
	// Fighting with MoveMS 10s (cap = ceil(10/2) = 5 enRoute): send every 2s
	if !r.lockSend(relayState{OnSite: 1, Fighting: true, MoveMS: 10000, EnRoute: 0}, true, now) {
		t.Fatal("first fight wave")
	}
	r.wave = now
	if r.lockSend(relayState{OnSite: 1, Fighting: true, MoveMS: 10000, EnRoute: 1}, false, now.Add(time.Second)) {
		t.Fatal("should respect 2s gap")
	}
	if !r.lockSend(relayState{OnSite: 1, Fighting: true, MoveMS: 10000, EnRoute: 1}, false, now.Add(2*time.Second)) {
		t.Fatal("second wave at +2s")
	}
	// At cap (5 enRoute for 10s MoveMS): stop sending
	if r.lockSend(relayState{OnSite: 1, Fighting: true, MoveMS: 10000, EnRoute: 5}, false, now.Add(4*time.Second)) {
		t.Fatal("exceeded conveyor cap")
	}
}

func TestRelayParallelTwoScopes(t *testing.T) {
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()

	k1 := relayKey{owner: 1, scope: "9065491/3/10000/7100765400/1014"}
	k2 := relayKey{owner: 1, scope: "9065491/3/10001/7100770788/1016"}
	r1 := &relay{key: k1, ctx: ctx1, cancel: cancel1, goal: 2027, k: 1}
	r2 := &relay{key: k2, ctx: ctx2, cancel: cancel2, goal: 2031, k: 1}

	relayRegistry.Lock()
	relayRegistry.m[k1] = r1
	relayRegistry.m[k2] = r2
	relayRegistry.Unlock()
	defer func() {
		relayHalt(k1)
		relayHalt(k2)
	}()

	relayHalt(k1)
	if ctx1.Err() == nil {
		t.Fatal("scope 1 should be canceled")
	}
	if ctx2.Err() != nil {
		t.Fatal("scope 2 must remain running when scope 1 halts")
	}
	relayRegistry.Lock()
	_, ok1 := relayRegistry.m[k1]
	_, ok2 := relayRegistry.m[k2]
	relayRegistry.Unlock()
	if ok1 || !ok2 {
		t.Fatalf("unexpected registry state: ok1=%v ok2=%v", ok1, ok2)
	}
}

func TestRelayMultiHopMoveMS(t *testing.T) {
	p := tmTestPlayer()
	v := p.tmSnapshot(false)
	// 1011 -> 2022 -> 3111 (multi-hop where tmRoads[1011][3111] == 0)
	v.Cities[3111] = tmNode{ID: 3111, Owner: "7"}
	ms := relayEstimateMoveMS(v, 1011, 3111)
	if ms < 10000 {
		t.Fatalf("expected multi-hop MoveMS >= 10000, got %d", ms)
	}
}

func TestRelayMassAttackMultiGuard(t *testing.T) {
	now := time.Now()
	r := relay{k: 3, seconds: 1, last: now.Add(-5 * time.Second), wave: now.Add(-5 * time.Second)}
	if r.gap() != 1 {
		t.Fatalf("expected 1s gap, got %d", r.gap())
	}
	// Quiet: 1 guard on site -> no extra
	if r.lockSend(relayState{OnSite: 1, MoveMS: 10000}, false, now) {
		t.Fatal("quiet should hold 1 guard")
	}
	// Under mass attack (Fight=true, K=3, MoveMS=10s, gap=1s -> pipeline=10):
	// even with 2 guards on site, must keep sending reinforcements!
	if !r.lockSend(relayState{OnSite: 2, EnRoute: 5, Fighting: true, MoveMS: 10000}, false, now) {
		t.Fatal("must keep reinforcing when OnSite < K under mass attack")
	}
	// Even with K=3 on site, keep conveyor pipeline topped up to pipeline=10
	if !r.lockSend(relayState{OnSite: 3, EnRoute: 9, Fighting: true, MoveMS: 10000}, false, now) {
		t.Fatal("must keep conveyor active at K on site")
	}
	if r.lockSend(relayState{OnSite: 3, EnRoute: 10, Fighting: true, MoveMS: 10000}, false, now) {
		t.Fatal("should cap EnRoute at pipeline when OnSite >= K")
	}
}




