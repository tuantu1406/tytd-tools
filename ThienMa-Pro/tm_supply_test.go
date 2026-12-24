package tytd_go

import (
	pb "google.golang.org/protobuf/proto"
	"testing"
	"tytd_go/internal/proto"
)

func TestTMOfferSafety(t *testing.T) {
	e := &giEvent{MallBought: map[int32]int64{1: 1}}
	for _, tc := range []struct {
		price, param, recharge string
		free                   bool
	}{
		{"100000=0", "2|0|0", "", true}, {"0", "", "", true}, {"100000=0", "3|1800", "", false}, {"100000=388", "", "", false}, {"100000=688", "", "", false}, {"105343=1500", "", "", false}, {"100000=10|1=0", "", "", false}, {"0", "", "paid", false}, {"", "", "", false}} {
		m := &proto.ActivityMallTempMsg{Id: pb.Int32(1), BuyLimit: pb.Int32(2), Price: pb.String(tc.price), Param: pb.String(tc.param), RechargeId: pb.String(tc.recharge)}
		o := tmOfferOf(m, e)
		if o.Left != 1 || tmAllowedOffer(o, "free") != tc.free {
			t.Fatal(tc)
		}
	}
}
func TestTMCurrencyIsolation(t *testing.T) {
	o := tmOffer{ID: 1370000001, Price: "105343=1500", Reward: "105342=100", Limit: 100}
	if !tmAllowedOffer(o, "essence") || tmAllowedOffer(o, "free") || tmAllowedOffer(o, "jade") {
		t.Fatal(o)
	}
	o.Price = "105343=1501"
	if !tmAllowedOffer(o, "essence") {
		t.Fatal("dynamic rate")
	}
	o.Price = "105343=1501|100000=1"
	if tmAllowedOffer(o, "essence") {
		t.Fatal(o)
	}
}
