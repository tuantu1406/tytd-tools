package tytd_go

import (
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

func ecDefaultPolicy() ecPolicy {
	return ecPolicy{
		AutoBuyMax:    true,
		UseGemRefresh: true,
		AutoPlant:     true,
		AutoWork35:    true,
		WeekendSprint: true,
	}
}

func ecMakeTask(id int32, cfgID int32, params string, holderUID int64, delTime int64, slot int32, prog int32) ecTaskInfo {
	t := ecTaskInfo{
		TaskID:      id,
		ConfigID:    cfgID,
		CurProgress: prog,
		HolderUID:   holderUID,
		DeleteTime:  delTime,
		SlotID:      slot,
		Params:      params,
	}
	return ecEnrichTask(t, time.Now().UnixMilli())
}

func TestElixirCompCloneYields50AndRollsLow(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true, 860002: true, 860003: true}
	canMake := map[int32]bool{}
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15}
	pol := ecDefaultPolicy()

	board := []ecTaskInfo{
		ecMakeTask(101, 44000004, "860001", 0, 0, 1, 0), // 50pt
		ecMakeTask(102, 44000003, "860002", 0, 0, 2, 0), // 35pt
		ecMakeTask(103, 44000001, "860003", 0, 0, 3, 0), // 20pt
	}

	// Leader/deputy clone (canDelete=true) STILL accepts & rolls 20pt slot 103 while it has rolls left;
	// it only deletes 20pt slot 103 once out of rolls (RefreshTimes == 20) and no doable 35pt exists.
	dec := ecDecideAction(true, nil, pi, 0, board, canPlant, canMake, nil, nil, pol, false, true, now)
	if dec.Action != "accept_roll" || dec.TaskID != 103 {
		t.Fatalf("expected clone with rolls left to accept_roll 20pt task 103, got %+v", dec)
	}
	piNoRoll := pi
	piNoRoll.RefreshTimes = ecMaxRefreshLimit
	decDel := ecDecideAction(true, nil, piNoRoll, 0, []ecTaskInfo{board[0], board[2]}, canPlant, canMake, nil, nil, pol, false, true, now)
	if decDel.Action != "delete" || decDel.TaskID != 103 {
		t.Fatalf("expected out-of-rolls leader clone to delete 20pt task 103, got %+v", decDel)
	}

	// Regular clone (canDelete=false) accepts 20pt slot 103 to roll:
	// server requires refreshType=0 for refreshTimes<3, then refreshType=3 (Bậc Tiên >=35pt) for 3..19!
	decRoll := ecDecideAction(true, nil, pi, 0, board, canPlant, canMake, nil, nil, pol, false, false, now)
	if decRoll.Action != "accept_roll" || decRoll.TaskID != 103 || decRoll.RefreshType != 0 {
		t.Fatalf("expected non-leader clone to accept_roll 20pt task 103 with refreshType=0 when ref<3, got %+v", decRoll)
	}
	piGem := pi
	piGem.RefreshTimes = 3
	decRollGem := ecDecideAction(true, nil, piGem, 0, board, canPlant, canMake, nil, nil, pol, false, false, now)
	if decRollGem.Action != "accept_roll" || decRollGem.TaskID != 103 || decRollGem.RefreshType != 3 {
		t.Fatalf("expected non-leader clone to accept_roll 20pt task 103 with refreshType=3 when ref>=3, got %+v", decRollGem)
	}

	// Clone MUST accept_roll ANY <35pt plant task (even if THIS clone hasn't unlocked that plant)
	// so every clone actively rolls and yields good 35/50pt tasks for other guild members!
	lockedPlantLow := []ecTaskInfo{
		ecMakeTask(109, 44000001, "869999", 0, 0, 4, 0), // 20pt locked plant
	}
	decLocked := ecDecideAction(true, nil, pi, 0, lockedPlantLow, canPlant, canMake, nil, nil, pol, false, false, now)
	if decLocked.Action != "accept_roll" || decLocked.TaskID != 109 {
		t.Fatalf("clone must accept_roll any <35pt plant task to roll & yield, got %+v", decLocked)
	}

	// When a Clone rolls a 35pt plant task it cannot plant itself, if another Clone in the guild CAN plant it,
	// it MUST immediately giveup (yield) to the board for that Clone instead of rerolling it!
	held35OtherClone := ecMakeTask(110, 44000003, "869999", 0, 0, 1, 0) // 35pt plant 869999
	cloneGuildPlants := map[int32]bool{869999: true}
	decYieldClone := ecDecideAction(true, &held35OtherClone, pi, 0, nil, canPlant, canMake, nil, nil, pol, false, false, now, nil, cloneGuildPlants)
	if decYieldClone.Action != "giveup" || decYieldClone.TaskID != 110 {
		t.Fatalf("clone must yield 35pt task doable by another clone, got %+v", decYieldClone)
	}

	// Clone STRICTLY prioritizes 35pt Chợ Tiên Tài (512) even when <35pt slots and other 35pt tasks exist!
	boardWith512 := []ecTaskInfo{
		ecMakeTask(101, 44000004, "860001", 0, 0, 1, 0), // 50pt
		ecMakeTask(102, 44000003, "860002", 0, 0, 2, 0), // 35pt plant
		ecMakeTask(103, 44000001, "860003", 0, 0, 3, 0), // 20pt
		ecMakeTask(104, 44000015, "", 0, 0, 4, 0),       // 35pt 512 Chợ Tiên Tài
	}
	dec512 := ecDecideAction(true, nil, pi, 0, boardWith512, canPlant, canMake, nil, nil, pol, false, false, now)
	if dec512.Action != "accept" || dec512.TaskID != 104 || dec512.CompleteTyp != 512 {
		t.Fatalf("clone must prioritize 35pt Chợ Tiên Tài (512) task 104, got %+v", dec512)
	}

	// Once no <35pt tasks remain, Clone MUST skip 50pt (101) and accept 35pt (102).
	dec2 := ecDecideAction(true, nil, pi, 0, board[:2], canPlant, canMake, nil, nil, pol, false, false, now)
	if dec2.Action != "accept" || dec2.TaskID != 102 || dec2.Score != 35 {
		t.Fatalf("expected clone to accept 35pt task 102 (yielding 50pt), got %+v", dec2)
	}

	// If ONLY 50pt tasks exist on the board, Clone MUST NOT accept and MUST NOT delete them!
	dec3 := ecDecideAction(true, nil, pi, 0, board[:1], canPlant, canMake, nil, nil, pol, false, false, now)
	if dec3.Action != "none" {
		t.Fatalf("clone must leave 50pt task untouched for Thành viên, got %+v", dec3)
	}
}

