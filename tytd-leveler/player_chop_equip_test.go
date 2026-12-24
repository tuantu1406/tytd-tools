package tytd_go

import (
	"context"
	"testing"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

func buildTestPlayerAttrMsg(fv string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, 10)
	b = protowire.AppendTag(b, 2, protowire.BytesType)
	b = protowire.AppendString(b, "999")
	b = protowire.AppendTag(b, 3, protowire.BytesType)
	b = protowire.AppendString(b, fv)
	return b
}

func buildTestUnDealEquip(id int64, equipID, quality, level int32, fv string) []byte {
	var eq []byte
	eq = protowire.AppendTag(eq, 1, protowire.VarintType)
	eq = protowire.AppendVarint(eq, uint64(id))
	eq = protowire.AppendTag(eq, 2, protowire.VarintType)
	eq = protowire.AppendVarint(eq, uint64(equipID))
	eq = protowire.AppendTag(eq, 3, protowire.VarintType)
	eq = protowire.AppendVarint(eq, uint64(quality))
	eq = protowire.AppendTag(eq, 4, protowire.VarintType)
	eq = protowire.AppendVarint(eq, uint64(level))

	var u []byte
	u = protowire.AppendTag(u, 1, protowire.BytesType)
	u = protowire.AppendBytes(u, eq)
	u = protowire.AppendTag(u, 3, protowire.BytesType)
	u = protowire.AppendString(u, fv)
	return u
}

func buildTestDreamResp(curFV string, drops [][]byte) []byte {
	var b []byte
	for _, u := range drops {
		var dr []byte
		dr = protowire.AppendTag(dr, 2, protowire.BytesType)
		dr = protowire.AppendBytes(dr, u)
		b = protowire.AppendTag(b, 2, protowire.BytesType)
		b = protowire.AppendBytes(b, dr)
	}
	if curFV != "" {
		b = protowire.AppendTag(b, 3, protowire.BytesType)
		b = protowire.AppendBytes(b, buildTestPlayerAttrMsg(curFV))
	}
	return b
}

func decodeDealReq(t *testing.T, frame []byte) (dealType int32, ids []int64) {
	t.Helper()
	ok, _, payload := pack.Unpack(frame)
	if !ok {
		t.Fatalf("failed to unpack frame")
	}
	b := payload
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			b = b[m:]
			if num == 1 {
				dealType = int32(v)
			} else if num == 2 {
				ids = append(ids, int64(v))
			}
		} else if num == 2 && typ == protowire.BytesType {
			pk, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			for len(pk) > 0 {
				v, pn := protowire.ConsumeVarint(pk)
				if pn < 0 {
					break
				}
				ids = append(ids, int64(v))
				pk = pk[pn:]
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return
}

func TestChopAutoEquipHigherFightValue(t *testing.T) {
	p := &Player{
		Username:       "chop_power_test",
		UID:            710085001,
		Running:        true,
		AutoEquipPower: true,
		ctx:            context.Background(),
		writeChan:      make(chan []byte, 16),
		NotiChan:       make(chan NotifyMGS, 16),
	}

	// 1. Login sync 00c9 sets initial Yêu Lực = 1,200,000,000.
	p.handleAttrDataSync(buildTestPlayerAttrMsg("1200000000"))
	if got := p.getFightValue(); got != "1200000000" {
		t.Fatalf("expected fightValue 1200000000, got %q", got)
	}

	// 2. Multi-chop drops 3 items in slot 1 (equipId 105/108/109):
	//    #1001 weaker (1.15B), #1002 stronger (1.35B), #1003 strongest (1.42B).
	//    Bot must equip #1003 via DealEquipmentEnum_EquipAndResolveOld (type=2),
	//    and resolve #1001 + #1002 via DealEquipmentEnum_Resolve (type=1).
	resp := buildTestDreamResp("1200000000", [][]byte{
		buildTestUnDealEquip(1001, 105, 4, 80, "1150000000"),
		buildTestUnDealEquip(1002, 108, 5, 85, "1350000000"),
		buildTestUnDealEquip(1003, 109, 6, 90, "1420000000"),
	})
	p.handleChatCay(resp)

	if len(p.writeChan) != 2 {
		t.Fatalf("expected 2 deal frames (1 equip + 1 resolve), got %d", len(p.writeChan))
	}
	dt1, ids1 := decodeDealReq(t, <-p.writeChan)
	if dt1 != dealEquipAndResolveOld || len(ids1) != 1 || ids1[0] != 1003 {
		t.Fatalf("frame 1: want type=2 id=[1003], got type=%d ids=%v", dt1, ids1)
	}
	dt2, ids2 := decodeDealReq(t, <-p.writeChan)
	if dt2 != dealEquipResolve || len(ids2) != 2 || ids2[0] != 1001 || ids2[1] != 1002 {
		t.Fatalf("frame 2: want type=1 ids=[1001 1002], got type=%d ids=%v", dt2, ids2)
	}
	if got := p.getFightValue(); got != "1420000000" {
		t.Fatalf("expected updated fightValue 1420000000, got %q", got)
	}

	// 3. When AutoEquipPower is OFF, all items are resolved with type=1.
	p.AutoEquipPower = false
	resp2 := buildTestDreamResp("1420000000", [][]byte{
		buildTestUnDealEquip(2001, 109, 6, 95, "1999999999"),
	})
	p.handleChatCay(resp2)
	if len(p.writeChan) != 1 {
		t.Fatalf("expected 1 resolve frame when AutoEquipPower=false, got %d", len(p.writeChan))
	}
	dt3, ids3 := decodeDealReq(t, <-p.writeChan)
	if dt3 != dealEquipResolve || len(ids3) != 1 || ids3[0] != 2001 {
		t.Fatalf("AutoEquipPower=false: want type=1 id=[2001], got type=%d ids=%v", dt3, ids3)
	}
}
