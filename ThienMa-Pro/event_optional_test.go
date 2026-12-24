package tytd_go

import (
	"context"
	"encoding/binary"
	pb "google.golang.org/protobuf/proto"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func hubGiftFixture() []*proto.ActivityMallConfig {
	return []*proto.ActivityMallConfig{{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(55), BuyLimit: pb.Int32(1), Price: pb.String("0"), Reward: pb.String("1=1;100001=1,99|100003=2;100000=5")}}}
}
func TestHubOptionalGiftOriginalIndices(t *testing.T) {
	_, k, c, a := hubFixture(t, 26)
	c.MallConfig = hubGiftFixture()
	opts := hubChoices(a)
	if len(opts.Pools) != 1 || len(opts.Free) != 0 {
		t.Fatal(opts)
	}
	g := opts.Pools[0]
	for _, bad := range []string{g.key + "/0.0", g.key + "/1", g.key + "/1.1", g.key + "/1.-1", "55/1.0"} {
		if _, e := g.request(k.ID, bad); e == nil {
			t.Fatal(bad)
		}
	}
	target := g.key + "/1.0"
	b, e := g.request(k.ID, target)
	if e != nil || hubNumber(tmFields(b), 1) != 123 {
		t.Fatal(e)
	}
	a.PlayerData = hubSub(nil, 1, hubBytes(tmFields(b), 2))
	if !g.ready(a.PlayerData) || len(hubChoices(a).Free) != 1 {
		t.Fatal("valid selection not recognized")
	}
	if g.ready(append(a.PlayerData, a.PlayerData...)) {
		t.Fatal("ambiguous selection")
	}
	c.MallConfig = append(c.MallConfig, hubGiftFixture()[0])
	if len(hubChoices(a).Pools) != 1 {
		t.Fatal("duplicate")
	}
	c.MallConfig[1].MallTempMsg.Price = pb.String("3|1")
	if x := hubChoices(a); len(x.Pools)+len(x.Free) != 0 {
		t.Fatal("ambiguous ad")
	}
	c.MallConfig = c.MallConfig[1:]
	if len(hubChoices(a).Pools) > 0 {
		t.Fatal("ad")
	}
	d := hubRequest{Event: k, IDs: []string{"a"}, Action: "selectGift", Target: target}
	if hubValid(d) {
		t.Fatal("confirm")
	}
	d.Confirm = true
	q := &hubQueue{}
	if e := q.add([]hubRequest{d}, map[string]int64{"a": 2}); e != nil || q.jobs[0].Request.Target != target {
		t.Fatal("queue target", e)
	}
	d.Action = "challenge"
	if hubValid(d) {
		t.Fatal("challenge")
	}
}
func TestHubOptionalGiftRecheck(t *testing.T) {
	for _, mode := range []string{"updated", "ok", "mismatch", "targets"} {
		t.Run(mode, func(t *testing.T) {
			p, k, c, a := hubFixture(t, 26)
			c.MallConfig = hubGiftFixture()
			g := hubChoices(a).Pools[0]
			d := hubRequest{Event: k, IDs: []string{"a"}, Action: "selectGift", Target: g.key + "/1.0", Confirm: true}
			if mode == "targets" {
				d.Action = "targets"
			}
			if mode == "updated" {
				c.MallConfig[0].MallTempMsg.Reward = pb.String("1=1;100003=9|100003=5;100000=5")
			}
			data, _ := pb.Marshal(&proto.RspGetActivityDetail{Activity: a})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { _, e := p.hubRun(ctx, d); done <- e }()
			for _, cmd := range []uint32{21003, 21014} {
				select {
				case frame := <-p.writeChan:
					if binary.BigEndian.Uint32(frame[6:10]) != cmd {
						t.Fatal(cmd)
					}
					if cmd == 21003 {
						p.hubDetail(data)
					} else {
						reply := hubBytes(tmFields(frame[18:]), 2)
						if mode == "mismatch" {
							reply = hubBody(1)
						}
						p.tmInbox("03f6", hubSub([]byte{8, 0}, 2, reply))
					}
				case <-ctx.Done():
					t.Fatal(cmd, "timeout")
				}
				if mode == "targets" || mode == "updated" {
					break
				}
			}
			select {
			case e := <-done:
				if (e == nil) != (mode == "ok" || mode == "targets") {
					t.Fatal(mode, e)
				}
				if mode == "targets" && len(p.hub.targets[k]) != 2 {
					t.Fatal("target count")
				}
			case <-ctx.Done():
				t.Fatal("timeout")
			}
			if len(p.writeChan) != 0 {
				t.Fatal("unexpected purchase")
			}
		})
	}
}
