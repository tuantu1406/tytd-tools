package tytd_go

import (
	"testing"
	"tytd_go/internal/proto"

	pb "google.golang.org/protobuf/proto"
)

func TestMainTaskCatalogAndPick(t *testing.T) {
	if len(mainTaskCatalog) < 1000 {
		t.Fatalf("expected >=1000 main-line tasks, got %d", len(mainTaskCatalog))
	}
	def, ok := mainTaskCatalog[100004]
	if !ok || def.Cond != 70 || def.Target != 2 {
		t.Fatalf("unexpected task 100004: ok=%v def=%+v", ok, def)
	}

	p := &Player{
		Username:   "test_mt",
		taskSynced: true,
		tasks: map[int32]*taskEntry{
			100005: {
				data: &proto.TaskDataTempMsg{
					TaskId: pb.Int32(100005), // cond 2, target 5
					Value:  pb.String("5"),
					State:  pb.Int32(0),
				},
			},
			120001: { // union task -> must be ignored by pickActiveMainTask
				data: &proto.TaskDataTempMsg{
					TaskId: pb.Int32(120001),
					Value:  pb.String("100"),
					State:  pb.Int32(0),
				},
			},
		},
	}
	mt, found := p.pickActiveMainTask()
	if !found || mt.ID != 100005 || !mt.Done {
		t.Fatalf("expected completed main task 100005, got found=%v mt=%+v", found, mt)
	}
}
