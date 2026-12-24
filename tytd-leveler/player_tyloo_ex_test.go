package tytd_go

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestTylooCellEventDecisions(t *testing.T) {
	extractVarint := func(b []byte, want protowire.Number) (uint64, bool) {
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if typ == protowire.VarintType {
				v, m := protowire.ConsumeVarint(b)
				b = b[m:]
				if num == want {
					return v, true
				}
			} else {
				m := protowire.ConsumeFieldValue(num, typ, b)
				b = b[m:]
			}
		}
		return 0, false
	}

	bag := []tylooTreasureItem{
		{ID: 101, Value: 500},
		{ID: 202, Value: 1800},
	}

	// 1. PvP against stronger enemy -> STILL attack/capture (monsterParam=0, uses maxSoulPower)
	pvpStrong := tylooBuildCellEventReq(345001, tylooEvPlayer, 0, 0, 90000, 50000, 0, bag)
	if mp, ok := extractVarint(pvpStrong, 4); !ok || mp != 0 {
		t.Fatalf("expected PvP attack (monsterParam=0) vs stronger enemy, got %d (ok=%v)", mp, ok)
	}

	// 2. PvP against weaker enemy -> monsterParam=0 (attack/capture)
	pvpWeak := tylooBuildCellEventReq(345001, tylooEvPlayer, 0, 0, 30000, 50000, 0, bag)
	if mp, ok := extractVarint(pvpWeak, 4); !ok || mp != 0 {
		t.Fatalf("expected PvP attack (monsterParam=0) vs weaker enemy, got %d (ok=%v)", mp, ok)
	}

	// 3. Monster stronger + passRate > 0 -> monsterParam=1 (skip) + playerBasePower
	monSkip := tylooBuildCellEventReq(345001, tylooEvMonster, 0, 80000, 0, 50000, 100, bag)
	if mp, ok := extractVarint(monSkip, 4); !ok || mp != 1 {
		t.Fatalf("expected Monster skip (monsterParam=1), got %d (ok=%v)", mp, ok)
	}
	if pwr, ok := extractVarint(monSkip, 5); !ok || pwr != 50000 {
		t.Fatalf("expected playerBasePower=50000, got %d", pwr)
	}

	// 4. Harmmer with fixTimes > 0 -> fixParam=0, treasureId=202 (highest value)
	forgeReq := tylooBuildCellEventReq(345001, tylooEvHarmmer, 2, 0, 0, 50000, 0, bag)
	if fp, ok := extractVarint(forgeReq, 2); !ok || fp != 0 {
		t.Fatalf("expected fixParam=0, got %d", fp)
	}
	if tid, ok := extractVarint(forgeReq, 3); !ok || tid != 202 {
		t.Fatalf("expected highest-value treasureId=202, got %d", tid)
	}

	// 5. Harmmer with fixTimes == 0 -> fixParam=1 (exit cleanly)
	forgeQuit := tylooBuildCellEventReq(345001, tylooEvHarmmer, 0, 0, 0, 50000, 0, bag)
	if fp, ok := extractVarint(forgeQuit, 2); !ok || fp != 1 {
		t.Fatalf("expected fixParam=1 to exit forge, got %d", fp)
	}
}

func TestTylooExploreNeverUsesStaminaItem(t *testing.T) {
	p := &Player{
		UID:       9999,
		Username:  "tyloo_no_item",
		Running:   true,
		ctx:       context.Background(),
		writeChan: make(chan []byte, 32),
	}
	now := time.Now().UnixMilli()
	setActivities(&p.ActList, activityEntry{ActivityID: 345001, Type: tylooActivityType, BeginTime: now - 1000, EndTime: now + 3600_000})

	usedItem := false
	go func() {
		for {
			select {
			case frame := <-p.writeChan:
				ft := frameFuncType(t, frame)
				switch ft {
				case TYLOO_USE_ITEM_CMD:
					usedItem = true
				case TYLOO_ENTER_MAP_CMD:
					// Return strength=0, curFloor=1
					var fi []byte
					fi = pwVarintField(fi, 1, 1)
					var pd []byte
					pd = pwVarintField(pd, 1, 0) // strength = 0
					pd = protowire.AppendTag(pd, 4, protowire.BytesType)
					pd = protowire.AppendBytes(pd, fi)
					var resp []byte
					resp = pwVarintField(resp, 1, 0)
					resp = protowire.AppendTag(resp, 2, protowire.BytesType)
					resp = protowire.AppendBytes(resp, pd)
					p.tylooDeliverFrame(SERVER_TYLOO_ENTER_MAP, resp)
				}
			case <-time.After(1500 * time.Millisecond):
				return
			}
		}
	}()

	_ = p.TylooExploreBatch()
	if usedItem {
		t.Fatalf("TylooExploreBatch MUST NOT send TYLOO_USE_ITEM_CMD (234505)!")
	}
}
