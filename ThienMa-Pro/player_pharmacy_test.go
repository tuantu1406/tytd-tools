package tytd_go

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

func TestPlanPharmacyDistributionEqualTiersAndClusters(t *testing.T) {
	mains := []PharmMainInput{
		{AccID: "m1", Username: "main1", GameUID: 1001, ServerID: 710072, ActivityID: 9065869, ClusterKey: "C1", Weight: 1, Rank: 14},
		{AccID: "m2", Username: "main2", GameUID: 1002, ServerID: 710073, ActivityID: 9065869, ClusterKey: "C1", Weight: 1, Rank: 11},
		{AccID: "m3", Username: "main3", GameUID: 1003, ServerID: 710074, ActivityID: 9065869, ClusterKey: "C1", Weight: 1, Locked: true, Rank: 5},
		{AccID: "m4", Username: "main4", GameUID: 2001, ServerID: 710085, ActivityID: 9065870, ClusterKey: "C2", Weight: 1, Rank: 15},
	}
	clones := []PharmCloneInput{
		{AccID: "c1", ServerID: 710072, ClusterKey: "C1", Spoon300: 4, Spoon150: 8, Spoon50: 10},
		{AccID: "c2", ServerID: 710073, ClusterKey: "C1", Spoon300: 4, Spoon150: 8, Spoon50: 10},
		{AccID: "c3", ServerID: 710085, ClusterKey: "C2", Spoon300: 2, Spoon150: 4, Spoon50: 6},
	}

	// 1. Round-Robin: C1 has 2 unlocked mains (m3 locked -> excluded, quota redistributed to m1 & m2)
	plans := PlanPharmacyDistribution(mains, clones, "round_robin")
	if len(plans) != 2 {
		t.Fatalf("expected 2 cluster plans (C1, C2), got %d", len(plans))
	}
	pC1 := plans[0]
	if pC1.ClusterKey != "C1" || len(pC1.Allocations) != 2 {
		t.Fatalf("unexpected C1 plan: %+v", pC1)
	}
	for _, a := range pC1.Allocations {
		if a.Quota300 != 4 || a.Quota150 != 8 || a.Quota50 != 10 {
			t.Fatalf("expected equal tier split 4/8/10 for %s, got %d/%d/%d", a.Main.AccID, a.Quota300, a.Quota150, a.Quota50)
		}
		if a.EstPts != 4*300+8*150+10*50 {
			t.Fatalf("unexpected est pts %d", a.EstPts)
		}
	}
	// Verify interleaved round-robin order: first 2 steps are 105352 to m1, then m2
	if len(pC1.Steps) != 44 {
		t.Fatalf("expected 44 total steps in C1, got %d", len(pC1.Steps))
	}
	if pC1.Steps[0].SpoonID != pharmItemSpoon300 || pC1.Steps[1].SpoonID != pharmItemSpoon300 ||
		pC1.Steps[0].MainAccID == pC1.Steps[1].MainAccID {
		t.Fatalf("round_robin must alternate mains on big tier first: step0=%+v step1=%+v", pC1.Steps[0], pC1.Steps[1])
	}

	// Verify cluster isolation: C2 only receives c3's tickets (2/4/6)
	pC2 := plans[1]
	if pC2.ClusterKey != "C2" || len(pC2.Allocations) != 1 || pC2.Allocations[0].Quota300 != 2 || pC2.Allocations[0].Quota150 != 4 || pC2.Allocations[0].Quota50 != 6 {
		t.Fatalf("unexpected C2 plan: %+v", pC2)
	}

	// 2. Target-First: m2 (Rank 11, closest to Top 10) must be prioritized before m1 (Rank 14)
	plansTF := PlanPharmacyDistribution(mains, clones, "target_first")
	if plansTF[0].Allocations[0].Main.AccID != "m2" {
		t.Fatalf("target_first should prioritize rank 11 (m2) over rank 14 (m1), got %s", plansTF[0].Allocations[0].Main.AccID)
	}
	if plansTF[0].Steps[0].MainAccID != "m2" || plansTF[0].Steps[1].MainAccID != "m2" {
		t.Fatalf("target_first should finish m2 first: step0=%+v step1=%+v", plansTF[0].Steps[0], plansTF[0].Steps[1])
	}
}

