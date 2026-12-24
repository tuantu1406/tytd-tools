package tytd_go

import (
	"testing"
	"tytd_go/internal/proto"
)

func TestPDHistory(t *testing.T) {
	b := pdBridge{logs: map[string][]string{}}
	for i := 0; i < 105; i++ {
		b.note("a", "demo")
	}
	if len(b.history("a", "100")["log"].([]string)) != 5 || b.history("a", "1")["moi"] != true || b.history("b", "")["cuoi"] != 0 {
		t.Fatal("cursor")
	}
}
func TestPDProgress(t *testing.T) {
	p := &Player{tasks: map[int32]*taskEntry{120001: {data: &proto.TaskDataTempMsg{}}}, taskSynced: true}
	p.pdChops.Store(7)
	d := pdProgress(p)
	if !d["synced"].(bool) || d["tasks"].([][3]string)[0][0] != "120001" || d["chops"] != int32(7) {
		t.Fatal(d)
	}
}
