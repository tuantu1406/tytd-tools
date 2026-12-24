package tytd_go

import (
	"context"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestSkyTradeChallengeListDecodeAndDrainNeverUsesItem(t *testing.T) {
	p := &Player{
		UID:       7777,
		Username:  "skytrade_test",
		Running:   true,
		ctx:       context.Background(),
		writeChan: make(chan []byte, 32),
	}
	now := time.Now().UnixMilli()
	setActivities(&p.ActList, activityEntry{ActivityID: 150001, Type: skyTradeActivityType, BeginTime: now - 1000, EndTime: now + 3600_000})

	// Build a mock SkyTradeChallengeListResp with 2 unions:
	//   - Union #100 (Defeated, rank 1)
	//   - Union #200 (Alive, rank 2, score 8800, name "ThienBang")
	// and free = 2 attempts.
	encodeUnion := func(uid int64, name string, rank int32, score int64, defeated bool) []byte {
		var base []byte
		base = pwVarintField(base, 1, uint64(uid))
		base = protowire.AppendTag(base, 3, protowire.BytesType)
		base = protowire.AppendString(base, name)
		base = pwVarintField(base, 4, 710085)
		base = pwVarintField(base, 5, uint64(score))
		var msg []byte
		msg = protowire.AppendTag(msg, 1, protowire.BytesType)
		msg = protowire.AppendBytes(msg, base)
		msg = pwVarintField(msg, 4, uint64(rank))
		if defeated {
			msg = pwVarintField(msg, 5, 1)
		}
		return msg
	}

	var listResp []byte
	listResp = pwVarintField(listResp, 1, 0)
	listResp = protowire.AppendTag(listResp, 2, protowire.BytesType)
	listResp = protowire.AppendBytes(listResp, encodeUnion(100, "DaHaBang", 1, 9900, true))
	listResp = protowire.AppendTag(listResp, 2, protowire.BytesType)
	listResp = protowire.AppendBytes(listResp, encodeUnion(200, "ThienBang", 2, 8800, false))
	listResp = pwVarintField(listResp, 3, 2) // 2 free challenges

	unions, free := decodeSkyTradeChallengeList(listResp)
	if len(unions) != 2 || free != 2 {
		t.Fatalf("decode mismatch: len=%d free=%d", len(unions), free)
	}
	// Alive union #200 must sort before defeated union #100!
	if unions[0].UnionID != 200 || unions[0].UnionName != "ThienBang" {
		t.Fatalf("expected alive union #200 first, got %+v", unions[0])
	}

	// Verify SkyTradeChallengeDrain with targetUnionID=200 sends 215007 and NEVER sends 215018!
	usedItem := false
	hits := 0
	go func() {
		for {
			select {
			case frame := <-p.writeChan:
				ft := frameFuncType(t, frame)
				switch ft {
				case SKY_TRADE_USE_ITEM_CMD:
					usedItem = true
				case SKY_TRADE_CHALLENGE_LIST_CMD:
					// Return 1 free attempt on first sync, 0 after
					var r []byte
					r = pwVarintField(r, 1, 0)
					r = protowire.AppendTag(r, 2, protowire.BytesType)
					r = protowire.AppendBytes(r, encodeUnion(200, "ThienBang", 2, 8800, false))
					if hits == 0 {
						r = pwVarintField(r, 3, 1)
					} else {
						r = pwVarintField(r, 3, 0)
					}
					p.stDeliver(SERVER_SKY_TRADE_CHALLENGE_LIST, r)
				case SKY_TRADE_CHALLENGE_INFO_CMD:
					hits++
					var r []byte
					r = pwVarintField(r, 1, 0)
					p.stDeliver(SERVER_SKY_TRADE_CHALLENGE_INFO, r)
				}
			case <-time.After(2500 * time.Millisecond):
				return
			}
		}
	}()

	msg := p.SkyTradeChallengeDrain(200)
	if usedItem {
		t.Fatalf("SkyTradeChallengeDrain MUST NOT send SKY_TRADE_USE_ITEM_CMD (215018)!")
	}
	if hits != 1 {
		t.Fatalf("expected 1 free challenge hit, got %d (msg=%s)", hits, msg)
	}
}
