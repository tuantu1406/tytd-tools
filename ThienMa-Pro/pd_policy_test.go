package tytd_go

import (
	"testing"
	"time"
	"tytd_go/internal/model"
)

func TestPDHours(t *testing.T) {
	v, e := pdParseHours("8:00-09:30, 22:00-01:00,12:00-13:00", 3)
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct {
		h, m int
		ok   bool
	}{{0, 59, true}, {1, 0, false}, {8, 0, true}, {9, 30, false}, {12, 10, true}, {22, 0, true}, {19, 0, false}} {
		if pdInHours(v, time.Date(2026, 1, 1, x.h, x.m, 0, 0, chuotScheduleZone())) != x.ok {
			t.Fatal(x)
		}
	}
	for _, bad := range []string{"25:01-06:00", "11:00-11:00", "x", "10:00-11:00,12:00-15:00"} {
		if _, err := pdParseHours(bad, 1); err == nil {
			t.Fatal(bad)
		}
	}
}
func TestPDRules(t *testing.T) {
	u := model.User{}
	p := &Player{}
	if err := pdPatch(&u, obj{"dao_bat": false, "uu": "bottle", "pd_mouse_hours": "9:00-11:00", "pd_chop_hours": "23:00-01:00"}); err != nil {
		t.Fatal(err)
	}
	pdApply(p, &u)
	r := p.policy()
	min := map[string]int{"peach": 1, "bottle": 2}
	o := map[string]int{"bottle": 1}
	if !r.pick(min, o, false) || len(min) != 1 || o["bottle"] != 0 || pdConfig(u)["dao_bat"] != false {
		t.Fatal(r)
	}
	for _, v := range []string{"", "100000=1", "100000=3|1=0", "?", "100000=-1"} {
		if r.allows(v) {
			t.Fatal(v)
		}
	}
	if !r.allows("0") || !r.allows("100000=0") {
		t.Fatal("free")
	}
	if pdPatch(&u, obj{"uu": "bad"}) == nil {
		t.Fatal("priority")
	}
}

func TestPDEventDays(t *testing.T) {
	var u model.User
	p := &Player{}
	if err := pdPatch(&u, obj{"pd_event_days": "17", "pd_week": "234", "sw_shop": false, "wy_tree": false, "ty_explore": true}); err != nil {
		t.Fatal(err)
	}
	pdApply(p, &u)
	if p.policy().days != "17" || u.PDWeek != "234" || p.pdOn("sw_shop") || p.pdOn("wy_tree") || !p.pdOn("ty_explore") || p.policy().donate {
		t.Fatal("event policy")
	}
	if pdPatch(&u, obj{"pd_event_days": "78"}) == nil {
		t.Fatal("invalid day")
	}
}
