package tytd_go

import (
	"context"
	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func hubSub(b []byte, n int, part []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(b, protowire.Number(n), protowire.BytesType), part)
}
func TestHubRecallBoundTasks(t *testing.T) {
	p, k, c, a := hubFixture(t, 100)
	c.ConditionConfig = []*proto.ActivityConditionConfig{{ConditionId: pb.Int32(17), Param: []string{"3"}}}
	m := hubSub(nil, 4, []byte("bound"))
	for _, entry := range [][]byte{hubBody(17, 2, 0), hubBody(17, 5, 1), hubBody(18, 6, 0), hubBody(17, 4, 0), hubBody(17, 4, 0)} {
		m = hubSub(m, 3, entry)
	}
	if plan := hubRecallPlan(a, []tmField{{n: 2, b: m}}); len(plan) != 1 || plan[0].id != 17 || plan[0].open != "bound" {
		t.Fatal(plan)
	}
	if !p.hubSinglePeriod(k) {
		t.Fatal("unique")
	}
	other := p.ActList.entries[k.ID]
	other.ActivityID++
	p.ActList.entries[other.ActivityID] = other
	if _, e := p.hubRecall(context.Background(), k); e == nil || len(p.writeChan) > 0 {
		t.Fatal("ambiguous")
	}
}
func TestHubTylooOnlyFree(t *testing.T) {
	row := tmArg(tmArg(nil, 2, 4), 11, 3)
	cfg := hubSub(nil, 6, row)
	floor := tmArg(hubBody(4, 1), 2, 3)
	player := hubBody(5, 0, 200)
	f, c, _ := hubTylooPlan(cfg, hubSub(player, 4, floor))
	if f != 4 || c != 2 {
		t.Fatal(f, c)
	}
	b := tmFields(tylooReqExploreCeil(123, c, f))
	if len(b) != 4 || hubNumber(b, 3) != 0 || hubNumber(b, 4) != 4 {
		t.Fatal("item or floor")
	}
	for _, bad := range [][]byte{hubSub(floor, 3, hubBody(12, 1)), tmArg(tmArg(hubBody(4, 1), 2, 2), 2, 3), hubBody(99)} {
		if _, c, _ := hubTylooPlan(cfg, hubSub(player, 4, bad)); c != 0 {
			t.Fatal("bad cell", bad)
		}
	}
}
func TestHubArenaRankChanges(t *testing.T) {
	id := int64(9007199254740993)
	other := tmArg(tmArg(nil, 1, id), 2, 66)
	rows := []tmField{{n: 3, b: other}, {n: 3, b: other}, {n: 3, b: hubBody(5, 3)}, {n: 5, b: hubBody(2, 1)}}
	r := hubArenaTargets(rows, 5)
	if len(r) != 1 || r[0].ID != "arena/9007199254740993/66" {
		t.Fatal(r)
	}
	rows[0].b = tmArg(tmArg(nil, 1, id), 2, 67)
	if hubArenaTargets(rows[:1], 5)[0].ID == r[0].ID {
		t.Fatal("stale")
	}
}
func TestHubDailyGiftsAndSweep(t *testing.T) {
	p, k, c, a := hubFixture(t, 45)
	for i, cat := range []int32{0, 1, 2} {
		m := &proto.ActivityMallTempMsg{Id: pb.Int32(int32(i + 1)), Category: pb.Int32(cat), BuyLimit: pb.Int32(4), Reward: pb.String("1=1"), Price: pb.String("=0")}
		c.MallConfig = append(c.MallConfig, &proto.ActivityMallConfig{MallTempMsg: m})
	}
	a.MallBuyCountList = []*proto.ActivityMallBuyCountData{{MallId: pb.Int32(1), Count: pb.Int64(2)}}
	if opts := hubChoices(a); len(opts.Free) != 1 || opts.Counts[1] != 2 {
		t.Fatal(opts)
	}
	for _, id := range []int32{11, 12, 20001, 20001, 13} {
		typ := int32(55)
		if id == 13 {
			typ = 84
		}
		c.ConditionConfig = append(c.ConditionConfig, &proto.ActivityConditionConfig{Type: &typ, ConditionId: pb.Int32(id), Rewards: pb.String("x")})
	}
	s := hubTaskClaims(a)
	if len(s) != 3 || s[0].cmd != 21033 || s[1].cmd != 21045 || s[2].cmd != 21045 {
		t.Fatal(s)
	}
	p.rememberHubConfig(k, a)
	rows := map[hubKey]*hubEvent{}
	hubAdd(rows, p, "1", time.Now())
	if !rows[k].Missions || !rows[k].Welfare {
		t.Fatal(rows[k])
	}
	for _, v := range []int32{12, 13, 13, 0} {
		c.RankConfig = append(c.RankConfig, &proto.ActivityRankConfig{Type: pb.Int32(v), Rewards: pb.String("x")})
	}
	if ranks := hubRankKinds(a); len(ranks) != 2 || ranks[0] != 12 || ranks[1] != 13 {
		t.Fatal(ranks)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := p.hubRanks(ctx, k, a); e == nil || len(p.writeChan) > 0 {
		t.Fatal("not settle phase")
	}
}
func TestHubWaitAndCancel(t *testing.T) {
	p, k, _, _ := hubFixture(t, 18)
	p.hub.busy = true
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if _, ok := p.hubStart(ctx, hubRequest{Event: k, Action: "claim", scheduled: true}); ok || len(p.writeChan) > 0 || !p.hub.busy {
		t.Fatal("overlap")
	}
}

func TestHubGuildGiftsBySchema(t *testing.T) {
	for _, typ := range []int32{131, 186, 321, 345} {
		idField := 1
		if typ == 186 {
			idField = 2
		}
		id := int64(9007199254740999)
		row := tmArg(nil, idField, id)
		taken := tmArg(tmArg(nil, idField, 3), 3, 1)
		data := []tmField{{n: 2, b: row}, {n: 2, b: row}, {n: 2, b: taken}}
		if r := hubBlessed(typ, data); len(r) != 1 || r[0] != id {
			t.Fatal(typ, r)
		}
	}
}
func TestHubWelfarePayloads(t *testing.T) {
	for typ, gifts := range hubGifts {
		seen := map[int]bool{}
		for _, g := range gifts {
			if typ == 343 || g.code <= 0 || seen[g.code] || g.label == "" {
				t.Fatalf("gift %d %d", typ, g.code)
			}
			seen[g.code] = true
			q := tmFields(hubGiftBody(513, g))
			if hubNumber(q, 1) != 513 || (!g.all && len(q) != 1) || (g.all && (len(q) != 2 || q[1].n != 2 || q[1].i != 0)) {
				t.Fatal(typ, g, q)
			}
		}
	}
}
