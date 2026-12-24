package tytd_go

import (
	"google.golang.org/protobuf/encoding/protowire"
	"testing"
	"time"
)

func TestTMResourceSwitch(t *testing.T) {
	p := tmTestPlayer()
	p.setResources(true)
	p.setResources(true)
	if p.resources.gen != 1 || p.resourceState()["on"] != true {
		t.Fatal("duplicate")
	}
	p.setResources(false)
	time.Sleep(1300 * time.Millisecond)
	if len(p.writeChan) != 0 || p.resourceState()["on"] != false {
		t.Fatal("stop")
	}
}
func TestTMResourceTasks(t *testing.T) {
	p := tmTestPlayer()
	if len(resourceTasks(0)) != 7 || resourceTasks(0)[2].body != nil {
		t.Fatal("guard")
	}
	data := func(n int64) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, 4, 2), tmArg(tmArg(nil, 1, 45), 2, n))
	}
	p.tmReceive("4652", data(0))
	b := tmFields(resourceTasks(p.resources.boss)[2].body)
	if len(b) != 2 || b[0].i != 45 || b[1].i != 1 {
		t.Fatal("career")
	}
	p.tmReceive("4652", data(1))
	if p.resources.boss != 0 {
		t.Fatal("used")
	}
}