func TestElixirCompGiveUpYieldBetweenRoles(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true, 860002: true}
	pol := ecDefaultPolicy()
	piReady := ecPlayerInfo{AcceptTaskNum: 1, MaxTaskNum: 15, RefreshTimes: 4, LastGiveUpTime: 0}
	piCD := ecPlayerInfo{AcceptTaskNum: 1, MaxTaskNum: 15, RefreshTimes: 4, LastGiveUpTime: now - 60_000}

	// Clone rolled a 50pt task that a Thành viên CAN plant -> MUST GiveUp (235808) with CallTV=true!
	t50 := ecMakeTask(701, 44000004, "860001", 999, 0, 1, 0)
	tvHas := map[int32]bool{860001: true}
	dec := ecDecideAction(true, &t50, piReady, 0, nil, canPlant, nil, nil, nil, pol, false, false, now, tvHas)
	if dec.Action != "giveup" || dec.TaskID != 701 || !dec.CallTV {
		t.Fatalf("clone must giveup rolled 50pt task with CallTV=true when TV has plant, got %+v", dec)
	}
	// If GiveUp CD not ready -> wait (none), NEVER refresh/destroy the 50pt task owned by a TV!
	decCD := ecDecideAction(true, &t50, piCD, 0, nil, canPlant, nil, nil, nil, pol, false, false, now, tvHas)
	if decCD.Action != "none" {
		t.Fatalf("clone must wait for giveup CD instead of destroying 50pt task owned by TV, got %+v", decCD)
	}
	// If NO Thành viên has that 50pt plant AND clone cannot plant it -> keep rolling while rolls remain!
	decRoll50 := ecDecideAction(true, &t50, piReady, 0, nil, map[int32]bool{}, nil, nil, nil, pol, false, false, now, map[int32]bool{})
	if decRoll50.Action != "refresh" || decRoll50.RefreshType != ecRefreshType35Up {
		t.Fatalf("clone must keep rolling unplayable 50pt when no TV has plant, got %+v", decRoll50)
	}

	// Thành viên rolled a 35pt task -> MUST GiveUp (235808) to release it to Clone!
	t35 := ecMakeTask(702, 44000003, "860002", 999, 0, 2, 0)
	decTV := ecDecideAction(false, &t35, piReady, 0, nil, canPlant, nil, nil, nil, pol, false, false, now)
	if decTV.Action != "giveup" || decTV.TaskID != 702 {
		t.Fatalf("member must giveup rolled 35pt task for Clone, got %+v", decTV)
	}
}

func TestElixirCompMemberTakes50AndLeaves35ForClone(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true, 860002: true, 860003: true}
	canMake := map[int32]bool{}
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15}
	pol := ecDefaultPolicy()

	board := []ecTaskInfo{
		ecMakeTask(201, 44000004, "860001", 0, 0, 1, 0), // 50pt
		ecMakeTask(202, 44000003, "860002", 0, 0, 2, 0), // 35pt
		ecMakeTask(203, 44000002, "860003", 0, 0, 3, 0), // 28pt
	}

	// Thành viên prioritizes accepting 50pt task (201).
	dec := ecDecideAction(false, nil, pi, 0, board, canPlant, canMake, nil, nil, pol, false, true, now)
	if dec.Action != "accept" || dec.TaskID != 201 || dec.Score != 50 {
		t.Fatalf("expected member to accept 50pt task 201, got %+v", dec)
	}

	// When no 50pt task is available, Thành viên rolls <35pt (203) up to 20 turns (free 0 then gem Bậc Tiên 3), and deletes when out of rolls.
	dec2 := ecDecideAction(false, nil, pi, 0, board[1:], canPlant, canMake, nil, nil, pol, false, true, now)
	if dec2.Action != "accept_roll" || dec2.TaskID != 203 {
		t.Fatalf("expected member with rolls to accept_roll 28pt task 203, got %+v", dec2)
	}
	piNoRoll := pi
	piNoRoll.RefreshTimes = ecMaxRefreshLimit
	dec2Del := ecDecideAction(false, nil, piNoRoll, 0, board[1:], canPlant, canMake, nil, nil, pol, false, true, now)
	if dec2Del.Action != "delete" || dec2Del.TaskID != 203 {
		t.Fatalf("expected member out of rolls to delete 28pt task 203, got %+v", dec2Del)
	}

	// Non-sprint day: if ONLY 35pt task exists, Thành viên leaves it for Clone.
	dec3 := ecDecideAction(false, nil, pi, 0, []ecTaskInfo{board[1]}, canPlant, canMake, nil, nil, pol, false, true, now)
	if dec3.Action != "none" {
		t.Fatalf("member must leave 35pt task untouched for Clone on non-sprint day, got %+v", dec3)
	}

	// Weekend sprint (Sun before 22:00): Thành viên may take 35pt if no 50pt exists.
	dec4 := ecDecideAction(false, nil, pi, 0, []ecTaskInfo{board[1]}, canPlant, canMake, nil, nil, pol, true, true, now)
	if dec4.Action != "accept" || dec4.TaskID != 202 {
		t.Fatalf("member should take 35pt during weekend sprint, got %+v", dec4)
	}
}

func TestElixirCompSkip501AcceptOther35Tasks(t *testing.T) {
	now := time.Now().UnixMilli()
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15}
	pol := ecDefaultPolicy()

	board := []ecTaskInfo{
		ecMakeTask(401, 44000007, "", 0, 0, 1, 0), // 501 - skip
		ecMakeTask(402, 44000012, "", 0, 0, 2, 0), // 506 - accept
	}
	dec := ecDecideAction(true, nil, pi, 0, board, map[int32]bool{}, nil, nil, nil, pol, false, false, now)
	if dec.Action != "accept_roll" {
		t.Fatalf("expected clone with rolls to accept_roll when only 501/506 exist, got %+v", dec)
	}
	// Clone holding 506 with 0 progress -> MUST refresh immediately (not work 506!).
	t506 := board[1]
	decHold506 := ecDecideAction(true, &t506, pi, 0, nil, map[int32]bool{}, nil, nil, nil, pol, false, false, now)
	if decHold506.Action != "refresh" {
		t.Fatalf("expected clone holding 506 to refresh, got %+v", decHold506)
	}
	// Thành viên skips 506 as well (never accepts 506 to work).
	decTV506 := ecDecideAction(false, nil, pi, 0, board, map[int32]bool{}, nil, nil, nil, pol, false, false, now)
	if decTV506.Action == "accept" {
		t.Fatalf("expected Thành viên to skip 506, got %+v", decTV506)
	}

	// With rolls left, clone picks 501 only via accept_roll (to immediately reroll it, NEVER accept to work it).
	decOnly501 := ecDecideAction(true, nil, pi, 0, board[:1], map[int32]bool{}, nil, nil, nil, pol, false, false, now)
	if decOnly501.Action != "accept_roll" || decOnly501.TaskID != 401 {
		t.Fatalf("expected accept_roll when only 35pt 501 exists and clone has rolls, got %+v", decOnly501)
	}
	piDone := pi
	piDone.RefreshTimes = ecMaxRefreshLimit
	decOnly501NoRoll := ecDecideAction(true, nil, piDone, 0, board[:1], map[int32]bool{}, nil, nil, nil, pol, false, false, now)
	if decOnly501NoRoll.Action != "none" {
		t.Fatalf("expected none when only 35pt 501 exists and clone has no rolls, got %+v", decOnly501NoRoll)
	}

	mkt := ecMakeTask(403, 44000015, "", 999, 0, 3, 2)
	decWork := ecDecideAction(true, &mkt, pi, 0, nil, nil, nil, nil, nil, pol, false, false, now)
	if decWork.Action != "work" || decWork.CompleteTyp != 512 {
		t.Fatalf("expected work action for 512 market task, got %+v", decWork)
	}
}

