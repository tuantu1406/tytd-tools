package tytd_go

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestTreasureCatalogLoaded(t *testing.T) {
	if len(treasureCatalog) < 600 {
		t.Fatalf("expected >=600 treasures, got %d", len(treasureCatalog))
	}
	if len(treasureBoxCatalog) < 200 {
		t.Fatalf("expected >=200 optional boxes, got %d", len(treasureBoxCatalog))
	}
	if _, ok := treasureByKey["pb:40001"]; !ok {
		t.Fatalf("missing pb:40001 (Chuông Đông Hoàng)")
	}
	if _, ok := treasureByKey["cb:1001"]; !ok {
		t.Fatalf("missing cb:1001 (Hoàng Hi Thất Tuyệt Cầm)")
	}
}

func TestTreasureComputePlansOldToNewAndSkipActive(t *testing.T) {
	// Pick a Pháp Bảo piece that appears in multiple boxes of different option counts.
	// 214003 (Đàn Phục Hy, ID=40003, Need=50) is in 160020 (3 options, 1 frag/box) and 160021 (3 options, 50 frags/box) etc.
	boxes := treasureBoxesByPiece[214003]
	if len(boxes) < 2 {
		t.Fatalf("expected >=2 boxes for piece 214003, got %d", len(boxes))
	}
	// Verify ordering: Old -> New (len(Options) ASC, then BoxID ASC).
	for i := 1; i < len(boxes); i++ {
		prev, cur := boxes[i-1], boxes[i]
		if len(prev.Options) > len(cur.Options) {
			t.Fatalf("boxes not sorted by option count ASC: %d (%d) before %d (%d)", prev.BoxID, len(prev.Options), cur.BoxID, len(cur.Options))
		}
		if len(prev.Options) == len(cur.Options) && prev.BoxID >= cur.BoxID {
			t.Fatalf("boxes with equal options not sorted by BoxID ASC: %d before %d", prev.BoxID, cur.BoxID)
		}
	}

	oldBox := boxes[0]
	newBox := boxes[len(boxes)-1]
	bag := map[int32]int{
		214003:       20, // 20 frags already in bag -> need 30 more
		oldBox.BoxID: 10, // old box
		newBox.BoxID: 100,
	}
	ready, _, bagBoxes := computeTreasurePlans(bag, map[int32]int32{}, map[int32]int32{})
	if len(bagBoxes) != 2 {
		t.Fatalf("expected 2 boxes in bag, got %d", len(bagBoxes))
	}
	if bagBoxes[0].BoxID != oldBox.BoxID {
		t.Fatalf("expected oldest box %d first, got %d", oldBox.BoxID, bagBoxes[0].BoxID)
	}
	var found *treasurePlan
	for i := range ready {
		if ready[i].Kind == "pb" && ready[i].ID == 40003 {
			found = &ready[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected pb:40003 to be ready")
	}
	if len(found.Steps) == 0 || found.Steps[0].BoxID != oldBox.BoxID {
		t.Fatalf("expected first step to consume oldest box %d, got %+v", oldBox.BoxID, found.Steps)
	}

	// Now mark 40003 as already activated -> must NOT appear in ready.
	ready2, _, _ := computeTreasurePlans(bag, map[int32]int32{40003: 1}, map[int32]int32{})
	for _, r := range ready2 {
		if r.Kind == "pb" && r.ID == 40003 {
			t.Fatalf("already-activated pb:40003 should be excluded")
		}
	}
}

func TestTreasureEncodeUseOptionalBoxReq(t *testing.T) {
	raw := encodeUseOptionalBoxReq(160020, 5, 214003)
	// Parse UsePropReq: f1=160020, f2="5", f3=UseOptionalBoxParam{ f1={f1=214003, f2="5"} }
	var propID int32
	var cnt string
	var extra []byte
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			t.Fatalf("bad tag")
		}
		b = b[n:]
		switch num {
		case 1:
			v, k := protowire.ConsumeVarint(b)
			propID = int32(v)
			b = b[k:]
		case 2:
			s, k := protowire.ConsumeString(b)
			cnt = s
			b = b[k:]
		case 3:
			bs, k := protowire.ConsumeBytes(b)
			extra = bs
			b = b[k:]
		default:
			k := protowire.ConsumeFieldValue(num, typ, b)
			b = b[k:]
		}
	}
	if propID != 160020 || cnt != "5" || len(extra) == 0 {
		t.Fatalf("unexpected UsePropReq: propID=%d cnt=%q extraLen=%d", propID, cnt, len(extra))
	}
}

func TestTreasureSyncParsers(t *testing.T) {
	p := &Player{Username: "test"}
	// Build a MagicTreasurePlayerDataMsg with ID 40001 starLv 1.
	var mtItem []byte
	mtItem = protowire.AppendTag(mtItem, 1, protowire.VarintType)
	mtItem = protowire.AppendVarint(mtItem, 40001)
	mtItem = protowire.AppendTag(mtItem, 2, protowire.VarintType)
	mtItem = protowire.AppendVarint(mtItem, 1)
	var mtMsg []byte
	mtMsg = protowire.AppendTag(mtMsg, 1, protowire.BytesType)
	mtMsg = protowire.AppendBytes(mtMsg, mtItem)
	p.treasureMergeMagicTreasureSync(mtMsg, true)

	// Build an ArtifactSync with ID 1 lv 1 and ID 2 lv 0.
	var a1, a2, aMsg []byte
	a1 = protowire.AppendTag(a1, 1, protowire.VarintType)
	a1 = protowire.AppendVarint(a1, 1)
	a1 = protowire.AppendTag(a1, 2, protowire.VarintType)
	a1 = protowire.AppendVarint(a1, 1)
	a2 = protowire.AppendTag(a2, 1, protowire.VarintType)
	a2 = protowire.AppendVarint(a2, 2)
	a2 = protowire.AppendTag(a2, 2, protowire.VarintType)
	a2 = protowire.AppendVarint(a2, 0)
	aMsg = protowire.AppendTag(aMsg, 1, protowire.BytesType)
	aMsg = protowire.AppendBytes(aMsg, a1)
	aMsg = protowire.AppendTag(aMsg, 1, protowire.BytesType)
	aMsg = protowire.AppendBytes(aMsg, a2)
	p.treasureMergeArtifactSync(aMsg)

	st := p.treasureState()
	if st.activePB[40001] != 1 {
		t.Fatalf("expected activePB[40001]=1, got %d", st.activePB[40001])
	}
	if st.activeCB[1] != 1 || st.activeCB[2] != 0 {
		t.Fatalf("expected activeCB[1]=1 and activeCB[2]=0, got %+v", st.activeCB)
	}
}
