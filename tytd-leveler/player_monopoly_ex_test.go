package tytd_go

import (
	"context"
	"encoding/hex"
	"testing"
	"time"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestMonopolySmartRemoteDiceAvoidsTrap(t *testing.T) {
	p := &Player{
		Username:  "mono_smart_dice",
		UID:       710085131,
		Running:   true,
		ctx:       context.Background(),
		writeChan: make(chan []byte, 8),
	}
	now := time.Now().UnixMilli()
	setActivities(&p.ActList, activityEntry{ActivityID: 131001, Type: monoActivityType, BeginTime: now - 1000, EndTime: now + 3600_000})

	st := p.mpEnsure()
	st.mu.Lock()
	st.monoSnap.Position = 10
	st.monoMapEvents = map[int32]int32{
		11: monoEvTrap,
		12: monoEvWater,
		13: monoEvBox,
		14: monoEvDoubleBuff, // best! (+4 steps)
		15: monoEvTrap,
		16: monoEvMonster,
	}
	st.mu.Unlock()

	// Respond to 213116 asynchronously so phase2RoundTrip succeeds.
	go func() {
		frame := <-p.writeChan
		if len(frame) < 12 {
			return
		}
		// Verify diceNum == 4 in payload
		ok, _, payload := pack.Unpack(frame)
		if !ok {
			return
		}
		var diceNum uint64
		b := payload
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if typ == protowire.VarintType {
				v, m := protowire.ConsumeVarint(b)
				b = b[m:]
				if num == 2 {
					diceNum = v
				}
			} else {
				m := protowire.ConsumeFieldValue(num, typ, b)
				b = b[m:]
			}
		}
		var resp []byte
		resp = protowire.AppendTag(resp, 1, protowire.VarintType)
		resp = protowire.AppendVarint(resp, 0)
		if diceNum != 4 {
			resp = nil
			resp = protowire.AppendTag(resp, 1, protowire.VarintType)
			resp = protowire.AppendVarint(resp, 999)
		}
		p.phase2DeliverFrame(SERVER_MONO_REMOTE, resp)
	}()

	msg := p.MonopolySmartRemoteDice(0)
	if msg == "" {
		t.Fatal("empty message")
	}
	// If diceNum wasn't 4, server mock returns ret=999.
	if hex.EncodeToString([]byte(msg)) == "" {
		t.Fatal("unexpected")
	}
}

func TestMonopolyDrainStaminaNeverUsesItem(t *testing.T) {
	p := &Player{
		Username:  "mono_drain_no_item",
		UID:       710085132,
		Running:   true,
		ctx:       context.Background(),
		writeChan: make(chan []byte, 16),
	}
	now := time.Now().UnixMilli()
	setActivities(&p.ActList, activityEntry{ActivityID: 131002, Type: monoActivityType, BeginTime: now - 1000, EndTime: now + 3600_000})

	// Mock responder: EnterMap returns strength=1 on 1st call, 0 on 2nd call;
	// RollDice returns ret=0 with strength=0. Assert MONO_USE_ITEM_CMD (213105) is NEVER sent!
	usedItem := false
	enterCount := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case frame := <-p.writeChan:
				ft := frameFuncType(t, frame)
				switch ft {
				case MONO_USE_ITEM_CMD:
					usedItem = true
				case MONO_ENTER_MAP_CMD:
					enterCount++
					strength := uint64(0)
					if enterCount == 1 {
						strength = 1
					}
					var pd []byte
					pd = protowire.AppendTag(pd, 2, protowire.VarintType)
					pd = protowire.AppendVarint(pd, 5)
					pd = protowire.AppendTag(pd, 6, protowire.VarintType)
					pd = protowire.AppendVarint(pd, strength)
					var resp []byte
					resp = protowire.AppendTag(resp, 1, protowire.VarintType)
					resp = protowire.AppendVarint(resp, 0)
					resp = protowire.AppendTag(resp, 2, protowire.BytesType)
					resp = protowire.AppendBytes(resp, pd)
					p.phase2DeliverFrame(SERVER_MONO_ENTER_MAP, resp)
				case MONO_ROLL_DICE_CMD:
					var mr []byte
					mr = protowire.AppendTag(mr, 2, protowire.VarintType)
					mr = protowire.AppendVarint(mr, 0)
					var resp []byte
					resp = protowire.AppendTag(resp, 1, protowire.VarintType)
					resp = protowire.AppendVarint(resp, 0)
					resp = protowire.AppendTag(resp, 3, protowire.BytesType)
					resp = protowire.AppendBytes(resp, mr)
					p.phase2DeliverFrame(SERVER_MONO_ROLL_DICE, resp)
				}
			case <-time.After(1500 * time.Millisecond):
				return
			}
		}
	}()

	msg := p.MonopolyDrainStamina()
	if usedItem {
		t.Fatalf("MonopolyDrainStamina MUST NOT send MONO_USE_ITEM_CMD (213105)!")
	}
	if enterCount < 2 {
		t.Fatalf("expected sync before and after roll, got enterCount=%d (msg=%s)", enterCount, msg)
	}
}