func TestElixirCompRefreshFreeThenGemType3(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true}
	pol := ecDefaultPolicy()
	lowTask := ecMakeTask(501, 44000001, "860001", 999, 0, 1, 0) // 20pt

	// Server requires refreshType=0 for the first 3 free refreshes (refreshTimes < 3), else ret=21.
	piFirst := ecPlayerInfo{RefreshTimes: 1, AcceptTaskNum: 1, MaxTaskNum: 15}
	dec := ecDecideAction(false, &lowTask, piFirst, 0, nil, canPlant, nil, nil, nil, pol, false, true, now)
	if dec.Action != "refresh" || dec.RefreshType != 0 {
		t.Fatalf("expected free refreshType=0 when refreshTimes=1 (server requires free first), got %+v", dec)
	}

	// Only when UseGemRefresh is OFF does it use free refreshType=0.
	polFreeOnly := pol
	polFreeOnly.UseGemRefresh = false
	decFree := ecDecideAction(false, &lowTask, piFirst, 0, nil, canPlant, nil, nil, nil, polFreeOnly, false, true, now)
	if decFree.Action != "refresh" || decFree.RefreshType != 0 {
		t.Fatalf("expected free refreshType=0 when UseGemRefresh=false, got %+v", decFree)
	}

	// Both Clone and Thành viên with refreshTimes >= 3 use Bậc Tiên (refreshType=3 >=35pt) up to 20!
	piGem := ecPlayerInfo{RefreshTimes: 3, AcceptTaskNum: 1, MaxTaskNum: 15, LastGiveUpTime: now - 10_000}
	dec2 := ecDecideAction(true, &lowTask, piGem, 0, nil, canPlant, nil, nil, nil, pol, false, true, now)
	if dec2.Action != "refresh" || dec2.RefreshType != 3 {
		t.Fatalf("expected clone gem refreshType=3 (Bậc Tiên >=35pt), got %+v", dec2)
	}
	decTVGem := ecDecideAction(false, &lowTask, piGem, 0, nil, canPlant, nil, nil, nil, pol, false, true, now)
	if decTVGem.Action != "refresh" || decTVGem.RefreshType != 3 {
		t.Fatalf("expected member gem refreshType=3 (Bậc Tiên >=35pt) up to 20 rolls, got %+v", decTVGem)
	}

	// Beyond limit 20 -> stop refreshing (giveup if CD ready, never refresh).
	piMax := ecPlayerInfo{RefreshTimes: 20, AcceptTaskNum: 1, MaxTaskNum: 15, LastGiveUpTime: now - 10_000}
	dec3 := ecDecideAction(false, &lowTask, piMax, 0, nil, canPlant, nil, nil, nil, pol, false, true, now)
	if dec3.Action == "refresh" {
		t.Fatalf("must not refresh beyond limit 20, got %+v", dec3)
	}
}

func TestElixirCompScarcityRarestPlantFirst(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true, 860002: true}
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15}
	pol := ecDefaultPolicy()

	board := []ecTaskInfo{
		ecMakeTask(601, 44000004, "860001", 0, 0, 1, 0),
		ecMakeTask(602, 44000004, "860002", 0, 0, 2, 0),
	}
	plantFreq := map[int32]int{860001: 10, 860002: 1}
	dec := ecDecideAction(false, nil, pi, 0, board, canPlant, nil, nil, plantFreq, pol, false, true, now)
	if dec.Action != "accept" || dec.TaskID != 602 {
		t.Fatalf("expected rarest plant task 602 to be picked first, got %+v", dec)
	}
}

func TestElixirCompNewSeasonHerbNames(t *testing.T) {
	for id, want := range map[int32]string{
		864034: "Thương Hải Huyền Châu Tảo",
		864035: "Kim Linh Đạo Quả",
		864036: "Tử Lôi Quyết",
	} {
		if got := ecHerbName(id); got != want {
			t.Fatalf("herb %d: got %q, want %q", id, got, want)
		}
	}
}

func TestElixirCompCompleteBoxAndPlantPriority(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true}
	pi := ecPlayerInfo{AcceptTaskNum: 1, MaxTaskNum: 15}
	pol := ecDefaultPolicy()

	doneTask := ecMakeTask(301, 44000004, "860001", 999, 0, 1, 200)
	dec := ecDecideAction(false, &doneTask, pi, 2, nil, canPlant, nil, nil, nil, pol, false, true, now)
	if dec.Action != "complete" || dec.TaskID != 301 {
		t.Fatalf("expected complete for finished task, got %+v", dec)
	}

	wipTask := ecMakeTask(301, 44000004, "860001", 999, 0, 1, 50)
	dec2 := ecDecideAction(false, &wipTask, pi, 1, nil, canPlant, nil, nil, nil, pol, false, true, now)
	if dec2.Action != "getbox" {
		t.Fatalf("expected getbox when rewardCount>0, got %+v", dec2)
	}

	dec3 := ecDecideAction(false, &wipTask, pi, 0, nil, canPlant, nil, nil, nil, pol, false, true, now)
	if dec3.Action != "work" || dec3.PlantID != 860001 {
		t.Fatalf("expected work plant 860001, got %+v", dec3)
	}
}

func TestElixirCompSharedPlantBoardAggregation(t *testing.T) {
	members := []*ecMemberState{
		{ID: "1", Name: "TV_A", ClanID: 77, ClanName: "BangX", IsClone: false, Role: "tv", Enabled: true, CanPlant: []int32{860001, 860002}},
		{ID: "2", Name: "Clone_B", ClanID: 77, ClanName: "BangX", IsClone: true, Role: "clone", Enabled: true, CanPlant: []int32{860001, 860003}},
		{ID: "3", Name: "Disabled_C", ClanID: 77, ClanName: "BangX", IsClone: true, Role: "clone", Enabled: false, CanPlant: []int32{860004}},
	}
	boards := ecBuildGuildBoards(members, map[int64]*ecGuildCache{})
	if len(boards) != 1 {
		t.Fatalf("expected 1 guild board, got %d", len(boards))
	}
	gb := boards[0]
	if gb.MemberCount != 1 || gb.CloneCount != 1 || len(gb.Plants) != 3 {
		t.Fatalf("unexpected guild summary: %+v", gb)
	}
	if gb.Plants[0].PlantID != 860001 || gb.Plants[0].TotalCount != 2 {
		t.Fatalf("unexpected top shared plant: %+v", gb.Plants[0])
	}
}

