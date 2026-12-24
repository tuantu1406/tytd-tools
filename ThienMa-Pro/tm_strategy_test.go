package tytd_go

import (
	"google.golang.org/protobuf/encoding/protowire"
	"testing"
	"time"
)

func TestTMStockLimited(t *testing.T) {
	p := tmTestPlayer()
	item := func(id int64, num string) []byte {
		data := protowire.AppendString(protowire.AppendTag(tmArg(nil, 1, id), 2, 2), num)
		return protowire.AppendBytes(protowire.AppendTag(nil, 1, 2), data)
	}
	p.tmReceive("012d", append(item(105342, "500"), item(123, "300")...))
	b := p.tmBag()
	if b[105342] != 500 || len(b) != 1 {
		t.Fatal(b)
	}
	p.tmReceive("012d", item(105342, "0"))
	if p.tmBag()[105342] != 0 || b[105342] != 500 {
		t.Fatal("stale")
	}
	if tmFields([]byte{255}) != nil {
		t.Fatal("invalid")
	}
}
func TestTMStrategyRules(t *testing.T) {
	p := tmTestPlayer()
	v := p.tmSnapshot(false)
	v.People = []tmPerson{{ID: "51", Union: "8", To: 3101}, {ID: "52", Union: "7", To: 3102}}
	if tmObjective(v, tmCmd{Action: "lead", Lead: "51"}) != 0 || tmObjective(v, tmCmd{Action: "lead", Lead: "52"}) != 3102 {
		t.Fatal("lead")
	}
	v.Friends = map[string]bool{"8": true}
	v.Reach = map[int32]bool{3101: true, 3102: true}
	if tmObjective(v, tmCmd{Action: "optimal"}) != 3101 {
		t.Fatal("allied city")
	}
	d := tmCmd{Scope: v.scope(), Activity: v.Activity, Action: "home"}
	if err := p.tmStrategy(d, true, nil); err != nil {
		t.Fatal(err)
	}
	if p.tmRead(time.Now()).Timers["route"] {
		t.Fatal("check started")
	}
	if err := p.tmStrategy(d, false, nil); err != nil {
		t.Fatal(err)
	}
	d.Action = "halt"
	if err := p.tmStrategy(d, false, nil); err != nil {
		t.Fatal(err)
	}
	if p.tmRead(time.Now()).Timers["route"] || len(p.writeChan) != 0 {
		t.Fatal("halt")
	}
}
func TestTMGiftsConsent(t *testing.T) {
	p := tmTestPlayer()
	for _, a := range []string{"donate", "useall"} {
		if _, err := p.tmGifts(tmCmd{Action: a}, p.GiEvents[GIEventPeak]); err == nil {
			t.Fatal(a)
		}
	}
	if len(p.writeChan) > 0 {
		t.Fatal("unexpected outbound")
	}
}
