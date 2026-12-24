package tytd_go

import (
	"context"
	"encoding/binary"
	pb "google.golang.org/protobuf/proto"
	"strings"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func TestHubH5Thresholds(t *testing.T) {
	for _, typ := range []int32{3, 31, 52, 27, 131, 55, 400, 85, 505} {
		c := &proto.ActivityConditionConfig{Type: pb.Int32(typ), Param: []string{"987"}}
		if !hubMet(c, &proto.ActivityConditionData{Value: pb.String("1")}) || hubMet(c, &proto.ActivityConditionData{Value: pb.String("0")}) {
			t.Fatal(typ)
		}
	}
	for _, r := range []struct {
		typ    int32
		params []string
		want   int64
		ok     bool
	}{
		{431, []string{"8", "2"}, 80002, true},
		{431, []string{"9223372036854775807", "3"}, 0, false},
		{431, []string{"-1", "2"}, 0, false},
		{171, []string{"300", "10"}, 10, true},
		{70, []string{"400"}, 0, false},
		{385, []string{"12"}, 12, true},
		{43, []string{"15", "8", "10"}, 15, true},
	} {
		c := &proto.ActivityConditionConfig{Type: &r.typ, Param: r.params}
		if got, ok := hubThreshold(c); got != r.want || ok != r.ok {
			t.Fatal(r, got, ok)
		}
	}
}
func TestHubWheelSources(t *testing.T) {
	_, _, c, a := hubFixture(t, 25)
	for i, v := range []string{"0", "1", "1", "1"} {
		id := int32(i + 1)
		reward := "1234=1|999=1"
		if i == 3 {
			reward = "12345=1"
		}
		c.ConditionConfig = append(c.ConditionConfig, &proto.ActivityConditionConfig{ConditionId: &id, Type: pb.Int32(55), Rewards: &reward})
		a.ConditionDataList = append(a.ConditionDataList, &proto.ActivityConditionData{ConditionId: &id, Value: pb.String(v), IsGetReward: pb.Bool(i == 2)})
	}
	for i, price := range []string{"0", "100000=2", "0"} {
		m := &proto.ActivityMallTempMsg{Id: pb.Int32(int32(i + 1)), BuyLimit: pb.Int32(1), Price: pb.String(price), Reward: pb.String("1234=1")}
		if i == 2 {
			m.Param = pb.String("3|1")
		}
		c.MallConfig = append(c.MallConfig, &proto.ActivityMallConfig{MallTempMsg: m})
	}
	if got := hubTicketSummary(a, hubChoices(a), 1234); got != " · Nguồn vé theo cấu hình · 1 mốc đủ điều kiện, 1 mốc chưa xác nhận, 1 gói 0đ" {
		t.Fatal(got)
	}
}
func TestHubDrawRespectsNewerInventory(t *testing.T) {
	p, k, c, a := hubFixture(t, 25)
	c.ParamConfig = []*proto.ActivityParamConfig{{Param: pb.String("LUCKYDRAW_ITEM_ID"), Value: pb.String("1122")}}
	p.tmStock.eventItems = map[int]int64{1122: 10}
	response, _ := pb.Marshal(&proto.RspGetActivityDetail{Activity: a})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-p.writeChan:
			p.hubDetail(response)
		}
		select {
		case <-ctx.Done():
			return
		case f := <-p.writeChan:
			if len(f) < 18 || binary.BigEndian.Uint32(f[6:10]) != 21013 {
				return
			}
			p.tmInbox("012d", hubSub(nil, 1, hubSub(hubBody(1122), 2, []byte("17"))))
			p.tmInbox("03f5", []byte{8, 1})
		}
	}()
	if _, e := p.hubDraw(ctx, k, 1); e == nil || p.tmStock.eventItems[1122] != 17 {
		t.Fatal("server update lost", e)
	}
}

func TestHubPersonalWindowAndShopTurns(t *testing.T) {
	p, k, c, a := hubFixture(t, 104)
	a.PlayerData = hubBody(k.ID, time.Now().Unix()-60)
	c.MallConfig = []*proto.ActivityMallConfig{{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(1), BuyLimit: pb.Int32(1), Price: pb.String("0"), Reward: pb.String("1=1")}}}
	msg, e := p.hubApplyCommon(context.Background(), hubRequest{Action: "free", Event: k}, a)
	if e != nil || !strings.Contains(msg, "hết hạn") || len(p.writeChan) > 0 {
		t.Fatal(msg, e)
	}
	a.PlayerData = hubBody(k.ID+1, time.Now().Unix()+60)
	if _, e = hubPersonalEnd(k, a); e == nil {
		t.Fatal("wrong personal period")
	}
	now := time.Date(2026, 12, 16, 23, 30, 0, 0, ictZone)
	f := []tmField{
		{n: 2, b: hubBody(5, 3, now.Unix()-500, now.Unix()+1800)},
		{n: 2, b: hubBody(7, 2, now.UnixMilli()+7200000, now.UnixMilli()+86400000)},
		{n: 2, b: hubBody(6, 1, now.Unix()+1800, now.Unix()+5400)},
		{n: 2, b: hubBody(4, 3, now.Unix()-20000, now.Unix())},
	}
	s, e := hubMagicTurns(f, now)
	if e != nil || s != "Vòng 5 · nhóm 3 · đến 00:00 17/12 · Vòng kế 6 mở 00:00 17/12" {
		t.Fatal(s, e)
	}
}
func TestHubConflictingFreePrices(t *testing.T) {
	_, _, c, a := hubFixture(t, 45)
	m := &proto.ActivityMallConfig{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(73), BuyLimit: pb.Int32(3), Price: pb.String("0"), Reward: pb.String("1=1")}}
	m2 := pb.Clone(m).(*proto.ActivityMallConfig)
	c.MallConfig = []*proto.ActivityMallConfig{m, m2}
	if len(hubChoices(a).Free) != 1 {
		t.Fatal("identical entries")
	}
	m2.MallTempMsg.Price = pb.String("100000=90")
	if len(hubChoices(a).Free) != 0 {
		t.Fatal("free and premium share a key")
	}
	c.MallConfig = []*proto.ActivityMallConfig{m}
	a.MallBuyCountList = []*proto.ActivityMallBuyCountData{{MallId: pb.Int32(73), Count: pb.Int64(1)}, {MallId: pb.Int32(73), Count: pb.Int64(0)}}
	if len(hubChoices(a).Free) != 0 {
		t.Fatal("inconsistent limits")
	}
}
