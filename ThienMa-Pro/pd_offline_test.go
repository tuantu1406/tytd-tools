package tytd_go

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
	"tytd_go/internal/pack"
)

func TestPDOfflineEquip(t *testing.T) {
	p := &Player{ctx: context.Background(), writeChan: make(chan []byte, 4), AutoEquipPower: true}
	p.pdResolve.Store(true)
 p.setFightValue("100")
	p.dealChopDrops([]chopEquipDrop{{ID: 11, EquipID: 101, FightValue: "125"}, {ID: 12, EquipID: 102, FightValue: "90"}})
	if len(p.writeChan) != 2 || p.getFightValue() != "125" || p.equipUpgraded != 1 {
		t.Fatal("gear")
	}
	if !bytes.Equal(<-p.writeChan, pack.Pack(S_HUY_DO_CHAT_CAY, encodeDealEquipmentReq(dealEquipAndResolveOld, []int64{11}), p.UID)) {
		t.Fatal("wear")
	}
	if !bytes.Equal(<-p.writeChan, pack.Pack(S_HUY_DO_CHAT_CAY, encodeDealEquipmentReq(dealEquipResolve, []int64{12}), p.UID)) {
		t.Fatal("resolve")
	}
}
func TestPDOfflineItem(t *testing.T) {
	p := &Player{ctx: context.Background(), writeChan: make(chan []byte, 2)}
	if !strings.Contains(p.TylooUseItem(1), "chưa mở") || len(p.writeChan) > 0 {
		t.Fatal("closed")
	}
	p.ActList.entries = map[int32]activityEntry{1: {Type: tylooActivityType, ActivityID: 1, EndTime: time.Now().Add(time.Hour).UnixMilli()}}
	done := make(chan string, 1)
	go func() { done <- p.TylooUseItem(1) }()
	select {
	case <-p.writeChan:
		p.tylooDeliverFrame(SERVER_TYLOO_USE_ITEM, []byte{8, 0})
	case <-time.After(time.Second):
		t.Fatal("no item")
	}
	if !strings.Contains(<-done, "×1") {
		t.Fatal("result")
	}
}
