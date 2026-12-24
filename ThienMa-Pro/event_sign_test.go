package tytd_go

import (
	pb "google.golang.org/protobuf/proto"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func TestHubSignFree(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, ictZone)
	cfg := &proto.ActivityCommonConfig{}
	for i := int32(7); i > 0; i-- {
		cfg.ConditionConfig = append(cfg.ConditionConfig, &proto.ActivityConditionConfig{ActivityId: pb.Int32(99), ConditionId: pb.Int32(i), Param: []string{string(rune('0' + i)), "0"}})
	}
	a := &proto.ActivityCommonData{ActivityId: pb.Int32(5), DetailConfig: &proto.ActivityDetailConfig{CommonConfig: cfg}}
	k := hubKey{ID: 5, Type: 99, Start: now.UnixMilli()}
	for i := 0; i < 7; i++ {
		id, _, err := hubSignPlan(k, a, now.AddDate(0, 0, i))
		if err != nil || int(id) != i+1 {
			t.Fatal(i, id, err)
		}
		cmd, b := hubSignFrame(k, id)
		if cmd != 209901 || len(tmFields(b)) != 3 || hubNumber(tmFields(b), 3) != 0 {
			t.Fatal("repair")
		}
	}
	a.ConditionDataList = []*proto.ActivityConditionData{{ConditionId: pb.Int32(1), IsGetReward: pb.Bool(true)}}
	if id, _, _ := hubSignPlan(k, a, now); id != 0 {
		t.Fatal("already claimed")
	}
	k.Type = 107
	id, _, err := hubSignPlan(k, a, now)
	if err != nil || id != 2 {
		t.Fatal(id, err)
	}
	cmd, b := hubSignFrame(k, id)
	if cmd != 210701 || hubNumber(tmFields(b), 3) != 1 {
		t.Fatal("not normal")
	}
	a.PlayerData = tmArg(nil, 3, now.UnixMilli())
	if id, _, _ := hubSignPlan(k, a, now); id != 0 {
		t.Fatal("repeat")
	}
}

func TestHubTicketBalance(t *testing.T) {
	p := tmTestPlayer()
	c := &proto.ActivityParamConfig{Param: pb.String("LUCKYDRAW_ITEM_ID"), Value: pb.String("1234")}
	a := &proto.ActivityCommonData{DetailConfig: &proto.ActivityDetailConfig{CommonConfig: &proto.ActivityCommonConfig{ParamConfig: []*proto.ActivityParamConfig{c}}}}
	if _, _, ok := p.hubTickets(a); ok {
		t.Fatal("unknown inventory")
	}
	p.tmStock.eventItems = map[int]int64{1234: 11, 100000: 50}
	if id, n, ok := p.hubTickets(a); !ok || n != 11 || id != 1234 {
		t.Fatal(id, n, ok)
	}
	c.Value = pb.String("100000")
	if _, _, ok := p.hubTickets(a); ok {
		t.Fatal("currency")
	}
}

func TestHubFundAndTicketSync(t *testing.T) {
	k := hubKey{ID: 50, Type: 18}
	if len(tmFields(hubFundFrame(k))) != 1 {
		t.Fatal("fund type must be absent")
	}
	k.Type = 21
	if hubNumber(tmFields(hubFundFrame(k)), 2) != 43 {
		t.Fatal("xy fund")
	}
	cfg := &proto.ActivityCommonConfig{}
	a := &proto.ActivityCommonData{DetailConfig: &proto.ActivityDetailConfig{CommonConfig: cfg}}
	for _, id := range []int32{43, 19} {
		cfg.ConditionConfig = append(cfg.ConditionConfig, &proto.ActivityConditionConfig{ConditionId: pb.Int32(id), Type: pb.Int32(id), Param: []string{"3"}})
		a.ConditionDataList = append(a.ConditionDataList, &proto.ActivityConditionData{ConditionId: pb.Int32(id), Value: pb.String("3")})
	}
	if r, _, n := hubFundProgress(k, a); r != 1 || n != 1 {
		t.Fatal("sign days in fund", r, n)
	}
	k.Type = 18
	if r, _, n := hubFundProgress(k, a); r != 2 || n != 2 {
		t.Fatal(r, n)
	}
	cfg.ParamConfig = []*proto.ActivityParamConfig{{Param: pb.String("LUCKYDRAW_ITEM_ID"), Value: pb.String("100037")}}
	p := tmTestPlayer()
	if _, _, ok := p.hubTickets(a); ok {
		t.Fatal("before sync")
	}
	p.tmStock.eventItems = map[int]int64{123: 1}
	if _, n, ok := p.hubTickets(a); n != 0 || !ok {
		t.Fatal("after sync", n, ok)
	}
}

func TestHubLoginSignInOrder(t *testing.T) {
	_, k, c, a := hubFixture(t, 13)
	for i, id := range []int32{109, 4, 28} {
		c.ConditionConfig = append(c.ConditionConfig, &proto.ActivityConditionConfig{ConditionId: pb.Int32(id), Param: []string{string(rune('1' + i))}, Rewards: pb.String("1=1")})
		a.ConditionDataList = append(a.ConditionDataList, &proto.ActivityConditionData{ConditionId: pb.Int32(id), Value: pb.String("2")})
	}
	now := time.Now()
	id, _, e := hubSignPlan(k, a, now)
	if id != 4 || e != nil {
		t.Fatal(id, e)
	}
	cmd, b := hubSignFrame(k, id)
	if cmd != 21004 || hubNumber(tmFields(b), 1) != int64(k.ID) || hubNumber(tmFields(b), 2) != 4 || len(tmFields(b)) != 2 {
		t.Fatal(cmd)
	}
	a.ConditionDataList[1].IsGetReward = pb.Bool(true)
	if id, _, _ := hubSignPlan(k, a, now); id != 0 {
		t.Fatal("duplicate claim")
	}
	a.ConditionDataList[2].Value = pb.String("9")
	if id, _, _ := hubSignPlan(k, a, now); id != 28 {
		t.Fatal("clamp")
	}
	a.ConditionDataList[2].Value = pb.String("bad")
	if id, _, err := hubSignPlan(k, a, now); id > 0 || err == nil {
		t.Fatal("invalid progress")
	}
	a.ConditionDataList[2].Value = pb.String("3")
	a.ConditionDataList = append(a.ConditionDataList, a.ConditionDataList[2])
	if id, _, _ := hubSignPlan(k, a, now); id != 0 {
		t.Fatal("ambiguous data")
	}
}
