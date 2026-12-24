package tytd_go

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestHubBoards(t *testing.T) {
	now := time.Now()
	for _, typ := range []int32{131, 321} {
		k := hubKey{ID: 123, Type: typ}
		power, trap := 6, 9
		if typ == 321 {
			power, trap = 4, 13
		}
		player := tmArg(nil, power, 7)
		fields := []tmField{{n: 2, b: player}}
		if n, msg, e := hubBoardCheck(k, fields, now); n != 7 || msg != "" || e != nil {
			t.Fatal(typ, n, msg, e)
		}
		for _, end := range []int64{now.Unix() + 60, now.UnixMilli() + 15000} {
			if n, _, _ := hubBoardCheck(k, []tmField{{n: 2, b: tmArg(player, trap, end)}}, now); n != 0 {
				t.Fatal("trap", typ)
			}
		}
		if typ == 321 {
			fields = append(fields, tmField{n: 12, i: 1})
		} else {
			fields = append(fields, tmField{n: 4, b: []byte{8, 1}})
		}
		if n, _, _ := hubBoardCheck(k, fields, now); n != 0 {
			t.Fatal("pending", typ)
		}
		if n, _, _ := hubBoardCheck(k, []tmField{{n: 2, b: tmArg(nil, power, 0)}}, now); n != 0 {
			t.Fatal("empty", typ)
		}
	}
	f := []tmField{{n: 11, i: 555}, {n: 2, b: tmArg(nil, 4, 60)}}
	if _, _, e := hubBoardCheck(hubKey{ID: 123, Type: 321}, f, now); e == nil {
		t.Fatal("different period")
	}
}
func TestHubBoardRollWire(t *testing.T) {
	for _, typ := range []int32{131, 321} {
		p, k, _, _ := hubFixture(t, typ)
		base, power := 213100, 6
		if typ == 321 {
			base, power = 232100, 4
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		done := make(chan error, 1)
		go func() {
			for i := 1; i <= 3; i++ {
				select {
				case <-ctx.Done():
					done <- ctx.Err()
					return
				case frame := <-p.writeChan:
					if len(frame) < 18 || int(binary.BigEndian.Uint32(frame[6:10])) != base+i {
						done <- fmt.Errorf("wrong request %d", i)
						return
					}
					f := tmFields(frame[18:])
					if len(f) != 1 || hubNumber(f, 1) != int64(k.ID) {
						done <- fmt.Errorf("special die or wrong period")
						return
					}
					reply := []byte{8, 0}
					if i == 2 {
						reply = hubSub(reply, 2, tmArg(nil, power, 1))
					}
					p.tmInbox(fmt.Sprintf("%04x", (base+i)%100000), reply)
				}
			}
			done <- nil
		}()
		_, err := p.hubRoll(ctx, k)
		e := <-done
		cancel()
		if err != nil || e != nil || len(p.writeChan) != 0 {
			t.Fatal(typ, e, err)
		}
	}
}
func TestHubRescueAndGroups(t *testing.T) {
	now := time.Now()
	trap := func(id, until int64) tmField { return tmField{n: 2, b: tmArg(tmArg(nil, 1, id), 4, until)} }
	ids := hubTrapped([]tmField{trap(1, now.Unix()+30), trap(2, now.UnixMilli()+5000), trap(2, now.Unix()+20), trap(4, now.Unix()-30)}, 1, now)
	if len(ids) != 1 || ids[0] != 2 {
		t.Fatal(ids)
	}
	p, k, _, _ := hubFixture(t, 175)
	p.hub.warGroup = 9007199254740993
	g := p.hubWarGroup(k)
	if g != 9007199254740993 {
		t.Fatal("group")
	}
	if _, e := p.hubWarStep(context.Background(), k, g, 217544, hubBody(k.ID, 1)); e == nil || len(p.writeChan) > 0 {
		t.Fatal("activityId as groupId")
	}
	p.hub.warGroup++
	if _, e := p.hubWarStep(context.Background(), k, g, 217544, tmArg(nil, 1, g)); e == nil || len(p.writeChan) > 0 {
		t.Fatal("stale group")
	}
	seen := map[int64]bool{}
	rows := []tmField{{n: 2, b: hubBody(19, 0, 0)}, {n: 2, b: hubBody(13, 5, 1)}, {n: 2, b: hubBody(19, 6, 0)}}
	if x := hubWarTasks(rows, seen); len(x) != 1 || x[0] != 19 || len(hubWarTasks(rows, seen)) != 0 {
		t.Fatal(x)
	}
}

func TestHubWarChests(t *testing.T) {
	for _, mode := range []string{"ok", "stale", "empty", "denied"} {
		t.Run(mode, func(t *testing.T) {
			p, k, _, _ := hubFixture(t, 175)
			const gid int64 = 9007199254740993
			p.hub.warGroup = gid
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { _, e := p.hubWar(ctx, k, 217534); done <- e }()
			for _, cmd := range []uint32{217501, 217532, 217534} {
				select {
				case b := <-p.writeChan:
					if binary.BigEndian.Uint32(b[6:10]) != cmd {
						t.Fatal(cmd)
					}
					f := tmFields(b[18:])
					if hubNumber(f, 1) != gid {
						t.Fatal("wrong group")
					}
					reply := []byte{8, 0}
					switch cmd {
					case 217501:
						reply = tmArg(reply, 2, 100)
					case 217532:
						if mode != "empty" {
							for _, id := range []int64{40, 40, 0, -1, 1 << 33, 42} {
								reply = hubSub(reply, 2, tmArg(tmArg(tmArg(nil, 2, 77), 3, id), 5, 111))
							}
						}
						if mode == "stale" {
							p.hub.mu.Lock()
							p.hub.warGroup++
							p.hub.mu.Unlock()
						}
					case 217534:
						if len(f) != 3 || f[1].n != 2 || f[1].i != 40 || f[2].n != 2 || f[2].i != 42 {
							t.Fatal("wrong idList")
						}
						if mode == "denied" {
							reply = []byte{8, 1}
						}
					}
					p.tmInbox(fmt.Sprintf("%04x", cmd%100000), reply)
				case <-ctx.Done():
					t.Fatal(cmd)
				}
				if cmd == 217532 && (mode == "stale" || mode == "empty") {
					break
				}
			}
			select {
			case err := <-done:
				if (err == nil) != (mode == "ok" || mode == "empty") {
					t.Fatal(mode, err)
				}
			case <-ctx.Done():
				t.Fatal("timeout")
			}
			if len(p.writeChan) != 0 {
				t.Fatal("unexpected command")
			}
		})
	}
}

func TestHubBoardRollLoopStopsOnTrap(t *testing.T) {
	now := time.Now()
	p := tmTestPlayer()
	k := hubKey{ID: 3210, Type: 321, Start: now.Add(-time.Hour).UnixMilli(), End: now.Add(time.Hour).UnixMilli()}
	p.ActList.entries = map[int32]activityEntry{k.ID: {ActivityID: k.ID, Type: k.Type, BeginTime: k.Start, EndTime: k.End}}
	go func() {
		// 232101 (enter) -> 32101 = 0x7d65
		<-p.writeChan
		p.tmInbox("7d65", tmArg(tmArg(nil, 1, 0), 12, int64(k.ID)))
		// Step 1: 232102 (board ok, power=5) -> 0x7d66
		<-p.writeChan
		okBoard := hubSub(tmArg(tmArg(nil, 1, 0), 11, int64(k.ID)), 2, tmArg(nil, 4, 5))
		p.tmInbox("7d66", okBoard)
		// Step 1: 232103 (roll) -> 0x7d67
		<-p.writeChan
		p.tmInbox("7d67", tmArg(tmArg(nil, 1, 0), 6, int64(k.ID)))
		// Step 2: 232102 (trapped: field 13 = future unix ms) -> 0x7d66
		<-p.writeChan
		trapped := hubSub(tmArg(tmArg(nil, 1, 0), 11, int64(k.ID)), 2, tmArg(tmArg(nil, 4, 4), 13, now.Add(time.Minute).UnixMilli()))
		p.tmInbox("7d66", trapped)
	}()
	msg, err := p.hubRollLoop(context.Background(), k, 5)
	if err != nil || !strings.Contains(msg, "1 lượt") || !strings.Contains(msg, "mắc bẫy") {
		t.Fatalf("unexpected roll loop result: %q %v", msg, err)
	}
}

func TestHubXiLoopStopsWhenStalled(t *testing.T) {
	now := time.Now()
	p := tmTestPlayer()
	k := hubKey{ID: 3110, Type: 311, Start: now.Add(-time.Hour).UnixMilli(), End: now.Add(time.Hour).UnixMilli()}
	p.ActList.entries = map[int32]activityEntry{k.ID: {ActivityID: k.ID, Type: k.Type, BeginTime: k.Start, EndTime: k.End}}
	// 231116 -> 31116 = 0x798c, 231101 -> 31101 = 0x797d
	st1 := hubSub(tmArg(nil, 1, 0), 2, tmArg(nil, 1, 10))
	go func() {
		// Pre-fight 231116
		<-p.writeChan
		p.tmInbox("798c", st1)
		// Fight 231101
		<-p.writeChan
		p.tmInbox("797d", tmArg(nil, 1, 0))
		// Post-fight 231116 (same state -> stalled, must stop!)
		<-p.writeChan
		p.tmInbox("798c", st1)
	}()
	msg, err := p.hubXiLoop(context.Background(), k, 5)
	if err != nil || !strings.Contains(msg, "1 lượt") || !strings.Contains(msg, "tiến độ không đổi") {
		t.Fatalf("unexpected xi loop result: %q %v", msg, err)
	}
}

func TestHubTradeChainStopsWhenSailing(t *testing.T) {
	now := time.Now()
	p := tmTestPlayer()
	k := hubKey{ID: 1500, Type: 150, Start: now.Add(-time.Hour).UnixMilli(), End: now.Add(time.Hour).UnixMilli()}
	p.ActList.entries = map[int32]activityEntry{k.ID: {ActivityID: k.ID, Type: k.Type, BeginTime: k.Start, EndTime: k.End}}
	// 215000 -> 15000 = 0x3a98, 215001 -> 15001 = 0x3a99
	ship := tmArg(tmArg(nil, 1, 1001), 2, 1002) // source=1001, target=1002 (already sailing)
	pd := hubSub(nil, 1, ship)
	enterResp := hubSub(tmArg(nil, 1, 0), 2, pd)
	go func() {
		<-p.writeChan
		p.tmInbox("3a98", tmArg(nil, 1, 0))
		<-p.writeChan
		p.tmInbox("3a99", enterResp)
	}()
	msg, err := p.hubTradeChain(context.Background(), k, 3)
	if err != nil || !strings.Contains(msg, "Đang đi tới cảng") {
		t.Fatalf("unexpected trade chain result: %q %v", msg, err)
	}
}

