package tytd_go

import (
	"archive/zip"
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"tytd_go/internal/request"

	"google.golang.org/protobuf/encoding/protowire"
)

func buildTestXLSX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	add("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="PhongThuy" sheetId="1" r:id="rId1"/>
    <sheet name="LangQuy" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Target="worksheets/sheet2.xml"/>
</Relationships>`)
	add("xl/sharedStrings.xml", `<?xml version="1.0" encoding="UTF-8"?>
<sst><si><t>Tài khoản</t></si><si><t>Mật khẩu</t></si><si><t>SV</t></si><si><t>acc1</t></si><si><t>pass1</t></si><si><t>acc2</t></si><si><t>pass2</t></si></sst>`)
	add("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8"?>
<worksheet><sheetData>
  <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
  <row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2" t="s"><v>4</v></c><c r="C2"><v>109</v></c></row>
</sheetData></worksheet>`)
	add("xl/worksheets/sheet2.xml", `<?xml version="1.0" encoding="UTF-8"?>
<worksheet><sheetData>
  <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
  <row r="2"><c r="A2" t="s"><v>5</v></c><c r="B2" t="s"><v>6</v></c><c r="C2"><v>115</v></c></row>
</sheetData></worksheet>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLevelerXLSXMultiSheet(t *testing.T) {
	rows, err := ParseLevelerXLSX(buildTestXLSX(t))
	if err != nil {
		t.Fatalf("ParseLevelerXLSX failed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	if rows[0].Group != "PhongThuy" || rows[0].Username != "acc1" || rows[0].ServerID != 109 {
		t.Fatalf("unexpected row0: %+v", rows[0])
	}
	if rows[1].Group != "LangQuy" || rows[1].Username != "acc2" || rows[1].ServerID != 115 {
		t.Fatalf("unexpected row1: %+v", rows[1])
	}
}

func TestLevelerCSVAndGoogleSheetURL(t *testing.T) {
	csvData := "Tài khoản|Mật khẩu|SV|ID Bang\nu01|p01|S109|888\nu02|p02|110|0\n"
	rows, err := ParseLevelerCSV([]byte(csvData), "TestGroup")
	if err != nil {
		t.Fatalf("ParseLevelerCSV failed: %v", err)
	}
	if len(rows) != 2 || rows[0].ServerID != 109 || rows[0].UnionID != 888 {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	u, err := GoogleSheetExportURL("https://docs.google.com/spreadsheets/d/1AbC_xyz-999/edit#gid=45678")
	if err != nil {
		t.Fatalf("GoogleSheetExportURL failed: %v", err)
	}
	want := "https://docs.google.com/spreadsheets/d/1AbC_xyz-999/export?format=csv&gid=45678"
	if u != want {
		t.Fatalf("got %q want %q", u, want)
	}
}

func TestLevelerMainQuestCoverage74(t *testing.T) {
	for id := 100000; id <= 100162; id++ {
		if _, ok := lvMainQuestTable[id]; !ok {
			t.Fatalf("missing main quest #%d in lvMainQuestTable", id)
		}
	}
	cfg := DefaultLevelerConfig()
	if cfg.TargetTaskID != 100100 || cfg.TargetLevel != 60 {
		t.Fatalf("expected Tier 2 default TargetTaskID=100100 TargetLevel=60, got task=%d lv=%d", cfg.TargetTaskID, cfg.TargetLevel)
	}
}

func TestLevelerTier2SpiritAndCooldowns(t *testing.T) {
	mgr := NewLevelerManager("")
	acc := &LevelerAccount{ID: "t2@710076", Username: "t2", ServerID: 710076}
	cfg := DefaultLevelerConfig()
	s := newLvSession(mgr, acc, cfg)

	// 1. SpiritSync (0335): SpiritDataMsg{id=121001, lv=1} + SpiritBattleTeamMsg{teamNo=1, spiritId=[121001]}
	var sd []byte
	sd = protowire.AppendTag(sd, 1, protowire.VarintType)
	sd = protowire.AppendVarint(sd, 121001)
	sd = protowire.AppendTag(sd, 2, protowire.VarintType)
	sd = protowire.AppendVarint(sd, 1)
	var bt []byte
	bt = protowire.AppendTag(bt, 1, protowire.VarintType)
	bt = protowire.AppendVarint(bt, 1)
	bt = protowire.AppendTag(bt, 2, protowire.VarintType)
	bt = protowire.AppendVarint(bt, 121001)
	var syncMsg []byte
	syncMsg = protowire.AppendTag(syncMsg, 1, protowire.BytesType)
	syncMsg = protowire.AppendBytes(syncMsg, sd)
	syncMsg = protowire.AppendTag(syncMsg, 2, protowire.BytesType)
	syncMsg = protowire.AppendBytes(syncMsg, bt)
	s.handlePush("0335", syncMsg)
	if s.spirits[121001] != 1 || len(s.spiritBattleIDs) != 1 || s.spiritBattleIDs[0] != 121001 {
		t.Fatalf("0335 parse failed: spirits=%v battle=%v", s.spirits, s.spiritBattleIDs)
	}

	// 2. Fragment-to-Spirit unlockable detection (131002 >= 30 -> 121002; 131001 already owned -> skipped)
	s.bag[131001] = 60
	s.bag[131002] = 30
	if got := s.findUnlockableSpiritIDLocked(); got != 121002 {
		t.Fatalf("findUnlockableSpiritIDLocked=%d want 121002", got)
	}

	// 3. Tier 2 goal gate requires BOTH Level >= 60 AND Task > 100100
	s.level = 55
	if s.isGoalReachedLocked(100150) {
		t.Fatalf("must not finish Tier 2 at Lv 55 even when tid=100150")
	}
	s.level = 60
	if s.isGoalReachedLocked(100099) {
		t.Fatalf("must not finish Tier 2 before Spirit quest #100100")
	}
	if !s.isGoalReachedLocked(100101) {
		t.Fatalf("should finish Tier 2 at Lv 60 and tid=100101")
	}

	// 4. Anti-spam cooldown gate
	if !s.canAct("spiritDraw") {
		t.Fatalf("expected spiritDraw ready initially")
	}
	s.setCooldown("spiritDraw", 12_000_000_000)
	if s.canAct("spiritDraw") {
		t.Fatalf("expected spiritDraw blocked during cooldown")
	}
}

func TestLevelerManagerPersistAndExport(t *testing.T) {
	p := filepath.Join(t.TempDir(), "leveler_state.json")
	m := NewLevelerManager(p)
	added, updated := m.ImportRows([]LevelerImportRow{
		{Group: "G1", Username: "a1", Password: "p1", ServerID: 109},
		{Group: "G2", Username: "a2", Password: "p2", ServerID: 110},
	})
	if added != 2 || updated != 0 {
		t.Fatalf("added=%d updated=%d", added, updated)
	}
	csvOut := string(ExportLevelerCSV(m.AllAccountsSnapshot()))
	if !strings.Contains(csvOut, "a1") || !strings.Contains(csvOut, "G2") {
		t.Fatalf("export missing rows: %s", csvOut)
	}
	// Reload from disk
	m2 := NewLevelerManager(p)
	if len(m2.AllAccountsSnapshot()) != 2 {
		t.Fatalf("reload failed, got %d accounts", len(m2.AllAccountsSnapshot()))
	}
}

func TestLevelerWireParsers(t *testing.T) {
	mgr := NewLevelerManager("")
	acc := &LevelerAccount{ID: "u1@109", Username: "u1", ServerID: 109}
	s := newLvSession(mgr, acc, DefaultLevelerConfig())

	// 1. PlayerDataSync (0065): f2=nickName, f8=unionId
	var pd []byte
	pd = protowire.AppendTag(pd, 2, protowire.BytesType)
	pd = protowire.AppendString(pd, "TieuYeu")
	pd = protowire.AppendTag(pd, 8, protowire.VarintType)
	pd = protowire.AppendVarint(pd, 7788)
	s.handlePush("0065", pd)
	if s.nickName != "TieuYeu" || s.unionID != 7788 {
		t.Fatalf("0065 parse failed: nick=%q union=%d", s.nickName, s.unionID)
	}

	// 2. SyncBagMsg (012d): f1=BagDataMsg{f1=100000, f2="2500"}, {f1=100004, f2="120"}
	mkBagItem := func(id uint64, num string) []byte {
		var it []byte
		it = protowire.AppendTag(it, 1, protowire.VarintType)
		it = protowire.AppendVarint(it, id)
		it = protowire.AppendTag(it, 2, protowire.BytesType)
		it = protowire.AppendString(it, num)
		return it
	}
	var bag []byte
	bag = protowire.AppendTag(bag, 1, protowire.BytesType)
	bag = protowire.AppendBytes(bag, mkBagItem(100000, "2500"))
	bag = protowire.AppendTag(bag, 1, protowire.BytesType)
	bag = protowire.AppendBytes(bag, mkBagItem(100004, "120"))
	s.handlePush("012d", bag)
	if s.bag[100000] != 2500 || s.bag[100004] != 120 {
		t.Fatalf("012d parse failed: gems=%d peaches=%d", s.bag[100000], s.bag[100004])
	}

	// 3. TaskDataSend (01f5) state=0 unclaimed vs state=1 claimed + TaskRemove (01fd)
	mkTask := func(id uint64, val string, st uint64) []byte {
		var tb []byte
		tb = protowire.AppendTag(tb, 1, protowire.VarintType)
		tb = protowire.AppendVarint(tb, id)
		tb = protowire.AppendTag(tb, 2, protowire.BytesType)
		tb = protowire.AppendString(tb, val)
		tb = protowire.AppendTag(tb, 3, protowire.VarintType)
		tb = protowire.AppendVarint(tb, st)
		return tb
	}
	var tl []byte
	tl = protowire.AppendTag(tl, 1, protowire.BytesType)
	tl = protowire.AppendBytes(tl, mkTask(100000, "1", 1)) // already claimed
	tl = protowire.AppendTag(tl, 1, protowire.BytesType)
	tl = protowire.AppendBytes(tl, mkTask(100001, "3", 0)) // active unclaimed
	s.handlePush("01f5", tl)
	if got := s.activeMainTaskLocked(); got != 100001 {
		t.Fatalf("activeMainTask=%d want 100001", got)
	}
	var rm []byte
	rm = protowire.AppendTag(rm, 1, protowire.VarintType)
	rm = protowire.AppendVarint(rm, 100001)
	s.handlePush("01fd", rm)
	if got := s.activeMainTaskLocked(); got != 0 {
		t.Fatalf("after remove activeMainTask=%d want 0", got)
	}
}

func TestLevelerProxyParseAndAssign(t *testing.T) {
	u1, err := request.ParseProxyURL("103.1.2.3:8080:myuser:mypass")
	if err != nil || u1.Host != "103.1.2.3:8080" || u1.User.Username() != "myuser" {
		t.Fatalf("ip:port:user:pass failed: %v %v", u1, err)
	}
	u2, err := request.ParseProxyURL("socks5://u:p@10.0.0.1:1080")
	if err != nil || u2.Scheme != "socks5" || u2.Host != "10.0.0.1:1080" {
		t.Fatalf("socks5 failed: %v %v", u2, err)
	}
	m := NewLevelerManager("")
	m.ImportRows([]LevelerImportRow{
		{Group: "G1", Username: "a1", Password: "p1", ServerID: 710092},
		{Group: "G1", Username: "a2", Password: "p2", ServerID: 710092},
	})
	n := m.AssignProxies("G1", []string{"1.1.1.1:8080", "2.2.2.2:8080"})
	if n != 2 {
		t.Fatalf("assigned=%d want 2", n)
	}
	accs := m.AllAccountsSnapshot()
	if accs[0].Proxy != "1.1.1.1:8080" || accs[1].Proxy != "2.2.2.2:8080" {
		t.Fatalf("proxies mismatch: %q %q", accs[0].Proxy, accs[1].Proxy)
	}
}

func TestLevelerParseUnionList(t *testing.T) {
	var base []byte
	base = protowire.AppendTag(base, 1, protowire.VarintType)
	base = protowire.AppendVarint(base, 998877)
	base = protowire.AppendTag(base, 4, protowire.BytesType)
	base = protowire.AppendString(base, "ThienMaBang")
	base = protowire.AppendTag(base, 5, protowire.VarintType)
	base = protowire.AppendVarint(base, 1)
	base = protowire.AppendTag(base, 7, protowire.VarintType)
	base = protowire.AppendVarint(base, 710067)
	base = protowire.AppendTag(base, 8, protowire.VarintType)
	base = protowire.AppendVarint(base, 60)

	var other []byte
	other = protowire.AppendTag(other, 1, protowire.BytesType)
	other = protowire.AppendBytes(other, base)
	other = protowire.AppendTag(other, 2, protowire.BytesType)
	other = protowire.AppendString(other, "BangChu")
	other = protowire.AppendTag(other, 3, protowire.VarintType)
	other = protowire.AppendVarint(other, 42)

	var resp []byte
	resp = protowire.AppendTag(resp, 2, protowire.BytesType)
	resp = protowire.AppendBytes(resp, other)

	list := parseUnionList(resp, 710067)
	if len(list) != 1 || list[0].UnionID != 998877 || list[0].Name != "ThienMaBang" || list[0].Members != 42 || list[0].MaxMembers != 60 || !list[0].IsFreedom {
		t.Fatalf("unexpected union list: %+v", list)
	}
}

func TestLevelerParseUnDealEqZeroID(t *testing.T) {
	// Brand-new Lv 1 accounts receive equipment id=0 on the very first chop;
	// parseUnDealEq must accept id=0 and read quality from field 4 (not field 3).
	var eq []byte
	eq = protowire.AppendTag(eq, 1, protowire.VarintType)
	eq = protowire.AppendVarint(eq, 0) // id=0
	eq = protowire.AppendTag(eq, 2, protowire.VarintType)
	eq = protowire.AppendVarint(eq, 101) // equipmentId
	eq = protowire.AppendTag(eq, 3, protowire.VarintType)
	eq = protowire.AppendVarint(eq, 1) // level
	eq = protowire.AppendTag(eq, 4, protowire.VarintType)
	eq = protowire.AppendVarint(eq, 5) // quality=Vàng

	var msg []byte
	msg = protowire.AppendTag(msg, 1, protowire.BytesType)
	msg = protowire.AppendBytes(msg, eq)
	msg = protowire.AppendTag(msg, 3, protowire.BytesType)
	msg = protowire.AppendString(msg, "1250")

	got, ok := parseUnDealEq(msg)
	if !ok || got.ID != 0 || got.Quality != 5 || got.FightValue != 1250 {
		t.Fatalf("expected valid id=0 eq with quality=5 fv=1250, got ok=%v %+v", ok, got)
	}
}
