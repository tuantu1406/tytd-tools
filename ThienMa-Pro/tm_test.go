package tytd_go

import (
	"context"
	"encoding/json"
	pb "google.golang.org/protobuf/proto"
	"testing"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"
)

func tmTestPlayer() *EventPlayer {
	now := time.Now()
	p := &EventPlayer{Running: true, ctx: context.Background(), writeChan: make(chan []byte, 10)}
	p.ActList.entries = map[int32]activityEntry{123: {ActivityID: 123, Type: 333, BeginTime: now.Add(-time.Hour).UnixMilli(), EndTime: now.Add(time.Hour).UnixMilli()}}
	p.GiEvents[GIEventPeak] = &giEvent{ActivityID: 123, Type: 333, Home: 1011, Location: 1011, Union: 7, Floor: 1, Group: 1, TMSeen: now, TMBallSeen: now, PowerKnown: true, PowerCur: 600, PowerMax: 1000, BallKnown: true}
	p.tmCache = tmCache{scope: "123/1/1/7/1011", act: 123, group: 1, floor: 1, lastMap: now, stamp: now, cities: map[int32]tmNode{1011: {ID: 1011, Owner: "7"}, 3101: {ID: 3101, Owner: "0"}, 3102: {ID: 3102, Owner: "8"}}}
	return p
}
func TestTMOrders(t *testing.T) {
	for _, a := range []string{"move", "guard", "fight", "fruit", "heal", "return"} {
		p := tmTestPlayer()
		if a == "move" || a == "guard" || a == "fight" {
			p.GiEvents[GIEventPeak].PowerCur = 1000
		}
		d := tmCmd{Scope: "123/1/1/7/1011", Action: a, Target: 3101, Owner: "0", Activity: 123, Count: 10}
		if a == "fight" {
			d.Target = 3102
			d.Owner = "8"
		}
		if a == "return" {
			d.Target = 1011
			d.Owner = "7"
			p.GiEvents[1].Location = 3101
		}
		if a == "heal" {
			p.GiEvents[1].BallCur = 200
		}
		if e := p.tmExecute(d); e != nil {
			t.Fatal(a, e)
		}
		n := 1
		if a == "fight" || a == "guard" {
			n = 2
		}
		if len(p.writeChan) != n {
			t.Fatal(a, len(p.writeChan))
		}
		if n == 2 {
			<-p.writeChan
			ok, _, b := pack.Unpack(<-p.writeChan)
			var x proto.GodIslandGameAutoAttackReqMsg
			if !ok || pb.Unmarshal(b, &x) != nil || x.GetOnlyNpc() != (a == "guard") || x.GetTargetId() != d.Target || x.GetActivityId() != 123 {
				t.Fatal("mode", a)
			}
		}
		if p.tmExecute(d) == nil {
			t.Fatal("repeat")
		}
	}
}
func TestTMGuards(t *testing.T) {
	p := tmTestPlayer()
	v := p.tmSnapshot(false)
	v.Power = v.Max
	d := tmCmd{Scope: v.scope(), Activity: 123, Action: "guard", Target: 3101, Owner: "0", Auto: true}
	if a, _ := tmDecide(v, 3101); a != "guard" {
		t.Fatal(a)
	}
	for i := 0; i < 10; i++ {
		x := v
		y := d
		switch i {
		case 0:
			x.MapTime -= 30000
		case 1:
			x.Moving = true
		case 2:
			x.Dead = true
		case 3:
			y.Owner = "9"
		case 4:
			y.Target = 1011
			y.Owner = "7"
			y.Auto = false
		case 5:
			y.Activity = 0
		case 6:
			y.Action = "fruit"
			y.Count = 81
			y.Auto = false
		case 7:
			y.Action = "fight"
		case 8:
			x.People = []tmPerson{{To: 3101, Side: "Chưa rõ"}}
		case 9:
			x.Ready = false
		}
		if tmValidate(x, y) == nil {
			t.Fatal(i)
		}
	}
	v.Location = 3101
	v.Power = 210
	if a, _ := tmDecide(v, 3101); a != "return" {
		t.Fatal(a)
	}
	v.Location = 1011
	v.Ball = 300
	if a, _ := tmDecide(v, 3101); a != "heal" {
		t.Fatal(a)
	}
}
func TestTMGeometry(t *testing.T) {
	var rows [][]any
	if json.Unmarshal(tmGeometry, &rows) != nil || len(rows) != 98 {
		t.Fatal("map")
	}
}
func TestTMStandingUnion(t *testing.T) {
	p := tmTestPlayer()
	e := p.GiEvents[GIEventPeak]
	now := time.Now()
	e.Roster = map[int32]giCityRow{3102: {Seen: now, Heads: []giHeadRec{{PID: 101}}}}
	for _, c := range []struct {
		dest     int32
		age      time.Duration
		expected string
	}{{3102, time.Second, "8"}, {3101, time.Second, "0"}, {3102, 4 * time.Minute, "0"}} {
		e.Routes = map[int64]giRouteRec{101: {To: c.dest, Arrival: now.Add(-c.age).UnixMilli(), Union: 8}}
		v := p.tmRead(now)
		if len(v.People) != 1 || v.People[0].Union != c.expected {
			t.Fatal(v.People)
		}
	}
}

func TestTMScopeIsolation(t *testing.T) {
	a, b := tmTestPlayer(), tmTestPlayer()
	b.GiEvents[GIEventPeak].Union = 17
	if b.tmSnapshot(false).MapTime != 0 {
		t.Fatal("stale map survived guild change")
	}
	v := a.tmSnapshot(false)
	d := tmCmd{Activity: v.Activity, Scope: v.scope(), Action: "fruit", Count: 1}
	if err := tmValidate(v, d); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		w := v
		switch i {
		case 0:
			w.Group++
		case 1:
			w.Floor++
		case 2:
			w.Home++
		case 3:
			w.Own = "17"
		case 4:
			w.Activity++
		case 5:
			d.Scope = ""
		}
		if tmValidate(w, d) == nil {
			t.Fatal(i)
		}
	}
	if err := b.tmExecute(d); err == nil || len(b.writeChan) != 0 {
		t.Fatal("cross battle order")
	}
	if a.tmSnapshot(false).MapTime == 0 {
		t.Fatal("other guild affected")
	}
}
