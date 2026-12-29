package tytd_go

import (
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestRenameProtocolAndHelpers(t *testing.T) {
	// 1. ChangeNickNameReq wire format (field 1 = string nickName)
	req := encodeChangeNickNameReq("🐝•Bee01")
	num, typ, n := protowire.ConsumeTag(req)
	if n < 0 || num != 1 || typ != protowire.BytesType {
		t.Fatalf("unexpected tag: num=%d typ=%d", num, typ)
	}
	gotNick, m := protowire.ConsumeString(req[n:])
	if m < 0 || gotNick != "🐝•Bee01" {
		t.Fatalf("nick mismatch: %q", gotNick)
	}

	// 2. ChangeNickNameResp wire format (field 1 = int32 ret)
	var resp []byte
	resp = protowire.AppendTag(resp, 1, protowire.VarintType)
	resp = protowire.AppendVarint(resp, 4)
	if ret := parseChangeNickNameResp(resp); ret != 4 {
		t.Fatalf("expected ret=4, got %d", ret)
	}

	// 3. PlayerDataMsg rename meta (f11=changeNameTimes, f16=changeNums, f17=startTime)
	var pd []byte
	pd = protowire.AppendTag(pd, 11, protowire.VarintType)
	pd = protowire.AppendVarint(pd, 1)
	pd = protowire.AppendTag(pd, 16, protowire.VarintType)
	pd = protowire.AppendVarint(pd, 2)
	pd = protowire.AppendTag(pd, 17, protowire.VarintType)
	pd = protowire.AppendVarint(pd, 1700000000000)
	times, nums, startMs := parsePlayerDataRenameMeta(pd)
	if times != 1 || nums != 2 || startMs != 1700000000000 {
		t.Fatalf("meta mismatch: times=%d nums=%d startMs=%d", times, nums, startMs)
	}

	// 4. Visual length & trimming (ASCII=1, non-ASCII=2)
	if got := renameVisualLen("Bee01"); got != 5 {
		t.Fatalf("expected 5, got %d", got)
	}
	if got := renameVisualLen("🐝•Bee"); got != 7 { // 2 + 2 + 3
		t.Fatalf("expected 7, got %d", got)
	}
	if got := renameTrimToLimit("🐝•Bee1234567890", 9); renameVisualLen(got) > 9 {
		t.Fatalf("trimmed string %q exceeds limit 9 (len=%d)", got, renameVisualLen(got))
	}

	// 5. PLAYER_NAME_RESET_CD ("7|30|-1" days)
	now := time.Now().UnixMilli()
	if blocked, perm, _ := renameCDRemaining(0, now, now); blocked || perm {
		t.Fatalf("changeNums=0 must not be blocked")
	}
	if blocked, perm, _ := renameCDRemaining(1, now-2*86400*1000, now); !blocked || perm {
		t.Fatalf("changeNums=1 within 7d must be temporarily blocked")
	}
	if blocked, _, _ := renameCDRemaining(1, now-8*86400*1000, now); blocked {
		t.Fatalf("changeNums=1 after 8d must not be blocked")
	}
	if blocked, perm, _ := renameCDRemaining(3, now-100*86400*1000, now); !blocked || !perm {
		t.Fatalf("changeNums=3 must be permanently blocked")
	}

	// 6. Batch plan builders (template, affix, list)
	accs := []renameAccRow{
		{UserID: "1", Username: "acc1", CurrentName: "Alpha"},
		{UserID: "2", Username: "acc2", CurrentName: "Beta"},
	}
	p1 := buildRenamePlan("template", "🐝Bee{01}", "", "", "", 5, accs)
	if len(p1) != 2 || p1[0].NewName != "🐝Bee05" || p1[1].NewName != "🐝Bee06" {
		t.Fatalf("template plan mismatch: %+v", p1)
	}
	p2 := buildRenamePlan("affix", "", "🐝", "•VN", "", 1, accs)
	if len(p2) != 2 || p2[0].NewName != "🐝Alpha•VN" || p2[1].NewName != "🐝Beta•VN" {
		t.Fatalf("affix plan mismatch: %+v", p2)
	}
	p3 := buildRenamePlan("list", "", "", "", "acc2|CustomTwo\nCustomOne", 1, accs)
	if len(p3) != 2 || p3[0].NewName != "CustomOne" || p3[1].NewName != "CustomTwo" {
		t.Fatalf("list plan mismatch: %+v", p3)
	}
}
