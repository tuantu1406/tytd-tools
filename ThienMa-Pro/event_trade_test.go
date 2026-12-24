package tytd_go

import (
	pb "google.golang.org/protobuf/proto"
	"testing"
	"tytd_go/internal/proto"
)

func TestHubTradeSpecialty(t *testing.T) {
	_, k, _, a := hubFixture(t, 150)
	cfg := &proto.SkyTradeConfigSync{ActivityId: pb.Int32(k.ID), PortConfig: []*proto.SkyTradePortConfig{{PortId: pb.Int32(10001), SpecialGoodId: pb.Int32(9)}}}
	a.DetailConfig.UniqueConfig, _ = pb.Marshal(cfg)
	if id, e := hubTradeAnchor(k, a, 10001); id != 9 || e != nil {
		t.Fatal(id, e)
	}
	if _, e := hubTradeAnchor(k, a, 10002); e == nil {
		t.Fatal("unknown port")
	}
	cfg.ActivityId = pb.Int32(k.ID + 1)
	a.DetailConfig.UniqueConfig, _ = pb.Marshal(cfg)
	if _, e := hubTradeAnchor(k, a, 10001); e == nil {
		t.Fatal("foreign configuration")
	}
}
func TestHubTradeStockAndBudget(t *testing.T) {
	g := func(id int32, cost, n int64) *proto.SkyTradeGoods {
		return &proto.SkyTradeGoods{GoodsId: pb.Int32(id), Price: pb.Int64(cost), Num: pb.Int64(n)}
	}
	market := func(id, special int32, goods ...*proto.SkyTradeGoods) *proto.SkyTradePortGoodsInfo {
		return &proto.SkyTradePortGoodsInfo{PortId: pb.Int32(id), RareGoodsId: pb.Int32(special), Goods: goods}
	}
	src := market(10001, 0, g(8, 3, 8), g(9, 7, 1))
	dst := market(10002, 9, g(8, 15, 20), g(9, 8, 12))
	other := market(10003, 8, g(8, 1000, 99), g(9, 14, 1))
	markets := []*proto.SkyTradePortGoodsInfo{src, dst, other}
	for _, funds := range []int64{0, 6, 7, 10, 12, 40, 200} {
		p := hubTradePlan(10001, funds, nil, markets, 9)
		if funds < 7 {
			if p.action != stWait {
				t.Fatal("unaffordable", funds, p)
			}
			continue
		}
		if p.action != stBuyMove || p.destPort != 10002 || len(p.buys) < 1 || p.buys[0].goodsID != 9 || p.buys[0].qty != 1 {
			t.Fatal(funds, p)
		}
		total := int64(0)
		for _, b := range p.buys {
			price, n, _ := stListing(src, b.goodsID)
			if b.qty > n || b.qty <= 0 {
				t.Fatal("stock")
			}
			total += price * b.qty
		}
		if total > funds || p.profit != 1+min(int64(8), (funds-7)/3)*12 {
			t.Fatal(funds, p)
		}
	}
	if src.GetGoods()[1].GetNum() != 1 || dst.GetRareGoodsId() != 9 {
		t.Fatal("mutated market")
	}
	p := hubTradePlan(10002, 0, []*proto.SkyTradeGoods{g(9, 7, 1)}, markets, 0)
	if p.action != stSellAt || p.profit != 1 {
		t.Fatal(p)
	}
}
