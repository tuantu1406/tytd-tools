package tytd_go

import (
	pb "google.golang.org/protobuf/proto"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func TestPeakDynamicPrice(t *testing.T) {
	d := tmCmd{Scope: "9/3", Account: "2", Activity: 9}
	offers := []tmOffer{{ID: 8, Price: "100000=7", Reward: "100004=2|105342=18", Limit: 4, Left: 3}, {ID: 13, Price: "105343=400", Reward: "105342=12", Limit: 100, Left: 90}}
	jade, ess := tmPriceList(offers, "jade", d), tmPriceList(offers, "essence", d)
	if jade.Total != 21 || ess.Total != 36000 || len(jade.Lines) != 1 || jade.Lines[0].Gems != 18 {
		t.Fatal(jade, ess)
	}
	offers[0].Price = "100000=8"
	if tmPriceList(offers, "jade", d).Key == jade.Key {
		t.Fatal("price changed")
	}
	offers[0].Price = "100000=7"
	offers[0].Left = 2
	if tmPriceList(offers, "jade", d).Key == jade.Key {
		t.Fatal("stock changed")
	}
	for _, bad := range []string{"1105342=99", "105342=0", "105342=-1"} {
		offers[0].Reward = bad
		if tmAllowedOffer(offers[0], "jade") {
			t.Fatal(bad)
		}
	}
	for _, param := range []string{"3|1800", " 3|1"} {
		m := &proto.ActivityMallTempMsg{Id: pb.Int32(9), Param: pb.String(param), Price: pb.String("0")}
		if tmOfferOf(m, &giEvent{}).Free {
			t.Fatal("advert")
		}
	}
}
func TestPeakRefill(t *testing.T) {
	v := tmView{Known: true, BallKnown: true, Max: 1000, Power: 350, BallMax: 5000}
	for level, want := range map[int32]int64{0: 0, 36: 1, 50: 30, 75: 80, 100: 130} {
		if got := tmNeeded(v, level, 999); got != want {
			t.Fatal(level, got)
		}
	}
	v.Ball = 1
	if tmNeeded(v, 36, 99) != 0 {
		t.Fatal("use ball first")
	}
	v.BallMax = 5
	if tmNeeded(v, 100, 99) != 0 {
		t.Fatal("overflow")
	}
	v.BallMax = 5000
	if tmNeeded(v, 100, 2) != 2 {
		t.Fatal("stock")
	}
	v.Power = 351
	if !v.aboveMin() {
		t.Fatal("35.1 should depart")
	}
}
func TestPeakBallRefresh(t *testing.T) {
	p := tmTestPlayer()
	e := p.GiEvents[GIEventPeak]
	e.TMBallSeen = time.Now().Add(-time.Minute * 2)
	d := tmCmd{Activity: 123, Scope: p.tmSeat().scope()}
	ch := make(chan error, 1)
	go func() { ch <- p.tmFreshBall(e, d) }()
	select {
	case <-p.writeChan:
		p.GodIslandMu.Lock()
		e.TMBallSeen = time.Now()
		p.GodIslandMu.Unlock()
	case <-time.After(time.Second):
		t.Fatal("no sync")
	}
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
}

func TestPeakSpeedGate(t *testing.T) {
	params := map[string]string{"GODISLAND_SPEEDUP_COST": "100000=10", "GODISLAND_SPEEDUP_LIMIT": "10", "GODISLAND_SPEEDUP_MIN_TIME": "10", "GODISLAND_SPEEDUP_RATE": "500"}
	if !tmSpeedReady(params, 9, 10000) || tmSpeedReady(params, 10, 10001) || tmSpeedReady(params, 1, 9999) {
		t.Fatal("limits")
	}
	params["GODISLAND_SPEEDUP_COST"] = "100000=20"
	if tmSpeedReady(params, 1, 100000) {
		t.Fatal("changed price")
	}
}
func TestPeakThresholdOnRoute(t *testing.T) {
	v := tmView{Ready: true, Known: true, MapTime: 1, Epoch: 1, Max: 100, Power: 36, Home: 1001, Location: 1001, Own: "7", BallKnown: true, Ball: 20, Cities: map[int32]tmNode{1001: {Owner: "7"}, 2001: {Owner: "0"}}}
	if tmMissionAt(v, 2001, false, false, 36).Action != "guard" || tmMissionAt(v, 2001, false, false, 50).Action != "heal" {
		t.Fatal("level")
	}
	v.Power = 35
	if tmMissionAt(v, 2001, false, false, 36).Action != "heal" {
		t.Fatal("threshold")
	}
}