func TestElixirCompWireProtocolRoundTrip(t *testing.T) {
	p := tmTestPlayer()

	var packedPlants []byte
	packedPlants = protowire.AppendVarint(packedPlants, 860001)
	packedPlants = protowire.AppendVarint(packedPlants, 860002)

	var taskMsg []byte
	taskMsg = tmArg(taskMsg, 1, 555)
	taskMsg = tmArg(taskMsg, 2, 44000004) // 50pt
	taskMsg = tmArg(taskMsg, 3, 0)
	taskMsg = tmArg(taskMsg, 7, 1)
	taskMsg = protowire.AppendBytes(protowire.AppendTag(taskMsg, 9, protowire.BytesType), []byte("860001"))

	var piMsg []byte
	piMsg = tmArg(piMsg, 2, 1)
	piMsg = tmArg(piMsg, 3, 18)

	var tlRsp []byte
	tlRsp = tmArg(tlRsp, 1, 0)
	tlRsp = protowire.AppendBytes(protowire.AppendTag(tlRsp, 2, protowire.BytesType), taskMsg)
	tlRsp = protowire.AppendBytes(protowire.AppendTag(tlRsp, 3, protowire.BytesType), piMsg)
	tlRsp = protowire.AppendBytes(protowire.AppendTag(tlRsp, 6, protowire.BytesType), packedPlants)

	var enterRsp []byte
	enterRsp = tmArg(enterRsp, 1, 0)
	enterRsp = tmArg(enterRsp, 2, 3)
	enterRsp = tmArg(enterRsp, 3, 2)

	var acceptRsp []byte
	acceptRsp = tmArg(acceptRsp, 1, 0)
	acceptRsp = protowire.AppendBytes(protowire.AppendTag(acceptRsp, 2, protowire.BytesType), taskMsg)
	acceptRsp = protowire.AppendBytes(protowire.AppendTag(acceptRsp, 3, protowire.BytesType), piMsg)

	sentCount := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3 {
			<-p.writeChan
			sentCount++
			time.Sleep(5 * time.Millisecond)
			p.tmStock.mu.Lock()
			hasEnter := p.tmStock.pending["8bda"] != nil
			hasTL := p.tmStock.pending["8bdc"] != nil
			hasAcc := p.tmStock.pending["8bde"] != nil
			p.tmStock.mu.Unlock()
			switch {
			case hasEnter:
				p.tmInbox("8bda", enterRsp)
			case hasTL:
				p.tmInbox("8bdc", tlRsp)
			case hasAcc:
				p.tmInbox("8bde", acceptRsp)
			}
		}
	}()

	p.tmStock.mu.Lock()
	p.tmStock.clanID = 888
	p.tmStock.clanName = "BangTest"
	p.tmStock.clanKnown = true
	p.tmStock.mu.Unlock()

	tb := &TeleBot{}
	h := tb.ecHub(1)
	h.policy.AutoPlant = false
	u := ecAccountInfo{ID: "42", Name: "ThanhVien1", PDClone: false}
	msg := tb.ecSyncAccount(h, u, p, true)
	<-done
	if sentCount != 3 {
		t.Fatalf("expected 3 requests (enter, tasklist, accept 50pt), got %d (%s)", sentCount, msg)
	}
	if h.memberStates["42"] == nil || len(h.memberStates["42"].CanPlant) != 2 {
		t.Fatalf("expected 2 parsed canPlant IDs, got %+v", h.memberStates["42"])
	}
	if h.memberStates["42"].CurTask == nil || h.memberStates["42"].CurTask.Score != 50 {
		t.Fatalf("expected accepted 50pt task on member, got %+v", h.memberStates["42"].CurTask)
	}
}

func TestElixirCompPersistAutoRun(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "elixir_comp_config.json")
	tb1 := &TeleBot{ecStatePath: cfgPath}
	h1 := tb1.ecHub(1)
	h1.mu.Lock()
	h1.enabled["10"] = true
	h1.enabled["20"] = true
	h1.autoRun = true
	h1.intervalSec = 25
	h1.policy.AutoBuyMax = true
	h1.policy.UseGemRefresh = true
	h1.mu.Unlock()
	tb1.ecSaveState(h1)

	tb2 := &TeleBot{ecStatePath: cfgPath}
	h2 := tb2.ecHub(1)
	if !h2.autoRun || h2.intervalSec != 25 || !h2.enabled["10"] || !h2.enabled["20"] {
		t.Fatalf("persisted state not restored properly: autoRun=%v interval=%d enabled=%v", h2.autoRun, h2.intervalSec, h2.enabled)
	}
	if !h2.policy.AutoBuyMax || !h2.policy.UseGemRefresh {
		t.Fatalf("persisted policy not restored: %+v", h2.policy)
	}
}

func TestElixirCompDeletedTaskIsRefreshing(t *testing.T) {
	now := time.Now().UnixMilli()
	// deleteTime is in the PAST (when the task was deleted, NOT when it respawns!).
	// It MUST be marked "refreshing" so no account tries to accept it and hit ret=35804.
	delTask := ecMakeTask(801, 44000010, "", 0, now-75_000, 1, 0)
	if delTask.State != "refreshing" {
		t.Fatalf("expected deleted task (delTime=now-75s) to have state=refreshing, got %q", delTask.State)
	}
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15}
	dec := ecDecideAction(true, nil, pi, 0, []ecTaskInfo{delTask}, map[int32]bool{}, nil, nil, nil, ecDefaultPolicy(), false, false, now)
	if dec.Action != "none" {
		t.Fatalf("must not accept/roll a deleted task (avoids 35804), got %+v", dec)
	}
}

func TestElixirCompMemberTakes35WhenAllowed(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860002: true}
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15}
	pol := ecDefaultPolicy()
	pol.TVAllow35 = true
	t35 := ecMakeTask(802, 44000003, "860002", 0, 0, 1, 0)
	dec := ecDecideAction(false, nil, pi, 0, []ecTaskInfo{t35}, canPlant, nil, nil, nil, pol, false, false, now)
	if dec.Action != "accept" || dec.TaskID != 802 {
		t.Fatalf("expected member with TVAllow35=true to accept 35pt task when no 50pt exists, got %+v", dec)
	}
}

func TestElixirCompOrderTaskField4(t *testing.T) {
	p := tmTestPlayer()
	// Build ElixirUserInfo (grassInfos field 5: grassId=860001, num=100).
	var grass []byte
	grass = tmArg(grass, 1, 860001)
	grass = tmArg(grass, 2, 100)
	var ui []byte
	ui = protowire.AppendBytes(protowire.AppendTag(ui, 5, protowire.BytesType), grass)

	// Build ElixirOrderInfo (destinyOrderInfos field 1 -> grassInfos field 2: grassId=860001, num=50).
	var needGrass []byte
	needGrass = tmArg(needGrass, 1, 860001)
	needGrass = tmArg(needGrass, 2, 50)
	var destOrd []byte
	destOrd = tmArg(destOrd, 1, 1)
	destOrd = protowire.AppendBytes(protowire.AppendTag(destOrd, 2, protowire.BytesType), needGrass)
	var ordInfo []byte
	ordInfo = protowire.AppendBytes(protowire.AppendTag(ordInfo, 1, protowire.BytesType), destOrd)

	// ElixirEnterHomeResp: ret=1, userInfo=2, orderInfo=4 (NOT 7!).
	var homeRsp []byte
	homeRsp = tmArg(homeRsp, 1, 0)
	homeRsp = protowire.AppendBytes(protowire.AppendTag(homeRsp, 2, protowire.BytesType), ui)
	homeRsp = protowire.AppendBytes(protowire.AppendTag(homeRsp, 4, protowire.BytesType), ordInfo)

	pushRsp := tmArg(nil, 1, 0)

	go func() {
		for range 2 {
			<-p.writeChan
			time.Sleep(5 * time.Millisecond)
			p.tmStock.mu.Lock()
			hasHome := p.tmStock.pending["8aae"] != nil
			hasPush := p.tmStock.pending["8abb"] != nil
			p.tmStock.mu.Unlock()
			if hasHome {
				p.tmInbox("8aae", homeRsp)
			} else if hasPush {
				p.tmInbox("8abb", pushRsp)
			}
		}
	}()

	n, err := ecWorkOrderTask(p, 5)
	if err != nil || n != 1 {
		t.Fatalf("expected ecWorkOrderTask to submit 1 order from field 4, got n=%d err=%v", n, err)
	}
}

