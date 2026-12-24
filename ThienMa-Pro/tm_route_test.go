package tytd_go

import "testing"

func TestTMRoads(t *testing.T) {
	v := tmView{Cities: map[int32]tmNode{}, Location: 1011, Own: "7"}
	for id, edges := range tmRoads {
		v.Cities[id] = tmNode{Owner: "0"}
		for to, w := range edges {
			if w <= 0 || tmRoads[to][id] != w {
				t.Fatal(id, to)
			}
		}
	}
	v.Cities[1011] = tmNode{Owner: "7"}
	if len(tmRoads) != 98 {
		t.Fatal(len(tmRoads))
	}
	for id := range tmRoads {
		if len(tmPath(v, id, false, false)) == 0 {
			t.Fatal(id)
		}
	}
	for i := int32(0); i < 16; i++ {
		if tmRoads[1001+i][2002+i*2] == 0 {
			t.Fatal(i)
		}
	}
}
func TestTMRoundTrip(t *testing.T) {
	v := tmView{Ready: true, Known: true, MapTime: 1, Epoch: 1, Max: 100, Power: 100, Home: 1001, Location: 1001, Own: "7", BallKnown: true, Ball: 100, Cities: map[int32]tmNode{1001: {Owner: "7"}, 2001: {Owner: "0"}, 2002: {Owner: "7"}, 2101: {Owner: "0"}}}
	check := func(back bool, a string, n int32) {
		t.Helper()
		r := tmMission(v, 2101, false, back)
		if r.Action != a || r.Next != n {
			t.Fatal(r)
		}
	}
	check(false, "guard", 2001)
	v.AutoCity = 2001
	check(false, "move", 2001)
	v.AutoCity = 0
	v.People = []tmPerson{{To: 2001, Side: "Other"}}
	check(false, "", 0)
	v.People = nil
	v.Location = 2001
	check(false, "", 0)
	v.Power = 34
	check(false, "return", 1001)
	v.Moving = true
	check(true, "", 0)
	v.Location = 1001
	v.Moving = false
	check(true, "heal", 1001)
	v.Ball = 0
	v.Power = 35
	check(true, "", 0)
	v.Power = 36
	check(true, "guard", 2001)
	v.Power = 99
	check(false, "guard", 2001)
	v.Ball = 1
	check(false, "heal", 1001)
	v.Power = 100
	v.Cities[2001] = tmNode{Owner: "7"}
	check(true, "move", 2001)
	v.Location = 2001
	v.Power = 99
	check(false, "guard", 2101)
	v.Power = 100
	check(false, "guard", 2101)
	v.Cities[2101] = tmNode{Owner: "8"}
	check(false, "", 0)
	if tmMission(v, 2101, true, false).Action != "fight" {
		t.Fatal("pvp")
	}
	v.Friends = map[string]bool{"8": true}
	if tmMission(v, 2101, true, false).Action != "" {
		t.Fatal("ally")
	}
	v.Cities[2101] = tmNode{Owner: "7"}
	v.Location = 2101
	if !tmMission(v, 2101, false, false).Done {
		t.Fatal("finish")
	}
}
func TestTMExtras(t *testing.T) {
	f, a := tmExtra([]byte{32, 8, 34, 2, 9, 10, 112, 5})
	if !f["8"] || !f["9"] || !f["10"] || a != 5 {
		t.Fatal(f, a)
	}
}

func TestTMServerReject(t *testing.T) {
	p := tmTestPlayer()
	e := p.GiEvents[GIEventPeak]
	code, ok := tmOrderResult([]byte{8, 146, 53})
	if !ok || code != 6802 {
		t.Fatal(code)
	}
	p.tmAck(e, "move", code)
	p.tmAck(e, "guard", 0)
	if e.TMReject != 1 || e.TMReason == "" {
		t.Fatal(e.TMReject)
	}
}

func TestTMMinimumDeparture(t *testing.T) {
	p := tmTestPlayer()
	v := p.tmSnapshot(false)
	for _, a := range []string{"move", "guard", "fight"} {
		d := tmCmd{Scope: v.scope(), Activity: v.Activity, Action: a, Target: 3101, Owner: "0"}
		if a == "fight" {
			d.Target = 3102
			d.Owner = "8"
		}
		v.Max = 1000
		v.Power = 350
		if tmValidate(v, d) == nil {
			t.Fatal(a)
		}
		v.Power = 351
		if err := tmValidate(v, d); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTMPowerBoundary(t *testing.T) {
	for _, power := range []int64{349, 350, 351, 999, 1000} {
		v := tmView{Known: true, Power: power, Max: 1000}
		if v.aboveMin() != (power > 350) {
			t.Fatal(power)
		}
	}
}
