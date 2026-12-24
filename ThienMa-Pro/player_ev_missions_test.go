package tytd_go

import (
	"testing"
	"time"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

func TestBuildCondRewardArrBatchesGroupsByTypeAndEncodesProto(t *testing.T) {
	cfgs := []*proto.ActivityConditionConfig{
		{ConditionId: pb.Int32(10002), Type: pb.Int32(195)},
		{ConditionId: pb.Int32(10001), Type: pb.Int32(195)},
		{ConditionId: pb.Int32(10039), Type: pb.Int32(197)},
		{ConditionId: pb.Int32(10038), Type: pb.Int32(197)},
		{ConditionId: pb.Int32(10074), Type: pb.Int32(84)},  // union recharge -> 21045, excluded from 21022
		{ConditionId: pb.Int32(20001), Type: pb.Int32(195)}, // cid>=20000 -> 21045, excluded from 21022
	}
	batches := buildCondRewardArrBatches(9065915, cfgs)
	if len(batches) != 2 {
		t.Fatalf("expected 2 type-grouped batches (195 and 197), got %d", len(batches))
	}
	// Batch 0: type 195 sorted ascending (10001, 10002)
	if len(batches[0].ActivityDataList) != 2 ||
		batches[0].ActivityDataList[0].GetConditionId() != 10001 ||
		batches[0].ActivityDataList[1].GetConditionId() != 10002 {
		t.Fatalf("unexpected batch 0: %+v", batches[0].ActivityDataList)
	}
	// Batch 1: type 197 sorted ascending (10038, 10039)
	if len(batches[1].ActivityDataList) != 2 ||
		batches[1].ActivityDataList[0].GetConditionId() != 10038 ||
		batches[1].ActivityDataList[1].GetConditionId() != 10039 {
		t.Fatalf("unexpected batch 1: %+v", batches[1].ActivityDataList)
	}
	// Round-trip marshal/unmarshal check
	raw, err := pb.Marshal(batches[0])
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded proto.ReqGetActivityConditionRewardByArr
	if err := pb.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(decoded.GetActivityDataList()) != 2 || decoded.GetActivityDataList()[0].GetActivityId() != 9065915 {
		t.Fatalf("decoded mismatch: %+v", decoded.GetActivityDataList())
	}
}

func TestMonoTrapCoordinatorNoSpam(t *testing.T) {
	aid := int32(999131)
	now := time.Now()
	monoTrapCoord.mu.Lock()
	delete(monoTrapCoord.pending, aid)
	delete(monoTrapCoord.rescuedAt, aid)
	delete(monoTrapCoord.lastProbeAt, aid)
	monoTrapCoord.mu.Unlock()

	// 1. Shared probe gate: only 1 account per 60s can probe 213104
	if !monoTrapShouldProbe(aid, now) {
		t.Fatal("first account should be allowed to probe 213104")
	}
	if monoTrapShouldProbe(aid, now.Add(10*time.Second)) {
		t.Fatal("second account within 60s MUST NOT spam 213104")
	}
	if !monoTrapShouldProbe(aid, now.Add(61*time.Second)) {
		t.Fatal("probe should be allowed again after 60s")
	}

	// 2. Event-driven notify: bot account registers trapped UID -> teammate claims it once, self skipped, duplicate skipped
	monoTrapNotify(aid, 710072001)
	if selfGot := monoTrapTakePending(aid, 710072001, now); len(selfGot) != 0 {
		t.Fatalf("trapped account must not rescue itself: %v", selfGot)
	}
	if got := monoTrapTakePending(aid, 710072002, now); len(got) != 1 || got[0] != 710072001 {
		t.Fatalf("teammate should receive trapped UID 710072001, got %v", got)
	}
	if dup := monoTrapTakePending(aid, 710072003, now); len(dup) != 0 {
		t.Fatalf("third account must not duplicate rescue: %v", dup)
	}

	// 3. parseMonoTrappedIDs filters out self and expired traps
	var rowActive, rowExpired, rowSelf []byte
	rowActive = protowire.AppendTag(rowActive, 1, protowire.VarintType)
	rowActive = protowire.AppendVarint(rowActive, 710072010)
	rowActive = protowire.AppendTag(rowActive, 4, protowire.VarintType)
	rowActive = protowire.AppendVarint(rowActive, uint64(now.Add(5*time.Minute).UnixMilli()))

	rowExpired = protowire.AppendTag(rowExpired, 1, protowire.VarintType)
	rowExpired = protowire.AppendVarint(rowExpired, 710072011)
	rowExpired = protowire.AppendTag(rowExpired, 4, protowire.VarintType)
	rowExpired = protowire.AppendVarint(rowExpired, uint64(now.Add(-5*time.Minute).UnixMilli()))

	rowSelf = protowire.AppendTag(rowSelf, 1, protowire.VarintType)
	rowSelf = protowire.AppendVarint(rowSelf, 710072002)
	rowSelf = protowire.AppendTag(rowSelf, 4, protowire.VarintType)
	rowSelf = protowire.AppendVarint(rowSelf, uint64(now.Add(5*time.Minute).UnixMilli()))

	var raw []byte
	for _, r := range [][]byte{rowActive, rowExpired, rowSelf} {
		raw = protowire.AppendTag(raw, 2, protowire.BytesType)
		raw = protowire.AppendBytes(raw, r)
	}
	ids := parseMonoTrappedIDs(raw, 710072002, now.UnixMilli())
	if len(ids) != 1 || ids[0] != 710072010 {
		t.Fatalf("expected only active teammate 710072010, got %v", ids)
	}
}
