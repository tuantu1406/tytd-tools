package tytd_go

import (
	"testing"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

func ubTestStringField(b []byte, num protowire.Number, s string) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendString(b, s)
}

func ubTestBytesField(b []byte, num protowire.Number, v []byte) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, v)
}

func TestUnionBattleCalcPoints(t *testing.T) {
	cfg := &UBActivityConfig{
		PointParam:     []float64{10, 500, 1000}, // 10 + 0.5 * L^1.0
		PointRateParam: []float64{1000, 1200, 1500, 2000},
	}
	// killNum=0 -> rate=1.0, L=100 -> 10 + 50 = 60
	if got := ubCalcPoints(cfg, 100, 0); got != 60 {
		t.Fatalf("kill=0 L=100: want 60, got %.0f", got)
	}
	// killNum=3 -> rate=2.0, L=100 -> 60 * 2 = 120
	if got := ubCalcPoints(cfg, 100, 3); got != 120 {
		t.Fatalf("kill=3 L=100: want 120, got %.0f", got)
	}
	// killNum=10 (clamped to last rate=2.0)
	if got := ubCalcPoints(cfg, 100, 10); got != 120 {
		t.Fatalf("kill=10 L=100: want 120, got %.0f", got)
	}
}

func TestUnionBattlePickBestTarget(t *testing.T) {
	cfg := &UBActivityConfig{
		PointParam:     []float64{10, 1000, 1000},
		PointRateParam: []float64{1000, 1100, 1200, 1500, 2000},
		DebuffCutParam: []int32{10, 10, 15, 15, 20, 20},
	}

	// 1. High-multiplier phase (killNum=4, rate=2000): must pick HIGHEST realmsId among safe targets
	ciHigh := &UBChallengeInfo{
		MaxHP: 1000, CurHP: 900, Tired: 40, KillNum: 4, MyPower: 10000,
		Targets: []UBTarget{
			{PlayerID: 1, NickName: "WeakLow", RealmsID: 50, FightValue: 4000},
			{PlayerID: 2, NickName: "SafeHigh", RealmsID: 120, FightValue: 8000},   // <= 8500 safe!
			{PlayerID: 3, NickName: "BossTooBig", RealmsID: 200, FightValue: 18000}, // > 8500 risky!
		},
	}
	best, _ := ubPickBestTarget(cfg, ciHigh)
	if best.PlayerID != 2 {
		t.Fatalf("high-mult phase: want SafeHigh (id=2), got id=%d (%s)", best.PlayerID, best.NickName)
	}

	// 2. Early ramp-up phase (killNum=0, rate=1000): prefer super-safe (<=0.65*power) over barely-safe (0.82*power)
	ciEarly := &UBChallengeInfo{
		MaxHP: 1000, CurHP: 1000, Tired: 100, KillNum: 0, MyPower: 10000,
		Targets: []UBTarget{
			{PlayerID: 1, NickName: "SuperSafe", RealmsID: 80, FightValue: 5500},
			{PlayerID: 2, NickName: "BarelySafe", RealmsID: 110, FightValue: 8200},
			{PlayerID: 3, NickName: "TooStrong", RealmsID: 150, FightValue: 15000},
		},
	}
	best, _ = ubPickBestTarget(cfg, ciEarly)
	if best.PlayerID != 1 {
		t.Fatalf("early ramp phase: want SuperSafe (id=1), got id=%d (%s)", best.PlayerID, best.NickName)
	}

	// 3. All targets stronger than myPower: pick LOWEST FightValue for best survival chance
	ciAllStrong := &UBChallengeInfo{
		MaxHP: 1000, CurHP: 800, Tired: 50, KillNum: 2, MyPower: 10000,
		Targets: []UBTarget{
			{PlayerID: 1, NickName: "Whale", RealmsID: 200, FightValue: 50000},
			{PlayerID: 2, NickName: "LeastStrong", RealmsID: 110, FightValue: 11500},
			{PlayerID: 3, NickName: "Strong", RealmsID: 140, FightValue: 20000},
		},
	}
	best, _ = ubPickBestTarget(cfg, ciAllStrong)
	if best.PlayerID != 2 {
		t.Fatalf("all-strong phase: want LeastStrong (id=2), got id=%d (%s)", best.PlayerID, best.NickName)
	}
}

