package tytd_go

import (
	"context"
	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
	"reflect"
	"strings"
	"testing"
	"tytd_go/internal/proto"
)

func sampleNode(b []byte, n int, v []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(b, protowire.Number(n), 2), v)
}
func TestPDMousePositions(t *testing.T) {
	var h []byte
	for _, i := range []int{0, 4, 4, 1, 2, 3, 6, 8} {
		n := sampleNode(nil, 1, []byte("100004=1"))
		n = pwVarintField(n, 3, 876)
		n = pwVarintField(n, 4, uint64(i))
		if i == 1 {
			n = pwVarintField(n, 8, 100)
		}
		if i == 2 {
			n = sampleNode(n, 6, []byte{8, 1})
		}
		if i == 3 {
			n = sampleNode(n, 7, []byte{8, 1})
		}
		h = sampleNode(h, 2, n)
	}
	if got := parseHomelandRewardPositions(sampleNode(nil, 1, h)); !reflect.DeepEqual(got, []int32{0, 4}) {
		t.Fatal(got)
	}
	if len(parseHomelandRewardPositions([]byte{10, 15, 3})) != 0 {
		t.Fatal("malformed")
	}
}
func TestPDHold(t *testing.T) {
	for _, auto := range []bool{true, false} {
		p := &Player{ctx: context.Background(), writeChan: make(chan []byte, 3), AutoEquipPower: auto}
		p.huyDoChatCay([]int32{1})
		if len(p.writeChan) > 0 || p.chopAllowed() {
			t.Fatal("unapproved")
		}
	}
	p := &Player{ctx: context.Background(), writeChan: make(chan []byte, 3), AutoEquipPower: true}
	p.pdResolve.Store(true)
	p.dealChopDrops([]chopEquipDrop{{ID: 7, EquipID: 123, FightValue: ""}})
	if len(p.writeChan) > 0 || !p.pdHeld.Load() {
		t.Fatal("missing power")
	}
}
func TestPDResult(t *testing.T) {
	p := &Player{}
	for _, a := range []struct {
		k    string
		b    []byte
		want string
	}{
		{SERVER_RANK_BATTLE_CHALLENGE, []byte{8, 0, 18, 2, 16, 1}, "Thắng"},
		{SERVER_RANK_BATTLE_CHALLENGE, []byte{8, 0, 18, 2, 16, 0}, "Thua"},
		{SERVER_RANK_BATTLE_CHALLENGE, []byte{8, 0}, "chưa rõ"},
		{SERVER_HOMELAND_DISPATCH, []byte{8, 0}, "chưa xác nhận"},
		{SERVER_BANG_NHANQUA_SOINOI, pwVarintField(nil, 1, 1623), "Chưa đủ"},
		{SERVER_TASK_GET_REWARD, []byte{8, 1}, "chưa mở"},
		{SERVER_TASK_GET_REWARD, nil, "Chưa có mã"},
	} {
		p.pdObserve(a.k, a.b)
		if !strings.Contains(strings.Join(p.pdSummary(), ";"), a.want) {
			t.Fatal(a.want)
		}
	}
}
func TestPDPrice(t *testing.T) {
	p := pdPolicy{}
	m := &proto.ActivityMallTempMsg{Id: pb.Int32(4), Price: pb.String("100000=0")}
	if !p.pdPack(m) {
		t.Fatal("free")
	}
	m.Param = pb.String("3|0")
	if p.pdPack(m) {
		t.Fatal("ad")
	}
	m.Param = nil
	m.RechargeId = pb.String("123")
	if p.pdPack(m) {
		t.Fatal("paid")
	}
	m.RechargeId = nil
	m.Price = pb.String("")
	if p.pdPack(m) {
		t.Fatal("empty")
	}
	m.Price = pb.String("100000=1")
	if p.pdPack(m) {
		t.Fatal("jade")
	}
	p.jade = true
	if !p.pdPack(m) || p.allows("other") {
		t.Fatal("override")
	}
}