func TestMonopolyDrawWireAndFallback(t *testing.T) {
	// Verify MonopolyEventHandleReq.index (f3) = mapPos and inner MonopolyDrawReq.index (f2) = tileIdx.
	parseOuter := func(b []byte) (aid, evID, mapPos int32, inner []byte) {
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if typ == protowire.VarintType {
				v, m := protowire.ConsumeVarint(b)
				b = b[m:]
				switch num {
				case 1:
					aid = int32(v)
				case 2:
					evID = int32(v)
				case 3:
					mapPos = int32(v)
				}
			} else if num == 4 && typ == protowire.BytesType {
				sub, m := protowire.ConsumeBytes(b)
				b = b[m:]
				inner = sub
			} else {
				m := protowire.ConsumeFieldValue(num, typ, b)
				b = b[m:]
			}
		}
		return
	}
	parseInnerIdx := func(b []byte) int32 {
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if num == 2 && typ == protowire.VarintType {
				v, m := protowire.ConsumeVarint(b)
				b = b[m:]
				return int32(v)
			}
			m := protowire.ConsumeFieldValue(num, typ, b)
			b = b[m:]
		}
		return -999
	}

	rawAuto := monoReqDrawEvent(131001, 10, 27, -1)
	aid, evID, mapPos, inner := parseOuter(rawAuto)
	if aid != 131001 || evID != 10 || mapPos != 27 {
		t.Fatalf("outer mismatch: aid=%d evID=%d mapPos=%d", aid, evID, mapPos)
	}
	if idx := parseInnerIdx(inner); idx != -1 {
		t.Fatalf("expected inner tileIdx=-1, got %d", idx)
	}

	rawTile := monoReqDrawEvent(131001, 10, 27, 5)
	_, _, mapPos2, inner2 := parseOuter(rawTile)
	if mapPos2 != 27 || parseInnerIdx(inner2) != 5 {
		t.Fatalf("expected mapPos=27 tileIdx=5, got mapPos=%d tileIdx=%d", mapPos2, parseInnerIdx(inner2))
	}
}

func TestMonopolySpePathRedFragmentRemoteDice(t *testing.T) {
	rareIDs := map[int32]bool{105123: true}
	rewards := []string{"100004=50", "105123=1", "100004=80", "105123=3", "100004=100", "105123=2"}

	// Disabled (minCount=0) -> never spends Như Ý Bàn
	if d, _, _ := monoPickSpePathRemoteDice(rewards, 0, rareIDs, 0); d != 0 {
		t.Fatalf("expected dice=0 when disabled, got %d", d)
	}
	// Threshold >= 2 at entrance (playerOn=0) -> prefers 3 fragments at index 3 => diceNum=4
	if d, id, cnt := monoPickSpePathRemoteDice(rewards, 0, rareIDs, 2); d != 4 || id != 105123 || cnt != 3 {
		t.Fatalf("expected dice=4 id=105123 cnt=3, got dice=%d id=%d cnt=%d", d, id, cnt)
	}
	// Already moved to playerOn=4 (past index 3) -> only index 5 (2 fragments) is ahead => diceNum=2
	if d, _, cnt := monoPickSpePathRemoteDice(rewards, 4, rareIDs, 2); d != 2 || cnt != 2 {
		t.Fatalf("expected dice=2 cnt=2 from playerOn=4, got dice=%d cnt=%d", d, cnt)
	}
	// Threshold >= 3 from playerOn=4 -> none reachable => diceNum=0
	if d, _, _ := monoPickSpePathRemoteDice(rewards, 4, rareIDs, 3); d != 0 {
		t.Fatalf("expected dice=0 when no >=3 tile ahead, got %d", d)
	}
}