func TestPharmWireAndBagSync(t *testing.T) {
	// Test 219034 JoinTable encoding
	raw := pharmReqJoinTable(9065869, 7100721234, 55, pharmItemSpoon300, 9065869, false)
	var aid, tableID, spoonID, otherAid, oneKey uint64
	var uid uint64
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			t.Fatal("bad tag")
		}
		b = b[n:]
		v, m := protowire.ConsumeVarint(b)
		if typ != protowire.VarintType || m < 0 {
			t.Fatal("bad varint")
		}
		b = b[m:]
		switch num {
		case 1:
			aid = v
		case 2:
			uid = v
		case 3:
			tableID = v
		case 4:
			spoonID = v
		case 5:
			otherAid = v
		case 6:
			oneKey = v
		}
	}
	if aid != 9065869 || uid != 7100721234 || tableID != 55 || spoonID != uint64(pharmItemSpoon300) || otherAid != 9065869 || oneKey != 0 {
		t.Fatalf("wire mismatch: aid=%d uid=%d tbl=%d sp=%d oaid=%d ok=%d", aid, uid, tableID, spoonID, otherAid, oneKey)
	}

	// Test 012d bag sync parsing
	p := &Player{UID: 123}
	var item []byte
	item = protowire.AppendTag(item, 1, protowire.VarintType)
	item = protowire.AppendVarint(item, uint64(pharmItemSpoon300))
	item = protowire.AppendTag(item, 2, protowire.BytesType)
	item = protowire.AppendString(item, "4")
	var msg []byte
	msg = protowire.AppendTag(msg, 1, protowire.BytesType)
	msg = protowire.AppendBytes(msg, item)
	p.pharmMergeBagSync(msg)
	if snap := p.PharmacySnapshotOf(); snap.Spoon300 != 4 {
		t.Fatalf("expected Spoon300=4 from 012d sync, got %d", snap.Spoon300)
	}

	// Test PlayerBaseDataMsg decoding (playerId=1, nickName=3, unionData=6{name=4}, serverId=8)
	var udata []byte
	udata = protowire.AppendTag(udata, 1, protowire.VarintType)
	udata = protowire.AppendVarint(udata, 7100729139)
	udata = protowire.AppendTag(udata, 4, protowire.BytesType)
	udata = protowire.AppendString(udata, "BeeKingdom")
	var pbase []byte
	pbase = protowire.AppendTag(pbase, 1, protowire.VarintType)
	pbase = protowire.AppendVarint(pbase, 71007299999)
	pbase = protowire.AppendTag(pbase, 3, protowire.BytesType)
	pbase = protowire.AppendString(pbase, "DaiKa")
	pbase = protowire.AppendTag(pbase, 6, protowire.BytesType)
	pbase = protowire.AppendBytes(pbase, udata)
	pbase = protowire.AppendTag(pbase, 8, protowire.VarintType)
	pbase = protowire.AppendVarint(pbase, 710072)

	uid2, nick, un, sv := parsePharmPlayerBaseData(pbase)
	if uid2 != 71007299999 || nick != "DaiKa" || un != "BeeKingdom" || sv != 710072 {
		t.Fatalf("PlayerBaseDataMsg decode mismatch: uid=%d nick=%q union=%q sv=%d", uid2, nick, un, sv)
	}
	if seats, _ := pharmDishInfo(10001); seats != 10 {
		t.Fatalf("expected red dish 10001 to have 10 seats, got %d", seats)
	}

	// Test parsePharmUserTables extracts JoinerUIDs so a clone never double-evaluates the same table (ret=19037)
	var joiner []byte
	joiner = protowire.AppendTag(joiner, 1, protowire.VarintType)
	joiner = protowire.AppendVarint(joiner, 710072) // serverId
	joiner = protowire.AppendTag(joiner, 2, protowire.VarintType)
	joiner = protowire.AppendVarint(joiner, 71007288888) // userId
	var tbl []byte
	tbl = protowire.AppendTag(tbl, 1, protowire.VarintType)
	tbl = protowire.AppendVarint(tbl, 42) // tableId
	tbl = protowire.AppendTag(tbl, 3, protowire.VarintType)
	tbl = protowire.AppendVarint(tbl, 10001) // dishId (red, 10 seats)
	tbl = protowire.AppendTag(tbl, 6, protowire.BytesType)
	tbl = protowire.AppendBytes(tbl, joiner)
	var resp []byte
	resp = protowire.AppendTag(resp, 2, protowire.VarintType)
	resp = protowire.AppendVarint(resp, 1500)
	resp = protowire.AppendTag(resp, 3, protowire.VarintType)
	resp = protowire.AppendVarint(resp, 7)
	resp = protowire.AppendTag(resp, 5, protowire.BytesType)
	resp = protowire.AppendBytes(resp, tbl)
	ig, rk, tbs, _ := parsePharmUserTables(resp, nil)
	if ig != 1500 || rk != 7 || len(tbs) != 1 || tbs[0].JoinerCount != 1 || !tbs[0].HasJoined(71007288888) || tbs[0].HasJoined(71007299999) {
		t.Fatalf("parsePharmUserTables joiner UIDs mismatch: ig=%d rk=%d tbs=%+v", ig, rk, tbs)
	}
}

