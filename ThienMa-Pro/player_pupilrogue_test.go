package tytd_go

import (
	"testing"
	"tytd_go/internal/proto"

	pb "google.golang.org/protobuf/proto"
)

func TestPupilRoguePickBestPupil(t *testing.T) {
	cfg := &PRActivityCfg{
		Skills: map[int32]PRSkillMeta{
			101: {ID: 101, Type: 4, Star: 3}, // Hỏa Chú
			102: {ID: 102, Type: 2, Star: 3}, // Lôi Chú
		},
	}
	list := []PRPupil{
		{PupilID: 1, Quality: 3, Skills: []int32{101}},
		{PupilID: 2, Quality: 5, Skills: []int32{102}},
		{PupilID: 3, Quality: 5, Skills: []int32{101}}, // same highest quality + matches preferred sect 4!
	}
	best, ok := prPickBestPupil(list, cfg, 4)
	if !ok || best.PupilID != 3 {
		t.Fatalf("want pupil 3 (highest quality + sect match), got %+v (ok=%v)", best, ok)
	}
}

func TestPupilRogueSkillScoring(t *testing.T) {
	cfg := &PRActivityCfg{
		Skills: map[int32]PRSkillMeta{
			10: {ID: 10, Type: 2, Star: 2}, // off-sect low star
			20: {ID: 20, Type: 4, Star: 3}, // preferred sect (Hỏa Chú) + owned upgrade
			30: {ID: 30, Type: 3, Star: 3}, // Bùa Định Thân (survival)
		},
	}
	owned := map[int32]int32{20: 1}
	idx := prPickBestSkillIndex([]int32{10, 20, 30}, cfg, owned, 4, false)
	if idx != 1 {
		t.Fatalf("want index 1 (owned preferred-sect upgrade), got %d", idx)
	}
	// Boss multi-pick (choose 2 out of 3): must pick 20 (index 1) and 30 (index 2) over off-sect low star 10 (index 0)
	picks := prPickBestBossSkillIndices([]int32{10, 20, 30}, 2, cfg, owned, 4)
	if len(picks) != 2 || picks[0] != 1 {
		t.Fatalf("boss picks mismatch: %+v", picks)
	}
}

func TestPupilRogueClassifyPacks(t *testing.T) {
	cfg := &PRActivityCfg{
		MallBuyCount: map[int32]int64{201: 0, 202: 1, 203: 0, 204: 0},
		MallCfgs: []*proto.ActivityMallConfig{
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(201), ShopType: pb.Int32(120), Price: pb.String("0"), Param: pb.String("0|0"), BuyLimit: pb.Int32(1)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(202), ShopType: pb.Int32(120), Price: pb.String("100000=100"), Param: pb.String("0|0"), BuyLimit: pb.Int32(3)}},
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(203), ShopType: pb.Int32(120), Price: pb.String("30"), Param: pb.String("0|0"), BuyLimit: pb.Int32(1)}}, // cash -> skip
			{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(204), ShopType: pb.Int32(99), Price: pb.String("0"), Param: pb.String("0|0"), BuyLimit: pb.Int32(1)}},  // wrong shop -> skip
		},
	}
	packs := prClassifyPacks(cfg)
	if len(packs) != 2 {
		t.Fatalf("want 2 packs (Free + Jade), got %d: %+v", len(packs), packs)
	}
	if !packs[0].IsFree || packs[0].Remaining != 1 || !packs[1].IsJade || packs[1].Remaining != 2 {
		t.Fatalf("pack details mismatch: %+v", packs)
	}
}

func TestPupilRogueWireDecode(t *testing.T) {
	var energyRaw []byte
	energyRaw = pwVarintField(energyRaw, 1, 25)
	var pupilRaw []byte
	pupilRaw = pwVarintField(pupilRaw, 2, 777)
	pupilRaw = pwVarintField(pupilRaw, 5, 5)
	var stageRaw []byte
	stageRaw = pwVarintField(stageRaw, 1, 4)
	stageRaw = pwVarintField(stageRaw, 2, 12)
	stageRaw = pwVarintField(stageRaw, 6, 8500)

	var peRaw []byte
	peRaw = pwVarintField(peRaw, 1, 4)
	peRaw = ubTestBytesField(peRaw, 3, energyRaw)
	peRaw = ubTestBytesField(peRaw, 5, pupilRaw)
	peRaw = ubTestBytesField(peRaw, 7, stageRaw)
	peRaw = pwVarintField(peRaw, 9, 1)

	d := prParsePlayerExploreMsg(peRaw)
	if d.CurStageID != 4 || d.Energy != 25 || d.LeftRefreshTimes != 1 {
		t.Fatalf("PlayerExploreMsg mismatch: %+v", d)
	}
	if len(d.PupilList) != 1 || d.PupilList[0].PupilID != 777 || d.PupilList[0].Quality != 5 {
		t.Fatalf("PupilList mismatch: %+v", d.PupilList)
	}
	if d.PlayingStage == nil || d.PlayingStage.StageID != 4 || d.PlayingStage.Day != 12 || d.PlayingStage.HP != 8500 {
		t.Fatalf("PlayingStage mismatch: %+v", d.PlayingStage)
	}
}
