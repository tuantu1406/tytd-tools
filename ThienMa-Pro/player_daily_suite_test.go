package tytd_go

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestDailySuiteUnionShopPeachGoods(t *testing.T) {
	if len(unionShopPeachGoods) != 4 {
		t.Fatalf("expected 4 union shop peach goods, got %d", len(unionShopPeachGoods))
	}
	totPeach := 0
	for _, g := range unionShopPeachGoods {
		if g.GoodsID/10000000 != 23 {
			t.Fatalf("goods %d is not shopType 23 (Union Shop)", g.GoodsID)
		}
		if g.Peach <= 0 {
			t.Fatalf("goods %d has non-positive peach %d", g.GoodsID, g.Peach)
		}
		totPeach += g.Peach
	}
	if totPeach != 260 {
		t.Fatalf("expected 260 total peach/day from Union Shop, got %d", totPeach)
	}
}

func TestDailySuiteParsers(t *testing.T) {
	p := &Player{Username: "test_daily"}

	// InvadeDataMsg: f1=12 (curInvadeId), f3=3 (count)
	var inv []byte
	inv = protowire.AppendTag(inv, 1, protowire.VarintType)
	inv = protowire.AppendVarint(inv, 12)
	inv = protowire.AppendTag(inv, 3, protowire.VarintType)
	inv = protowire.AppendVarint(inv, 3)
	p.dailySuiteMergeInvadeSync(inv)

	// WildBossDataSync: f1={ f1=39 (passId), f2=2 (useRepeatTimes) }
	var wbInner, wbSync []byte
	wbInner = protowire.AppendTag(wbInner, 1, protowire.VarintType)
	wbInner = protowire.AppendVarint(wbInner, 39)
	wbInner = protowire.AppendTag(wbInner, 2, protowire.VarintType)
	wbInner = protowire.AppendVarint(wbInner, 2)
	wbSync = protowire.AppendTag(wbSync, 1, protowire.BytesType)
	wbSync = protowire.AppendBytes(wbSync, wbInner)
	p.dailySuiteMergeWildBossSync(wbSync)

	st := p.dailySuiteState()
	if !st.invadeLoaded || st.invadeID != 12 || st.invadeCount != 3 {
		t.Fatalf("unexpected invade state: %+v", st)
	}
	if !st.wildBossLoaded || st.wildBossPassID != 39 || st.wildBossRepeatUsed != 2 {
		t.Fatalf("unexpected wildboss state: %+v", st)
	}

	if got := extractPeachFromRewardStr("100004=220|100000=15"); got != 220 {
		t.Fatalf("expected 220 peach, got %d", got)
	}
}
