package tytd_go

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestPeakDuelModules(t *testing.T) {
	// 1. Decode BackendGameTaskConfigResp (20809 -> 0329)
	mkTask := func(id, bigType, cType int32, desc, params, rwd string) []byte {
		var b []byte
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(id))
		b = protowire.AppendTag(b, 4, protowire.BytesType)
		b = protowire.AppendString(b, desc)
		b = protowire.AppendTag(b, 12, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(cType))
		b = protowire.AppendTag(b, 13, protowire.BytesType)
		b = protowire.AppendString(b, params)
		b = protowire.AppendTag(b, 14, protowire.BytesType)
		b = protowire.AppendString(b, rwd)
		b = protowire.AppendTag(b, 17, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(bigType))
		return b
	}
	var resp []byte
	resp = protowire.AppendTag(resp, 1, protowire.VarintType)
	resp = protowire.AppendVarint(resp, 0)
	resp = protowire.AppendTag(resp, 2, protowire.BytesType)
	resp = protowire.AppendBytes(resp, mkTask(65001, 65, 2, "Chặt cây 100 lần", "100|0|0", "105561=50"))
	resp = protowire.AppendTag(resp, 2, protowire.BytesType)
	resp = protowire.AppendBytes(resp, mkTask(65002, 65, 15, "Đấu Pháp 3 lần", "3|0", "105561=40"))
	resp = protowire.AppendTag(resp, 2, protowire.BytesType)
	resp = protowire.AppendBytes(resp, mkTask(66001, 66, 999, "Nạp tích lũy", "100", "105561=200"))

	ret, cfgs := parseBackendGameTaskConfigResp(resp)
	if ret != 0 || len(cfgs) != 3 {
		t.Fatalf("20809 parse failed: ret=%d len=%d", ret, len(cfgs))
	}
	if cfgs[0].Target != 100 || cfgs[1].Target != 3 {
		t.Fatalf("target parse mismatch: %+v", cfgs)
	}

	// 2. Diff catalog against progress -> verify exact remaining `need`
	cat := buildPeakDuelCatalogView(cfgs,
		map[int32]int64{65001: 40, 65002: 3, 66001: 0},
		map[int32]int32{65001: 0, 65002: 0, 66001: 0},
	)
	if cat.ReadyCount != 1 || cat.AutoCount != 1 {
		t.Fatalf("expected ready=1 auto=1, got ready=%d auto=%d", cat.ReadyCount, cat.AutoCount)
	}
	needs := peakDuelComputeModuleNeeds(cat)
	if needs["chop"] != 60 || needs["arena"] != 0 {
		t.Fatalf("expected chop=60 arena=0, got %+v", needs)
	}

	// 3. Smart Guess picks highest Heat
	best, ok := peakDuelPickSafestGuess([]PeakDuelGuessOption{
		{BattleID: 1, UnionID: 10, UnionName: "A", Heat: 1200},
		{BattleID: 1, UnionID: 20, UnionName: "B", Heat: 8900},
		{BattleID: 2, UnionID: 30, UnionName: "C", Heat: 4500},
	})
	if !ok || best.UnionID != 20 {
		t.Fatalf("expected safest guess UnionID=20, got %+v", best)
	}

	// 4. TopFeastTimeEnterResp parsing & 5-platform selector
	mkOwner := func(pid int64) []byte {
		var b []byte
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(pid))
		return b
	}
	mkPlat := func(pid int64, seated int32) []byte {
		var b []byte
		b = protowire.AppendTag(b, 1, protowire.BytesType)
		b = protowire.AppendBytes(b, mkOwner(pid))
		b = protowire.AppendTag(b, 3, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(seated))
		return b
	}
	var scene []byte
	scene = protowire.AppendTag(scene, 2, protowire.BytesType)
	scene = protowire.AppendBytes(scene, mkPlat(101, 5))
	scene = protowire.AppendTag(scene, 2, protowire.BytesType)
	scene = protowire.AppendBytes(scene, mkPlat(102, 1))
	scene = protowire.AppendTag(scene, 2, protowire.BytesType)
	scene = protowire.AppendBytes(scene, mkPlat(103, 0))
	scene = protowire.AppendTag(scene, 9, protowire.VarintType)
	scene = protowire.AppendVarint(scene, 102) // already applied to 102

	var feastResp []byte
	feastResp = protowire.AppendTag(feastResp, 1, protowire.VarintType)
	feastResp = protowire.AppendVarint(feastResp, 0)
	feastResp = protowire.AppendTag(feastResp, 2, protowire.BytesType)
	feastResp = protowire.AppendBytes(feastResp, scene)

	fret, sc := parseTopFeastEnterResp(feastResp)
	if fret != 0 || len(sc.Platforms) != 3 || !sc.AppliedOwnerIDs[102] {
		t.Fatalf("TopFeast parse mismatch: ret=%d sc=%+v", fret, sc)
	}
	targets := selectTopFeastApplyTargets(sc, 5)
	if len(targets) != 2 || targets[0] != 103 || targets[1] != 101 {
		t.Fatalf("expected apply order [103, 101], got %+v", targets)
	}
}