func TestElixirCompUnplayableGuildTaskDelete(t *testing.T) {
	guildPlants := map[int32]bool{860001: true}
	guildMake := map[int32]bool{}

	t501 := ecMakeTask(901, 44000007, "", 0, 0, 1, 0)       // 35pt 501 (skip)
	t50Dead := ecMakeTask(902, 44000004, "869999", 0, 0, 2, 0) // 50pt nobody can plant
	t50Live := ecMakeTask(903, 44000004, "860001", 0, 0, 3, 0) // 50pt someone CAN plant
	t35Dead := ecMakeTask(904, 44000003, "868888", 0, 0, 4, 0) // 35pt nobody can plant
	t512 := ecMakeTask(905, 44000015, "", 0, 0, 5, 0)       // 35pt Chợ Tiên Tài (anyone can do)

	// 501 is always deleteable even before guildSynced.
	if !ecShouldDeleteSlot(t501, guildPlants, guildMake, false, false) {
		t.Fatal("expected 501 to be deleteable")
	}
	// Before guildSynced=true, do NOT delete unplanted 35/50 (safety guard!).
	if ecShouldDeleteSlot(t50Dead, guildPlants, guildMake, false, true) {
		t.Fatal("must not delete 50pt plant before guildSynced=true")
	}
	// After guildSynced=true: 50pt dead is KEPT when deleteDead50=false, DELETED when deleteDead50=true!
	if ecShouldDeleteSlot(t50Dead, guildPlants, guildMake, true, false) {
		t.Fatal("must keep dead 50pt plant when deleteDead50=false")
	}
	if !ecShouldDeleteSlot(t50Dead, guildPlants, guildMake, true, true) {
		t.Fatal("expected unplayable 50pt plant to be deleteable when deleteDead50=true")
	}
	if !ecShouldDeleteSlot(t35Dead, guildPlants, guildMake, true, false) {
		t.Fatal("expected unplayable 35pt plant to be deleteable after guildSynced")
	}
	if ecShouldDeleteSlot(t50Live, guildPlants, guildMake, true, true) {
		t.Fatal("must keep playable 50pt plant")
	}
	if ecShouldDeleteSlot(t512, guildPlants, guildMake, true, true) {
		t.Fatal("must keep 35pt Chợ Tiên Tài (512)")
	}
}

func TestElixirCompSkip514AndCap506(t *testing.T) {
	now := time.Now().UnixMilli()
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15, RefreshTimes: 3}
	pol := ecDefaultPolicy()

	// 44000018 = 35pt type 514 (Thu hái 15 Linh Thực Đan Hữu -> MUST SKIP & DELETEABLE)
	t514 := ecMakeTask(951, 44000018, "", 0, 0, 1, 0)
	if ecCanDoTask(t514, nil, nil) {
		t.Fatal("514 friend harvest must be skipped")
	}
	if !ecShouldDeleteSlot(t514, map[int32]bool{}, map[int32]bool{}, false, false) {
		t.Fatal("514 friend harvest must be deleteable from guild board")
	}
	// With rolls left, clone picks 514 only via accept_roll (to reroll Bậc Tiên), NEVER accept to work it.
	dec := ecDecideAction(true, nil, pi, 0, []ecTaskInfo{t514}, nil, nil, nil, nil, pol, false, false, now)
	if dec.Action != "accept_roll" || dec.RefreshType != 3 {
		t.Fatalf("clone must accept_roll (not accept) 514 task when rolls remain, got %+v", dec)
	}
	piDone := pi
	piDone.RefreshTimes = ecMaxRefreshLimit
	decNoRoll := ecDecideAction(true, nil, piDone, 0, []ecTaskInfo{t514}, nil, nil, nil, nil, pol, false, false, now)
	if decNoRoll.Action != "none" {
		t.Fatalf("clone must not accept 514 task when out of rolls, got %+v", decNoRoll)
	}
	// If currently holding 514 with 0 progress -> refresh via Bậc Tiên (refreshType=3).
	decRef := ecDecideAction(true, &t514, pi, 0, nil, nil, nil, nil, nil, pol, false, false, now)
	if decRef.Action != "refresh" || decRef.RefreshType != 3 {
		t.Fatalf("expected refresh type=3 for held 514 task, got %+v", decRef)
	}

	// Order 506 daily counter resets across VN days.
	tb := &TeleBot{}
	h := tb.ecHub(1)
	d1 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.FixedZone("UTC+7", 7*3600))
	d2 := time.Date(2026, 12, 18, 0, 5, 0, 0, time.FixedZone("UTC+7", 7*3600))
	h.incOrder506Count("u1", d1)
	h.incOrder506Count("u1", d1)
	if got := h.getOrder506Count("u1", d1); got != 2 {
		t.Fatalf("expected 2 on day 1, got %d", got)
	}
	if got := h.getOrder506Count("u1", d2); got != 0 {
		t.Fatalf("expected reset to 0 on day 2, got %d", got)
	}
}

func TestElixirCompMemberPriority50Then506Then35(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true, 860002: true}
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15, RefreshTimes: 5}
	pol := ecDefaultPolicy()
	pol.TVAllow35 = true

	t50 := ecMakeTask(961, 44000004, "860001", 0, 0, 1, 0) // 50pt plant
	t506 := ecMakeTask(962, 44000012, "", 0, 0, 2, 0)      // 35pt 506 order
	t35 := ecMakeTask(963, 44000003, "860002", 0, 0, 3, 0) // 35pt plant

	// 1) All 3 exist -> Thành viên picks 50pt first!
	d1 := ecDecideAction(false, nil, pi, 0, []ecTaskInfo{t35, t506, t50}, canPlant, nil, nil, nil, pol, false, false, now)
	if d1.Action != "accept" || d1.TaskID != 961 {
		t.Fatalf("expected TV to pick 50pt first, got %+v", d1)
	}
	// 2) No 50pt -> Thành viên skips 506 and picks 35pt plant (when TVAllow35 or sprint)!
	d2 := ecDecideAction(false, nil, pi, 0, []ecTaskInfo{t35, t506}, canPlant, nil, nil, nil, pol, false, false, now)
	if d2.Action != "accept" || d2.TaskID != 963 {
		t.Fatalf("expected TV to skip 506 and pick 35pt plant, got %+v", d2)
	}
	// 3) No 50pt, no 506 -> Thành viên picks 35pt plant!
	d3 := ecDecideAction(false, nil, pi, 0, []ecTaskInfo{t35}, canPlant, nil, nil, nil, pol, false, false, now)
	if d3.Action != "accept" || d3.TaskID != 963 {
		t.Fatalf("expected TV to pick 35pt plant third, got %+v", d3)
	}
}