func TestPharm3Round3Parsers(t *testing.T) {
	// 1. parsePharm3Cookers (219050 -> 4a6a)
	var c1 []byte
	c1 = protowire.AppendTag(c1, 1, protowire.VarintType)
	c1 = protowire.AppendVarint(c1, 1) // rank
	c1 = protowire.AppendTag(c1, 2, protowire.VarintType)
	c1 = protowire.AppendVarint(c1, 71007037927) // userId
	c1 = protowire.AppendTag(c1, 4, protowire.VarintType)
	c1 = protowire.AppendVarint(c1, 99) // banquetId
	c1 = protowire.AppendTag(c1, 6, protowire.VarintType)
	c1 = protowire.AppendVarint(c1, 1) // canEat=true
	var respC []byte
	respC = protowire.AppendTag(respC, 1, protowire.VarintType)
	respC = protowire.AppendVarint(respC, 0)
	respC = protowire.AppendTag(respC, 2, protowire.BytesType)
	respC = protowire.AppendBytes(respC, c1)
	ret, list := parsePharm3Cookers(respC)
	if ret != 0 || len(list) != 1 || list[0].UserID != 71007037927 || !list[0].CanEat || list[0].BanquetID != 99 {
		t.Fatalf("parsePharm3Cookers mismatch: ret=%d list=%+v", ret, list)
	}

	// 2. parsePharm3UserBanquets (219055 -> 4a6f)
	var bq []byte
	bq = protowire.AppendTag(bq, 1, protowire.VarintType)
	bq = protowire.AppendVarint(bq, 101) // banquetId
	bq = protowire.AppendTag(bq, 4, protowire.VarintType)
	bq = protowire.AppendVarint(bq, 12) // userCount
	bq = protowire.AppendTag(bq, 6, protowire.VarintType)
	bq = protowire.AppendVarint(bq, 0) // selfJoin=false
	var respB []byte
	respB = protowire.AppendTag(respB, 1, protowire.VarintType)
	respB = protowire.AppendVarint(respB, 0)
	respB = protowire.AppendTag(respB, 2, protowire.BytesType)
	respB = protowire.AppendBytes(respB, bq)
	retB, bqs := parsePharm3UserBanquets(respB)
	if retB != 0 || len(bqs) != 1 || bqs[0].BanquetID != 101 || bqs[0].SelfJoin {
		t.Fatalf("parsePharm3UserBanquets mismatch: ret=%d bqs=%+v", retB, bqs)
	}

	// 3. parsePharm3EatConds (219061 -> 4a75)
	var cond1, cond2 []byte
	cond1 = protowire.AppendTag(cond1, 1, protowire.VarintType)
	cond1 = protowire.AppendVarint(cond1, 1)
	cond1 = protowire.AppendTag(cond1, 2, protowire.VarintType)
	cond1 = protowire.AppendVarint(cond1, 1) // claimed
	cond2 = protowire.AppendTag(cond2, 1, protowire.VarintType)
	cond2 = protowire.AppendVarint(cond2, 2)
	cond2 = protowire.AppendTag(cond2, 2, protowire.VarintType)
	cond2 = protowire.AppendVarint(cond2, 0) // unclaimed
	var respE []byte
	respE = protowire.AppendTag(respE, 2, protowire.VarintType)
	respE = protowire.AppendVarint(respE, 5)
	respE = protowire.AppendTag(respE, 3, protowire.BytesType)
	respE = protowire.AppendBytes(respE, cond1)
	respE = protowire.AppendTag(respE, 3, protowire.BytesType)
	respE = protowire.AppendBytes(respE, cond2)
	eatNum, unclaimed := parsePharm3EatConds(respE)
	if eatNum != 5 || len(unclaimed) != 1 || unclaimed[0] != 2 {
		t.Fatalf("parsePharm3EatConds mismatch: eatNum=%d unclaimed=%v", eatNum, unclaimed)
	}

	// 4. Multi-UID parsing + auto-bracket matching across multiple servers
	uids := parsePharm3MultiUIDs("71007037927, 71007569813\n71007037927  999999")
	if len(uids) != 3 || uids[0] != 71007037927 || uids[1] != 71007569813 || uids[2] != 999999 {
		t.Fatalf("parsePharm3MultiUIDs mismatch: %v", uids)
	}
	p1, p2, p3 := &Player{UID: 1, ServerID: 710070}, &Player{UID: 2, ServerID: 710072}, &Player{UID: 3, ServerID: 710099}
	cookersBySv := map[int][]Pharm3Cooker{
		710070: {{UserID: 71007037927, NickName: "AZEZ", Rank: 1, CanEat: true}, {UserID: 71007569813, NickName: "Gao", Rank: 2, CanEat: false}},
		710072: {{UserID: 71007037927, NickName: "AZEZ", Rank: 1, CanEat: true}, {UserID: 71007569813, NickName: "Gao", Rank: 2, CanEat: false}},
		710099: {{UserID: 888888, NickName: "OtherBracket", Rank: 1, CanEat: true}},
	}
	playersBySv := map[int][]*Player{
		710070: {p1},
		710072: {p2},
		710099: {p3},
	}
	rows, byTarget := matchPharm3TargetsToBrackets(uids, cookersBySv, playersBySv)
	if len(rows) != 3 || !rows[0].Found || rows[0].MatchedAccs != 2 || len(byTarget[71007037927]) != 2 {
		t.Fatalf("expected AZEZ matched to 2 same-bracket accounts (sv 710070+710072, excluding 710099), got rows=%+v", rows)
	}
	if rows[2].Found || rows[2].MatchedAccs != 0 {
		t.Fatalf("expected unknown UID 999999 to have 0 matched accounts, got %+v", rows[2])
	}

	// 5. parsePharm3JoinBanquetResp (banquetId=0 one-key response returns repeated joinSize in field 3)
	var js1, js2 []byte
	js1 = protowire.AppendTag(js1, 1, protowire.VarintType)
	js1 = protowire.AppendVarint(js1, 101)
	js2 = protowire.AppendTag(js2, 1, protowire.VarintType)
	js2 = protowire.AppendVarint(js2, 102)
	var respJ []byte
	respJ = protowire.AppendTag(respJ, 1, protowire.VarintType)
	respJ = protowire.AppendVarint(respJ, 0)
	respJ = protowire.AppendTag(respJ, 3, protowire.BytesType)
	respJ = protowire.AppendBytes(respJ, js1)
	respJ = protowire.AppendTag(respJ, 3, protowire.BytesType)
	respJ = protowire.AppendBytes(respJ, js2)
	if rj, cnt, hasRew := parsePharm3JoinBanquetResp(respJ); rj != 0 || cnt != 2 || hasRew {
		t.Fatalf("parsePharm3JoinBanquetResp mismatch: ret=%d cnt=%d hasRew=%v", rj, cnt, hasRew)
	}
	// Empty ret=0 response (no uneaten banquets) must return cnt=0, hasRew=false
	var respEmpty []byte
	respEmpty = protowire.AppendTag(respEmpty, 1, protowire.VarintType)
	respEmpty = protowire.AppendVarint(respEmpty, 0)
	if rj, cnt, hasRew := parsePharm3JoinBanquetResp(respEmpty); rj != 0 || cnt != 0 || hasRew {
		t.Fatalf("parsePharm3JoinBanquetResp empty mismatch: ret=%d cnt=%d hasRew=%v", rj, cnt, hasRew)
	}
	// Terminal vs cooldown error classification
	if !pharm3IsTerminalJoinErr(19068) || !pharm3IsTerminalJoinErr(19053) || pharm3IsTerminalJoinErr(34) || pharm3IsTerminalJoinErr(10) {
		t.Fatalf("pharm3IsTerminalJoinErr classification mismatch")
	}
	// Auto-Watch open target selector
	wp1, wp2 := &Player{Username: "a1"}, &Player{Username: "a2"}
	wRows := []Pharm3MultiTargetRow{
		{UID: 1001, NickName: "ClosedAcc", Found: true, CanEat: false},
		{UID: 1002, NickName: "OpenAcc", Found: true, CanEat: true},
		{UID: 1003, NickName: "NotFoundAcc", Found: false, CanEat: true},
	}
	openUIDs, byPl, lbls := pickOpenPharm3Targets(wRows, map[int64][]*Player{
		1001: {wp1, wp2},
		1002: {wp1, wp2},
	})
	if len(openUIDs) != 1 || openUIDs[0] != 1002 || len(byPl) != 2 || lbls[1002] != "OpenAcc" {
		t.Fatalf("pickOpenPharm3Targets mismatch: open=%v byPl=%d lbls=%v", openUIDs, len(byPl), lbls)
	}
}
