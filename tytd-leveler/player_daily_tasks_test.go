package tytd_go

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestDailyTaskHomelandSelf10DispatchAndRecallOnly(t *testing.T) {
	p := &Player{
		UID:       7777,
		Username:  "hl_self_test",
		Running:   true,
		ctx:       context.Background(),
		writeChan: make(chan []byte, 64),
	}

	var enterCalled, exploreCalled, leaveCalled bool
	var dispatchCount int
	go func() {
		for {
			select {
			case frame := <-p.writeChan:
				ft := strings.ToLower(frameFuncType(t, frame))
				switch ft {
				case strings.ToLower(S_HOMELAND_EXPLORE):
					exploreCalled = true
				case strings.ToLower(S_HOMELAND_ENTER):
					enterCalled = true
					// Build HomelandEnterResp{homeland(1): HomelandMsg{reward(2): HomelandRewardMsg{pos(4): 3}}}
					rw := pwVarintField(nil, 4, 3)
					hl := protowire.AppendTag(nil, 2, protowire.BytesType)
					hl = protowire.AppendBytes(hl, rw)
					resp := protowire.AppendTag(nil, 1, protowire.BytesType)
					resp = protowire.AppendBytes(resp, hl)
					p.clDeliver(SERVER_MY_HOMELAND_INFO, resp)
				case strings.ToLower(CHAYCHUOT_PHUCDIA_CMD):
					dispatchCount++
					p.clDeliver(SERVER_HOMELAND_DISPATCH, pwVarintField(nil, 1, 0))
				case strings.ToLower(DAILY_HOMELAND_LEAVE_CMD):
					leaveCalled = true
				}
			case <-time.After(8 * time.Second):
				return
			}
		}
	}()

	done := p.dailyTaskHomelandSelf10()
	time.Sleep(100 * time.Millisecond)

	if !enterCalled {
		t.Fatalf("expected S_HOMELAND_ENTER on self homeland")
	}
	if exploreCalled {
		t.Fatalf("MUST NOT call S_HOMELAND_EXPLORE during self-homeland daily task!")
	}
	if done != 10 {
		t.Fatalf("expected 10 dispatch+recall cycles, got %d", done)
	}
	if dispatchCount != 20 {
		t.Fatalf("expected 20 dispatch packets (10 send + 10 recall), got %d", dispatchCount)
	}
	if !leaveCalled {
		t.Fatalf("expected DAILY_HOMELAND_LEAVE_CMD after finishing")
	}
}
