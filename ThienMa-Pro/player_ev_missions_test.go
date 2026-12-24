package tytd_go

import (
	"testing"
	"tytd_go/internal/proto"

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