func TestElixirCompCloneTakes50WhenNoTVHasPlant(t *testing.T) {
	now := time.Now().UnixMilli()
	clonePlants := map[int32]bool{860001: true}
	pi := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 15}
	pol := ecDefaultPolicy()
	t50 := ecMakeTask(971, 44000004, "860001", 0, 0, 1, 0)

	// Case 1: A Thành viên HAS 860001 -> Clone MUST yield (none).
	tvHas := map[int32]bool{860001: true}
	if d := ecDecideAction(true, nil, pi, 0, []ecTaskInfo{t50}, clonePlants, nil, nil, nil, pol, false, false, now, tvHas); d.Action != "none" {
		t.Fatalf("clone must yield 50pt when a TV has the plant, got %+v", d)
	}
	// Case 2: NO Thành viên has 860001 (empty map after guildSynced) -> Clone takes 50pt!
	tvEmpty := map[int32]bool{}
	if d := ecDecideAction(true, nil, pi, 0, []ecTaskInfo{t50}, clonePlants, nil, nil, nil, pol, false, false, now, tvEmpty); d.Action != "accept" || d.TaskID != 971 {
		t.Fatalf("clone should take 50pt when NO TV in guild has the plant, got %+v", d)
	}
}


func TestElixirCompPushAndBuySellWire(t *testing.T) {
	push := ecEncodePushSell(860003, 1, 10, 2, "5120")
	var gotGrass, gotNum, gotPrice, gotIdx int32
	var gotPwd string
	for _, f := range tmFields(push) {
		switch f.n {
		case 1:
			gotGrass = int32(f.i)
		case 2:
			gotNum = int32(f.i)
		case 3:
			gotPrice = int32(f.i)
		case 4:
			gotIdx = int32(f.i)
		case 5:
			gotPwd = string(f.b)
		}
	}
	if gotGrass != 860003 || gotNum != 1 || gotPrice != 10 || gotIdx != 2 || gotPwd != "5120" {
		t.Fatalf("push encode mismatch: grass=%d num=%d price=%d idx=%d pwd=%q", gotGrass, gotNum, gotPrice, gotIdx, gotPwd)
	}

	buy := ecEncodeBuySell(2, 71007699999, "5120")
	var bIdx int32
	var bPID int64
	var bPwd string
	for _, f := range tmFields(buy) {
		switch f.n {
		case 1:
			bIdx = int32(f.i)
		case 2:
			bPID = f.i
		case 3:
			bPwd = string(f.b)
		}
	}
	if bIdx != 2 || bPID != 71007699999 || bPwd != "5120" {
		t.Fatalf("buy encode mismatch: idx=%d pid=%d pwd=%q", bIdx, bPID, bPwd)
	}
}


func TestElixirCompAllClonesOutOfRollsGate(t *testing.T) {
	now := time.Now()
	pol := ecDefaultPolicy()
	h := &ecHub{
		backoffUntil: map[string]time.Time{},
		memberStates: map[string]*ecMemberState{
			"c1": {ID: "c1", ClanID: 100, Enabled: true, Online: true, IsClone: true, MaxTaskNum: 15, RefreshTimes: 20},
			"c2": {ID: "c2", ClanID: 100, Enabled: true, Online: true, IsClone: true, MaxTaskNum: 15, RefreshTimes: 19},
			"tv": {ID: "tv", ClanID: 100, Enabled: true, Online: true, IsClone: false, MaxTaskNum: 15, RefreshTimes: 0},
		},
	}
	if ecAllClonesOutOfRollsLocked(h, 100, false, pol, now) {
		t.Fatal("must be false before guildSynced")
	}
	if ecAllClonesOutOfRollsLocked(h, 100, true, pol, now) {
		t.Fatal("must be false while clone c2 still has 19/20 rolls")
	}
	h.memberStates["c2"].RefreshTimes = 20
	if !ecAllClonesOutOfRollsLocked(h, 100, true, pol, now) {
		t.Fatal("must be true once all online enabled clones reach 20/20 (ignoring Thành viên refreshTimes)")
	}
}


func TestElixirCompReserveLastSlotAndSkip506ForTV(t *testing.T) {
	now := time.Now().UnixMilli()
	pol := ecDefaultPolicy()
	canPlant := map[int32]bool{860001: true, 860002: true}

	t50 := ecMakeTask(1001, 44000004, "860001", 0, 0, 1, 0) // 50pt
	t35 := ecMakeTask(1002, 44000003, "860002", 0, 0, 2, 0) // 35pt
	t506 := ecMakeTask(1003, 44000012, "", 0, 0, 3, 0)      // 35pt 506
	t20 := ecMakeTask(1004, 44000001, "860002", 0, 0, 4, 0) // 20pt

	// Thành viên MUST skip 506 now (never accept to work).
	piTV := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 21, RefreshTimes: 3}
	decTV := ecDecideAction(false, nil, piTV, 0, []ecTaskInfo{t506}, canPlant, nil, nil, nil, pol, false, false, now)
	if decTV.Action == "accept" {
		t.Fatalf("Thành viên must not accept 506, got %+v", decTV)
	}
	if !ecIsUnplayableByGuild(t506, map[int32]bool{}, map[int32]bool{}, false) {
		t.Fatal("506 must be deleteable from guild board now")
	}

	// Non-last day (!sprint), Clone at 20/21 (1 slot left): MUST NOT accept t35/t50 to work; MUST accept_roll t20!
	piLast := ecPlayerInfo{AcceptTaskNum: 20, MaxTaskNum: 21, RefreshTimes: 5}
	decLast := ecDecideAction(true, nil, piLast, 0, []ecTaskInfo{t35, t20}, canPlant, nil, nil, nil, pol, false, false, now, map[int32]bool{})
	if decLast.Action != "accept_roll" || decLast.TaskID != 1004 {
		t.Fatalf("clone on last slot must only accept_roll t20, got %+v", decLast)
	}
	// If only doable t35 exists on last slot (and rolls left), clone must NOT roll over it or accept it.
	decOnlyGood := ecDecideAction(true, nil, piLast, 0, []ecTaskInfo{t35}, canPlant, nil, nil, nil, pol, false, false, now, map[int32]bool{})
	if decOnlyGood.Action != "none" {
		t.Fatalf("clone on last slot must leave doable t35 for others, got %+v", decOnlyGood)
	}
	// While holding the 21st/21 task (AcceptTaskNum==21) with CurProgress==0 and it's a good 50pt for TV -> giveup + CallTV!
	piHoldingLast := ecPlayerInfo{AcceptTaskNum: 21, MaxTaskNum: 21, RefreshTimes: 5}
	decHold := ecDecideAction(true, &t50, piHoldingLast, 0, nil, canPlant, nil, nil, nil, pol, false, false, now, map[int32]bool{860001: true})
	if decHold.Action != "giveup" || !decHold.CallTV {
		t.Fatalf("clone holding last slot 50pt for TV must giveup+CallTV, got %+v", decHold)
	}
	// On Sunday sprint (sprint==true), Clone at 20/21 CAN accept t35 to finish its final slot!
	decSprint := ecDecideAction(true, nil, piLast, 0, []ecTaskInfo{t35}, canPlant, nil, nil, nil, pol, true, false, now, map[int32]bool{})
	if decSprint.Action != "accept" || decSprint.TaskID != 1002 {
		t.Fatalf("on Sunday sprint clone may accept final slot t35, got %+v", decSprint)
	}
	// Thành viên on last slot (20/21, !sprint) MUST NOT accept 50pt; rolls t20 instead.
	piTVLast := ecPlayerInfo{AcceptTaskNum: 20, MaxTaskNum: 21, RefreshTimes: 0}
	decTVLast := ecDecideAction(false, nil, piTVLast, 0, []ecTaskInfo{t50, t20}, canPlant, nil, nil, nil, pol, false, false, now)
	if decTVLast.Action != "accept_roll" || decTVLast.TaskID != 1004 {
		t.Fatalf("Thành viên on last slot must only accept_roll t20, got %+v", decTVLast)
	}
}

