package tytd_go

import (
	"sync"
	"testing"
)

func TestTMSubmitCheckOnly(t *testing.T) {
	p := tmTestPlayer()
	v := p.tmSnapshot(false)
	d := tmCmd{Scope: v.scope(), Account: "1", Activity: v.Activity, Action: "heal", Target: v.Home, Owner: v.Own}
	p.GiEvents[GIEventPeak].BallCur = 10
	if err := p.tmSubmit(d, true); err != nil {
		t.Fatal(err)
	}
	if len(p.writeChan) != 0 || !p.tmCache.lastAction.IsZero() {
		t.Fatal("check must not send or throttle")
	}
}
func TestTMSerialPerUnit(t *testing.T) {
	p := tmTestPlayer()
	v := p.tmSnapshot(false)
	d := tmCmd{Scope: v.scope(), Activity: v.Activity, Action: "return", Target: v.Home, Owner: v.Own}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = p.tmExecute(d) }()
	}
	wg.Wait()
	if len(p.writeChan) != 1 {
		t.Fatal(len(p.writeChan))
	}
}