func TestUnionBattleClassifyGiftPacks(t *testing.T) {
	cfg := &UBActivityConfig{
		MallBuyCount: map[int32]int64{
			101: 0, // Free pack, 1 left
			102: 1, // Free pack, sold out
			103: 0, // AD pack (param[0]=3)
			104: 1, // Jade pack, limit=3 -> 2 left
			105: 0, // Cash pack -> must ignore
			106: 0, // Fund pack (param[2]=1) -> must ignore
			107: 0, // ShopType=37 exchange -> must ignore
		},
		MallCfgs: []*proto.ActivityMallConfig{
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(101), ShopType: pb.Int32(39), Price: pb.String("0"), Param: pb.String("0|0|0"), BuyLimit: pb.Int32(1)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(102), ShopType: pb.Int32(39), Price: pb.String("100000=0"), Param: pb.String("0|0|0"), BuyLimit: pb.Int32(1)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(103), ShopType: pb.Int32(39), Price: pb.String("0"), Param: pb.String("3|0|0"), BuyLimit: pb.Int32(1)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(104), ShopType: pb.Int32(39), Price: pb.String("100000=188"), Param: pb.String("0|0|0"), BuyLimit: pb.Int32(3)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(105), ShopType: pb.Int32(39), Price: pb.String("68"), Param: pb.String("0|0|0"), BuyLimit: pb.Int32(1)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(106), ShopType: pb.Int32(39), Price: pb.String("100000=688"), Param: pb.String("0|0|1"), BuyLimit: pb.Int32(1)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(107), ShopType: pb.Int32(37), Price: pb.String("105013=500"), Param: pb.String("0|0|0"), BuyLimit: pb.Int32(5)}},
		},
	}
	packs := ubClassifyGiftPacks(cfg)
	if len(packs) != 3 { // 101 (Free), 103 (AD), 104 (Jade)
		t.Fatalf("want 3 classified packs, got %d: %+v", len(packs), packs)
	}
	byID := map[int32]ubPackInfo{}
	for _, pk := range packs {
		byID[pk.MallID] = pk
	}
	if !byID[101].IsFree || byID[101].IsAD || byID[101].Remaining != 1 {
		t.Fatalf("pack 101 mismatch: %+v", byID[101])
	}
	if !byID[103].IsFree || !byID[103].IsAD {
		t.Fatalf("pack 103 mismatch: %+v", byID[103])
	}
	if !byID[104].IsJade || byID[104].JadeCost != 188 || byID[104].Remaining != 2 {
		t.Fatalf("pack 104 mismatch: %+v", byID[104])
	}
}

func TestUnionBattleWireDecode(t *testing.T) {
	// Build a minimal UnionBattleChallengeRsp with ret=0, playerInfo(score=550, energy=3, challengeInfo(tired=80, killNum=2, power="123456"))
	var targetRaw []byte
	targetRaw = pwVarintField(targetRaw, 1, 71001122)
	targetRaw = ubTestStringField(targetRaw, 2, "RivalA")
	targetRaw = pwVarintField(targetRaw, 3, 95)
	targetRaw = ubTestStringField(targetRaw, 4, "90000")

	var unionRaw []byte
	unionRaw = pwVarintField(unionRaw, 1, 20)
	unionRaw = ubTestBytesField(unionRaw, 3, targetRaw)

	var ciRaw []byte
	ciRaw = ubTestStringField(ciRaw, 1, "50000")
	ciRaw = pwVarintField(ciRaw, 2, 80)
	ciRaw = pwVarintField(ciRaw, 3, 2)
	ciRaw = ubTestBytesField(ciRaw, 4, unionRaw)
	ciRaw = ubTestStringField(ciRaw, 5, "123456")
	ciRaw = pwVarintField(ciRaw, 8, 0)

	var piRaw []byte
	piRaw = pwVarintField(piRaw, 1, 550)
	piRaw = pwVarintField(piRaw, 2, 7)
	piRaw = pwVarintField(piRaw, 3, 3)
	piRaw = ubTestBytesField(piRaw, 5, ciRaw)

	var rspRaw []byte
	rspRaw = pwVarintField(rspRaw, 1, 0)
	rspRaw = ubTestBytesField(rspRaw, 2, piRaw)

	ret, pi, _, _, roundEnded := ubParseCommonRsp(rspRaw)
	if ret != 0 || roundEnded || pi == nil {
		t.Fatalf("decode failed: ret=%d roundEnded=%v pi=%+v", ret, roundEnded, pi)
	}
	if pi.Score != 550 || pi.Rank != 7 || pi.Energy != 3 || pi.Challenge == nil {
		t.Fatalf("playerInfo mismatch: %+v", pi)
	}
	if pi.Challenge.Tired != 80 || pi.Challenge.KillNum != 2 || pi.Challenge.MyPower != 123456 {
		t.Fatalf("challengeInfo mismatch: %+v", pi.Challenge)
	}
	if len(pi.Challenge.Targets) != 1 || pi.Challenge.Targets[0].PlayerID != 71001122 || pi.Challenge.Targets[0].RealmsID != 95 {
		t.Fatalf("targets mismatch: %+v", pi.Challenge.Targets)
	}
}