func TestElixirCompMemberRolls20AndYieldsCorrectly(t *testing.T) {
	now := time.Now().UnixMilli()
	pol := ecDefaultPolicy()
	tvSelfPlants := map[int32]bool{860001: true}
	otherTVPlants := map[int32]bool{860002: true}
	clonePlants := map[int32]bool{860003: true}
	pi := ecPlayerInfo{AcceptTaskNum: 1, MaxTaskNum: 21, RefreshTimes: 5} // gem roll Bậc Tiên active (5 < 20)

	// 1) TV rolls 50pt that ITSELF can plant -> work it!
	t50Self := ecMakeTask(1101, 44000004, "860001", 999, 0, 1, 0)
	d1 := ecDecideAction(false, &t50Self, pi, 0, nil, tvSelfPlants, nil, nil, nil, pol, false, false, now, otherTVPlants, clonePlants)
	if d1.Action != "work" || d1.PlantID != 860001 {
		t.Fatalf("TV must work 50pt task it can plant, got %+v", d1)
	}

	// 2) TV rolls 50pt that ITSELF cannot plant, but OTHER TV has -> giveup + CallTV!
	t50OtherTV := ecMakeTask(1102, 44000004, "860002", 999, 0, 2, 0)
	d2 := ecDecideAction(false, &t50OtherTV, pi, 0, nil, tvSelfPlants, nil, nil, nil, pol, false, false, now, otherTVPlants, clonePlants)
	if d2.Action != "giveup" || !d2.CallTV {
		t.Fatalf("TV must giveup+CallTV 50pt task owned by another TV, got %+v", d2)
	}

	// 3) TV rolls 50pt that NO TV has -> keep rolling Bậc Tiên (refreshType=3)!
	t50NoTV := ecMakeTask(1103, 44000004, "869999", 999, 0, 3, 0)
	d3 := ecDecideAction(false, &t50NoTV, pi, 0, nil, tvSelfPlants, nil, nil, nil, pol, false, false, now, otherTVPlants, clonePlants)
	if d3.Action != "refresh" || d3.RefreshType != ecRefreshType35Up {
		t.Fatalf("TV must keep rolling 50pt task that no TV can plant, got %+v", d3)
	}

	// 4) TV rolls 35pt Chợ Tiên Tài (512) -> giveup for Clone!
	t35Mkt := ecMakeTask(1104, 44000015, "", 999, 0, 4, 0)
	d4 := ecDecideAction(false, &t35Mkt, pi, 0, nil, tvSelfPlants, nil, nil, nil, pol, false, false, now, otherTVPlants, clonePlants)
	if d4.Action != "giveup" || d4.TaskID != 1104 {
		t.Fatalf("TV must giveup 35pt Chợ Tiên Tài (512) for Clone, got %+v", d4)
	}

	// 5) TV rolls 35pt plant that a Clone CAN plant -> giveup for Clone!
	t35CloneHas := ecMakeTask(1105, 44000003, "860003", 999, 0, 5, 0)
	d5 := ecDecideAction(false, &t35CloneHas, pi, 0, nil, tvSelfPlants, nil, nil, nil, pol, false, false, now, otherTVPlants, clonePlants)
	if d5.Action != "giveup" || d5.TaskID != 1105 {
		t.Fatalf("TV must giveup 35pt plant that a Clone can do, got %+v", d5)
	}

	// 6) TV rolls 35pt plant that NO Clone can plant -> keep rolling Bậc Tiên (refreshType=3)!
	t35NoClone := ecMakeTask(1106, 44000003, "868888", 999, 0, 6, 0)
	d6 := ecDecideAction(false, &t35NoClone, pi, 0, nil, tvSelfPlants, nil, nil, nil, pol, false, false, now, otherTVPlants, clonePlants)
	if d6.Action != "refresh" || d6.RefreshType != ecRefreshType35Up {
		t.Fatalf("TV must keep rolling 35pt plant that no Clone can plant, got %+v", d6)
	}
}

func TestElixirCompUnionRankParser(t *testing.T) {
	var u1 []byte
	u1 = pwVarintField(u1, 1, 7100729139)
	u1 = ubTestStringField(u1, 4, "Bee•Kingdom")
	u1 = pwVarintField(u1, 7, 710072)
	u1 = pwVarintField(u1, 8, 55)
	var r1 []byte
	r1 = pwVarintField(r1, 1, 1)
	r1 = ubTestBytesField(r1, 2, u1)
	r1 = pwVarintField(r1, 3, 18500)
	r1 = pwVarintField(r1, 4, 1)

	var u2 []byte
	u2 = pwVarintField(u2, 1, 7100720001)
	u2 = ubTestStringField(u2, 4, "RivalGuild")
	u2 = pwVarintField(u2, 7, 710070)
	u2 = pwVarintField(u2, 8, 48)
	var r2 []byte
	r2 = pwVarintField(r2, 1, 2)
	r2 = ubTestBytesField(r2, 2, u2)
	r2 = pwVarintField(r2, 3, 17200)
	r2 = pwVarintField(r2, 4, 2)

	var rsp []byte
	rsp = pwVarintField(rsp, 1, 0)
	rsp = ubTestBytesField(rsp, 2, r2)
	rsp = ubTestBytesField(rsp, 2, r1)
	rows := ecParseUnionRankList(tmFields(rsp))
	if len(rows) != 2 {
		t.Fatalf("want 2 union rank rows, got %d", len(rows))
	}
	if rows[0].Rank != 1 || rows[0].UnionName != "Bee•Kingdom" || rows[0].Score != 18500 || rows[0].ServerID != 710072 || rows[0].MemberNum != 55 || rows[0].UpgradeType != 1 {
		t.Fatalf("row[0] mismatch: %+v", rows[0])
	}
	if rows[1].Rank != 2 || rows[1].UnionName != "RivalGuild" || rows[1].Score != 17200 {
		t.Fatalf("row[1] mismatch: %+v", rows[1])
	}
}

func TestElixirCompDoAllDoableMode(t *testing.T) {
	now := time.Now().UnixMilli()
	canPlant := map[int32]bool{860001: true, 860002: true}

	t20 := ecMakeTask(1201, 44000001, "860001", 0, 0, 1, 0) // 20pt plant (doable)
	t35 := ecMakeTask(1202, 44000003, "860002", 0, 0, 2, 0) // 35pt plant (doable)
	t506 := ecMakeTask(1203, 44000012, "", 0, 0, 3, 0)      // 35pt 506 (still skipped!)
	t512 := ecMakeTask(1204, 44000015, "", 0, 0, 4, 0)      // 35pt Chợ Tiên Tài (doable)

	// 1) DoAllClone=true, DoAllTV=false: Clone unlocks last slot & accepts 20pt; TV STILL reserves last slot & only accept_roll!
	polCloneOnly := ecDefaultPolicy()
	polCloneOnly.DoAllClone = true
	piLast := ecPlayerInfo{AcceptTaskNum: 20, MaxTaskNum: 21, RefreshTimes: 0}
	dCloneLow := ecDecideAction(true, nil, piLast, 0, []ecTaskInfo{t20, t506}, canPlant, nil, nil, nil, polCloneOnly, false, true, now)
	if dCloneLow.Action != "accept" || dCloneLow.TaskID != 1201 {
		t.Fatalf("DoAllClone: clone on last slot must accept doable 20pt task 1201, got %+v", dCloneLow)
	}
	dTVStillNormal := ecDecideAction(false, nil, piLast, 0, []ecTaskInfo{t20, t506}, canPlant, nil, nil, nil, polCloneOnly, false, true, now)
	if dTVStillNormal.Action != "accept_roll" || dTVStillNormal.TaskID != 1201 {
		t.Fatalf("DoAllClone only: TV must stay on normal last-slot roll mode, got %+v", dTVStillNormal)
	}

	// 2) DoAllTV=true, DoAllClone=false: TV unlocks last slot & accepts 20pt/35pt; Clone STILL reserves last slot!
	polTVOnly := ecDefaultPolicy()
	polTVOnly.DoAllTV = true
	dTVLow := ecDecideAction(false, nil, piLast, 0, []ecTaskInfo{t20, t506}, canPlant, nil, nil, nil, polTVOnly, false, true, now)
	if dTVLow.Action != "accept" || dTVLow.TaskID != 1201 {
		t.Fatalf("DoAllTV: TV on last slot must accept doable 20pt task 1201, got %+v", dTVLow)
	}
	dCloneStillNormal := ecDecideAction(true, nil, piLast, 0, []ecTaskInfo{t20, t506}, canPlant, nil, nil, nil, polTVOnly, false, true, now)
	if dCloneStillNormal.Action != "accept_roll" || dCloneStillNormal.TaskID != 1201 {
		t.Fatalf("DoAllTV only: Clone must stay on normal last-slot roll mode, got %+v", dCloneStillNormal)
	}

	// 3) Still prefers higher-score doable tasks (35pt before 20pt, 512 for Clone).
	dTV35 := ecDecideAction(false, nil, piLast, 0, []ecTaskInfo{t20, t35}, canPlant, nil, nil, nil, polTVOnly, false, true, now)
	if dTV35.Action != "accept" || dTV35.TaskID != 1202 {
		t.Fatalf("DoAllTV: TV must prefer 35pt over 20pt, got %+v", dTV35)
	}
	dClone512 := ecDecideAction(true, nil, piLast, 0, []ecTaskInfo{t20, t35, t512}, canPlant, nil, nil, nil, polCloneOnly, false, true, now)
	if dClone512.Action != "accept" || dClone512.TaskID != 1204 {
		t.Fatalf("DoAllClone: clone must prefer 512 Chợ Tiên Tài, got %+v", dClone512)
	}

	// 4) Holding a doable 20pt task on last slot with DoAllTV -> work it immediately (NEVER refresh or giveup!).
	piHold := ecPlayerInfo{AcceptTaskNum: 21, MaxTaskNum: 21, RefreshTimes: 0}
	dWork := ecDecideAction(false, &t20, piHold, 0, nil, canPlant, nil, nil, nil, polTVOnly, false, false, now)
	if dWork.Action != "work" || dWork.PlantID != 860001 {
		t.Fatalf("DoAllTV: holding doable 20pt must work immediately, got %+v", dWork)
	}

	// 5) 506/501/514 remain skipped (never accepted to work).
	piNoRoll := ecPlayerInfo{AcceptTaskNum: 0, MaxTaskNum: 21, RefreshTimes: ecMaxRefreshLimit}
	d506 := ecDecideAction(false, nil, piNoRoll, 0, []ecTaskInfo{t506}, canPlant, nil, nil, nil, polTVOnly, false, false, now)
	if d506.Action == "accept" {
		t.Fatalf("DoAllTV: must still skip 506, got %+v", d506)
	}

	// 6) Guild sweep-delete MUST NOT delete doable <35pt tasks while either DoAllClone or DoAllTV is ON!
	if ecShouldDeleteSlot(t20, canPlant, map[int32]bool{}, true, true, true) {
		t.Fatal("DoAll: must NOT sweep-delete doable 20pt plant task")
	}
	if !ecShouldDeleteSlot(t506, canPlant, map[int32]bool{}, true, true, true) {
		t.Fatal("DoAll: 506 must remain deleteable")
	}
}

func TestElixirCompLeaderDeleteDead20_28_35(t *testing.T) {
	guildPlants := map[int32]bool{861001: true}
	guildMake := map[int32]bool{}

	cases := []struct {
		name   string
		task   ecTaskInfo
		synced bool
		want   bool
	}{
		{"20pt 5 đơn Dược Tiên (506)", ecTaskInfo{TaskID: 1, State: "available", Score: 20, CompleteType: 506}, false, true},
		{"28pt 10 đơn Dược Tiên (506)", ecTaskInfo{TaskID: 2, State: "available", Score: 28, CompleteType: 506}, false, true},
		{"35pt 15 đơn Dược Tiên (506)", ecTaskInfo{TaskID: 3, State: "available", Score: 35, CompleteType: 506}, false, true},
		{"20pt Thu hoạch Đan Hữu (514)", ecTaskInfo{TaskID: 4, State: "available", Score: 20, CompleteType: 514}, false, true},
		{"28pt Nâng cấp Linh Thực (501)", ecTaskInfo{TaskID: 5, State: "available", Score: 28, CompleteType: 501}, false, true},
		{"35pt Nâng cấp Linh Thực (501)", ecTaskInfo{TaskID: 6, State: "available", Score: 35, CompleteType: 501}, false, true},
		{"20pt cây không ai trồng được (synced)", ecTaskInfo{TaskID: 7, State: "available", Score: 20, IsPlant: true, PlantID: 869999}, true, true},
		{"28pt cây không ai trồng được (synced)", ecTaskInfo{TaskID: 8, State: "available", Score: 28, IsPlant: true, PlantID: 869999}, true, true},
		{"35pt cây không ai trồng được (synced)", ecTaskInfo{TaskID: 9, State: "available", Score: 35, IsPlant: true, PlantID: 869999}, true, true},
		{"20pt cây có người trồng được (giữ cho clone roll)", ecTaskInfo{TaskID: 10, State: "available", Score: 20, IsPlant: true, PlantID: 861001}, true, false},
		{"35pt Chợ Tiên Tài (512 - giữ lại)", ecTaskInfo{TaskID: 11, State: "available", Score: 35, CompleteType: 512}, true, false},
		{"50pt (không thuộc phạm vi xóa ngay 20/28/35)", ecTaskInfo{TaskID: 12, State: "available", Score: 50, CompleteType: 506}, true, false},
	}
	for _, tc := range cases {
		if got := ecShouldDeleteDead20to35(tc.task, guildPlants, guildMake, tc.synced); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
