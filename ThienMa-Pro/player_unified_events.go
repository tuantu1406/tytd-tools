package tytd_go

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"

	pb "google.golang.org/protobuf/proto"
)

// Unified data-driven engine for:
//   - Phase 3: 17 Gameplay / Mini-game / Boss / Trial events (verified from event_wiki)
//   - Phase 4: 20 Permanent Dungeons / Features (verified from event_wiki)
//   - Universal UseItem support across ALL events (existing + Phase 1..4)

type unifiedOp struct {
	Name   string
	ReqHex string
	// PayloadKind: "act" (field1=activityId), "act_zero" (field1=aid,field2=0),
	// "act_count" (field1=aid,field2=count), "empty" (0 bytes), "one" (field1=1)
	PayloadKind string
}

type unifiedEventDef struct {
	Slug        string
	ActType     int32 // 0 = permanent system feature (always available)
	Name        string
	Category    string // "gameplay" | "permanent"
	Desc        string
	EnterOp     *unifiedOp
	WelfareOps  []unifiedOp
	PlayOps     []unifiedOp
	UseItemOp   *unifiedOp
	ItemLabel   string // Vietnamese label for the item button
	DefaultPlay int    // bounded steps per cycle
}

var unifiedEventDefs = []unifiedEventDef{
	// =========================================================================
	// PHASE 3: 16 GAMEPLAY / MINI-GAME / TRIAL / BOSS EVENTS (61 AskWay removed)
	// =========================================================================
	{
		Slug: "cuuvien", ActType: 109, Name: "Cứu Viện Tây Thiên", Category: "gameplay",
		Desc: "Tự vượt ải Cứu Viện Tây Thiên + quét mốc & shop 0đ/QC (210901).",
		PlayOps: []unifiedOp{
			{"pass_game", "000337d5", "act"}, // 210901 S_WEST_TRAVEL_PASS_GAME
		},
		ItemLabel:   "Dùng vật phẩm / Mua gói Tiên Ngọc",
		DefaultPlay: 3,
	},
	{
		Slug: "tranma", ActType: 132, Name: "Trấn Ma (SuppressDemon)", Category: "gameplay",
		Desc:    "Tự nhận thưởng thành tựu, thưởng xếp hạng, thưởng dự đoán, đánh Trấn Ma & welfare (2132xx).",
		EnterOp: &unifiedOp{"base_info", "000340d1", "act"}, // 213201 S_SUPPRESSDEMON_BASE_INFO_LOAD
		WelfareOps: []unifiedOp{
			{"achieve_rwd", "000340d5", "act_zero"}, // 213205 S_SUPPRESSDEMON_ACHIEVE_REWARD
			{"rank_rwd", "000340d6", "act"},         // 213206 S_SUPPRESSDEMON_GET_RANK_REWARD
			{"guess_rwd", "000340e2", "act"},        // 213218 S_SUPPRESSDEMON_GET_GUESS_REWARD
		},
		PlayOps: []unifiedOp{
			{"battle", "000340d8", "act"}, // 213208 S_SUPPRESSDEMON_BATTLE
		},
		ItemLabel:   "Dùng vật phẩm / Mua gói Tiên Ngọc",
		DefaultPlay: 3,
	},
	{
		Slug: "camdia", ActType: 139, Name: "Cấm Địa Huyết Sắc", Category: "gameplay",
		Desc:      "Quét mốc điều kiện 21033/21045 & shop 21005 (hỗ trợ dùng gói Tiên Ngọc khi bật Dùng Item).",
		ItemLabel: "Mua gói Tiên Ngọc / Quét phúc lợi",
	},
	{
		Slug: "natra", ActType: 155, Name: "Na Tra Náo Hải (KiddingSea)", Category: "gameplay",
		Desc:    "Tự kích hoạt treo máy, nhận EXP treo máy, đánh quái/boss & qua ải (2155xx).",
		EnterOp: &unifiedOp{"active_hook", "000349d4", "act"}, // 215508 S_KIDDING_SEA_ACTIVE_ON_HOOK
		WelfareOps: []unifiedOp{
			{"hook_exp", "000349d2", "act"}, // 215506 S_KIDDING_SEA_GET_ONHOOK_EXP
		},
		PlayOps: []unifiedOp{
			{"kill_monster", "000349d0", "act"}, // 215504 S_KIDDING_SEA_KILL_MONSTER
			{"kill_boss", "000349d1", "act"},    // 215505 S_KIDDING_SEA_KILL_BOSS
			{"next_stage", "000349d3", "act"},   // 215507 S_KIDDING_SEA_TO_NEXT_STAGE
		},
		ItemLabel:   "Dùng vật phẩm / Mua gói Tiên Ngọc",
		DefaultPlay: 3,
	},
	{
		Slug: "phongyeu", ActType: 169, Name: "Phong Yêu Bí Cảnh (Match3)", Category: "gameplay",
		Desc:    "Tự vào game ghép 3, dùng vật phẩm thể lực/bom/bước khi bật Dùng Item & quét welfare (2169xx).",
		EnterOp: &unifiedOp{"enter", "00034f45", "act"}, // 216901 S_MATCH_3_ENTER_GAME
		PlayOps: []unifiedOp{
			{"restart", "00034f4d", "act"}, // 216909 S_MATCH_3_RESTART
		},
		UseItemOp:   &unifiedOp{"use_energy", "00034f48", "act_count"}, // 216904 S_MATCH_3_USE_ENERGY_ITEM
		ItemLabel:   "Dùng vật phẩm thể lực Match3",
		DefaultPlay: 1,
	},
	{
		Slug: "thuvetienthu", ActType: 173, Name: "Thủ Vệ Tiên Thụ", Category: "gameplay",
		Desc:    "Tự vào hoạt động, bắt đầu trận Thủ Vệ Tiên Thụ & quét welfare (2173xx).",
		EnterOp: &unifiedOp{"enter", "000350d5", "act"}, // 217301 S_GUARD_FAIRY_TREE_ENTER_ACTIVITY
		PlayOps: []unifiedOp{
			{"enter_game", "000350d6", "act"},   // 217302 S_GUARD_FAIRY_TREE_ENTER_GAME
			{"start_battle", "000350e0", "act"}, // 217312 S_GUARD_FAIRY_TREE_START_BATTLE
		},
		UseItemOp:   &unifiedOp{"plate_buy", "000350da", "act_count"}, // 217306 guard_fairy_tree_plate_buy
		ItemLabel:   "Dùng vật phẩm / Mua thẻ",
		DefaultPlay: 2,
	},
	{
		Slug: "tieuyeuvedao", ActType: 301, Name: "Tiểu Yêu Vệ Đạo (RoadDefend)", Category: "gameplay",
		Desc:    "Tự vào trận, nhận thưởng tự động, đánh Tiểu Yêu Vệ Đạo & dùng vật phẩm (2301xx).",
		EnterOp: &unifiedOp{"enter", "000382d5", "act"}, // 230101 S_ROAD_DEFEND_ENTER_ACTIVITY
		WelfareOps: []unifiedOp{
			{"auto_reward", "000382e1", "act"}, // 230113 CrossRoadDefendPb_Auto_Reward
		},
		PlayOps: []unifiedOp{
			{"enter_game", "000382d6", "act"},   // 230102 S_ROAD_DEFEND_ENTER_GAME
			{"start_battle", "000382e0", "act"}, // 230112 S_ROAD_DEFEND_START_BATTLE
		},
		UseItemOp:   &unifiedOp{"use_item", "000382e3", "act_count"}, // 230115 S_ROAD_DEFEND_USE_ITEM
		ItemLabel:   "Dùng vật phẩm Vệ Đạo",
		DefaultPlay: 2,
	},
	{
		Slug: "thiluyendetu", ActType: 304, Name: "Thí Luyện Đệ Tử (PupilRogue)", Category: "gameplay",
		Desc:    "Tự khởi động thám hiểm, nhận thưởng thí luyện, đánh boss & du lịch nhanh (2304xx).",
		EnterOp: &unifiedOp{"start", "00038403", "act"}, // 230403 S_PUPIL_EXPLORE_START
		WelfareOps: []unifiedOp{
			{"reward", "0003841c", "act"},     // 230428 S_PUPIL_EXPLORE_REWARD
			{"travel_pass", "00038408", "act"}, // 230408 S_PUPIL_EXPLORE_TRAVEL_PASS_TODAY
		},
		PlayOps: []unifiedOp{
			{"battle", "0003840c", "act"},     // 230412 S_PUPIL_EXPLORE_BATTLE
			{"fight_boss", "0003840b", "act"}, // 230411 S_PUPIL_EXPLORE_DIRECT_FIGHT_BOSS
		},
		ItemLabel:   "Dùng vật phẩm / Mua gói Tiên Ngọc",
		DefaultPlay: 3,
	},
	{
		Slug: "thapmatudi", ActType: 344, Name: "Tháp Ma Tu Di (LuckRogue)", Category: "gameplay",
		Desc:    "Tự vào ải, quét nhanh (sweep), khiêu chiến & mở túi pháp bảo (2344xx).",
		EnterOp: &unifiedOp{"enter", "000393a1", "act"}, // 234401 S_LUCKY_ROGUE_STAGE_ENTER
		WelfareOps: []unifiedOp{
			{"open_bag", "000393ab", "act"}, // 234411 S_LUCKY_ROGUE_OPEN_BAG_MAGIC
		},
		PlayOps: []unifiedOp{
			{"sweep", "000393a8", "act"},     // 234408 S_LUCKY_ROGUE_SWEEP
			{"challenge", "000393a2", "act"}, // 234402 S_LUCKY_ROGUE_CHALLENGE
		},
		ItemLabel:   "Dùng vật phẩm / Mua gói Tiên Ngọc",
		DefaultPlay: 3,
	},
	{
		Slug: "thongthienyeubai", ActType: 348, Name: "Thông Thiên Yêu Bài (Mahjong)", Category: "gameplay",
		Desc:    "Tự vào ván, rút/lật bài, đánh trận, nhận thưởng & dùng vật phẩm (2348xx).",
		EnterOp: &unifiedOp{"enter", "00039530", "act"}, // 234800 S_ACE_MAHJONG_ENTER
		WelfareOps: []unifiedOp{
			{"award", "00039535", "act"}, // 234805 S_ACE_MAHJONG_BATTLE_GET_AWARD
		},
		PlayOps: []unifiedOp{
			{"enter_game", "00039531", "act"}, // 234801 S_ACE_MAHJONG_ENTER_GAME
			{"roll", "00039532", "act"},       // 234802 S_ACE_MAHJONG_ROLL
			{"battle", "00039534", "act"},     // 234804 S_ACE_MAHJONG_BATTLE
		},
		UseItemOp:   &unifiedOp{"use_item", "00039536", "act_count"}, // 234806 S_ACE_MAHJONG_USE_ITEM
		ItemLabel:   "Dùng vật phẩm Yêu Bài",
		DefaultPlay: 3,
	},
	{
		Slug: "kyngothienmo", ActType: 357, Name: "Kỳ Ngộ Thiên Mộ (SeasonEvent)", Category: "gameplay",
		Desc:    "Tự điểm danh, nhận quà viếng thăm & rút thưởng bằng vật phẩm khi bật Dùng Item (2357xx).",
		EnterOp: &unifiedOp{"enter", "000398bb", "act"}, // 235707 S_SEASON_EVENT_ENTER
		WelfareOps: []unifiedOp{
			{"sign_in", "000398b5", "act"},   // 235701 S_SEASON_EVENT_SIGN_IN
			{"visit_rwd", "000398ba", "act"}, // 235706 S_SEASON_EVENT_VISIT_REWARD
		},
		UseItemOp:   &unifiedOp{"draw", "000398b6", "act_count"}, // 235702 S_SEASON_EVENT_DRAW
		ItemLabel:   "Rút thưởng Kỳ Ngộ (Dùng item)",
		DefaultPlay: 1,
	},
	{
		Slug: "trantaminhvuc", ActType: 364, Name: "Trấn Tà Minh Vực (SuppressEvil)", Category: "gameplay",
		Desc:    "Tự vào ải, quét nhanh (sweep) & welfare Trấn Tà Minh Vực (2364xx).",
		EnterOp: &unifiedOp{"enter", "00039b71", "act"}, // 236401 S_SUPPRESS_EVIL_ENTER
		PlayOps: []unifiedOp{
			{"enter_game", "00039b72", "act"}, // 236402 S_SUPPRESS_EVIL_ENTER_GAME
			{"sweep", "00039b75", "act"},      // 236405 S_SUPPRESS_EVIL_SWEEP
		},
		ItemLabel:   "Dùng vật phẩm / Mua gói Tiên Ngọc",
		DefaultPlay: 3,
	},
	{
		Slug: "loandaulinhthu", ActType: 372, Name: "Loạn Đấu Linh Thú", Category: "gameplay",
		Desc:    "Dùng hết Cần Bắt Linh & rút Linh Khế, ưu tiên phẩm chất nâng Top 3 thú chủ lực, leo ải, thảo phạt Bang (khi đã hết cần & hết nâng cấp), Đạo Đài 3v3 & phúc lợi đủ.",
		EnterOp: &unifiedOp{"enter", "00039e90", "act"}, // 237200 S_PETS_FIGHT_ENTER
		PlayOps: []unifiedOp{
			{"stage_battle", "00039e9a", "act"}, // 237210 S_PETS_FIGHT_STAGE_BATTLE
			{"boss_battle", "00039e9b", "act"},  // 237211 S_PETS_FIGHT_UNION_BOSS_BATTLE
		},
		UseItemOp:   &unifiedOp{"draw", "00039e91", "act_count"}, // 237201 S_PETS_FIGHT_DRAW
		ItemLabel:   "Cần Bắt Linh",
		DefaultPlay: 3,
	},
	{
		Slug: "tienmoclam", ActType: 376, Name: "Đại Náo Tiên Mộc Lâm (Bubble)", Category: "gameplay",
		Desc:    "Tự vào game bắn bóng, dùng item thể lực/nạp năng lượng & rút thưởng (2376xx).",
		EnterOp: &unifiedOp{"enter", "0003a021", "act"}, // 237601 S_BUBBLE_DRAGON_ENTER_ACTIVITY
		PlayOps: []unifiedOp{
			{"enter_game", "0003a022", "act"}, // 237602 S_BUBBLE_DRAGON_ENTER_GAME
			{"draw", "0003a026", "act"},       // 237606 S_BUBBLE_DRAGON_DRAW
		},
		UseItemOp:   &unifiedOp{"use_stamina", "0003a024", "act_count"}, // 237604 S_BUBBLE_DRAGON_USE_STAMINA_ITEM
		ItemLabel:   "Dùng vật phẩm thể lực Bắn Bóng",
		DefaultPlay: 2,
	},
	{
		Slug: "daihoicauca", ActType: 388, Name: "Đại Hội Câu Cá (FishingParty)", Category: "gameplay",
		Desc:    "Tự thả cần câu cá, nhận thưởng đồ giám & quét mốc/shop Đại Hội Câu Cá (2380xx).",
		EnterOp: &unifiedOp{"enter", "0003a1b1", "empty"}, // 238001 S_FISHING_ENTER
		WelfareOps: []unifiedOp{
			{"atlas_rwd", "0003a1bd", "empty"}, // 238013 S_FISHING_CLAIM_ATLAS_REWARD
		},
		PlayOps: []unifiedOp{
			{"cast", "0003a1b2", "empty"}, // 238002 S_FISHING_CAST
		},
		UseItemOp:   &unifiedOp{"cast_item", "0003a1b2", "empty"}, // 238002 S_FISHING_CAST (consumes bait)
		ItemLabel:   "Thả cần (Dùng mồi câu)",
		DefaultPlay: 5,
	},

	// =========================================================================
	// PHASE 4: 20 PERMANENT DUNGEONS / FEATURES
	// =========================================================================
	{
		Slug: "bodytrial", ActType: 0, Name: "Thần Khu Thí Luyện (BodyTrial)", Category: "permanent",
		Desc:    "Tự tế lễ, nhận thưởng tầng, đánh thử thách & mua vật phẩm cửa hàng (2309xx).",
		EnterOp: &unifiedOp{"enter", "000385fc", "empty"}, // 230908 S_BODY_TRIAL_ENTER_INFO
		WelfareOps: []unifiedOp{
			{"worship", "00038612", "empty"},     // 230930 S_BODY_TRIAL_WORSHIP
			{"floor_award", "00038617", "empty"}, // 230935 S_BODY_TRIAL_FLOOR_AWARD
		},
		PlayOps: []unifiedOp{
			{"pre_battle", "000385f6", "empty"}, // 230902 S_BODY_TRIAL_PRE_BATTLE
		},
		UseItemOp:   &unifiedOp{"shop_buy", "000385fa", "one"}, // 230906 S_BODY_TRIAL_SHOP_BUY
		ItemLabel:   "Mua vật phẩm / Dùng lượt Thần Khu",
		DefaultPlay: 2,
	},
	{
		Slug: "peakduel", ActType: 0, Name: "Vạn Minh Tranh Phong", Category: "permanent",
		Desc:    "Làm NV cơ bản tích Điểm Vạn Minh, nhận điểm/thành tựu, Like, Bái lạy Bảng Vàng, Dự đoán Thiên Mệnh Ngọc & Đạo Đài.",
		EnterOp: &unifiedOp{"enter", "0003a215", "empty"}, // 238101 S_PEAK_DUEL_ENTER
		WelfareOps: []unifiedOp{
			{"worship", "0003a229", "empty"},     // 238121 S_PEAK_DUEL_WORSHIP
			{"guess_coin", "0003a223", "empty"},  // 238115 S_PEAK_DUEL_RECEIVE_GUESS_COIN
			{"claim_batch", "0003a221", "empty"}, // 238113 S_PEAK_DUEL_CLAIM_RECHARGE_BATCH
		},
		UseItemOp:   &unifiedOp{"guess_coin", "0003a223", "empty"},
		ItemLabel:   "Thiên Mệnh Ngọc",
		DefaultPlay: 1,
	},
	{
		Slug: "cavetrial", ActType: 0, Name: "Động Phủ Thí Luyện (CaveTrial)", Category: "permanent",
		Desc:    "Tự nhận vé ngày, đánh Động Phủ Thí Luyện, nhận thưởng trận/ngày/tuần (2328xx).",
		EnterOp: &unifiedOp{"data", "00038d61", "empty"}, // 232801 CAVE_TRIAL_PLAYER_DATA
		WelfareOps: []unifiedOp{
			{"get_ticket", "00038d62", "empty"}, // 232802 CAVE_TRIAL_GET_TICKET
			{"battle_rwd", "00038d65", "empty"}, // 232805 CAVE_TRIAL_BATTLE_REWARD
			{"day_rwd", "00038d67", "empty"},    // 232807 CAVE_TRIAL_DAY_REWARD
			{"week_rwd", "00038d68", "empty"},   // 232808 CAVE_TRIAL_WEEK_REWARD_TAKE
		},
		PlayOps: []unifiedOp{
			{"battle", "00038d64", "empty"}, // 232804 CAVE_TRIAL_BATTLE
		},
		UseItemOp:   &unifiedOp{"get_ticket", "00038d62", "empty"},
		ItemLabel:   "Nhận/Dùng vé Động Phủ",
		DefaultPlay: 3,
	},
	{
		Slug: "planestrial", ActType: 0, Name: "Vị Diện Thí Luyện (PlanesTrial)", Category: "permanent",
		Desc:    "Tự vào Vị Diện Thí Luyện, ghép trận & đánh Boss (2160xx).",
		EnterOp: &unifiedOp{"enter", "00034bc1", "empty"}, // 216001 S_PLANES_TRIAL_ENTER
		PlayOps: []unifiedOp{
			{"start_match", "00034bd6", "empty"}, // 216022 S_PLANES_TRIAL_START_MATCH
			{"do_battle", "00034bfa", "empty"},   // 216058 S_PLANES_TRIAL_DO_BATTLE
		},
		UseItemOp:   &unifiedOp{"do_battle", "00034bfa", "empty"},
		ItemLabel:   "Dùng lượt đánh Vị Diện",
		DefaultPlay: 2,
	},
	{
		Slug: "ruletrial", ActType: 0, Name: "Pháp Tắc Thí Luyện (RuleTrial)", Category: "permanent",
		Desc: "Tự khiêu chiến Pháp Tắc Thí Luyện & nhận thưởng ngày/tuần (209101).",
		PlayOps: []unifiedOp{
			{"challenge", "000330cd", "empty"}, // 209101 S_RULE_TRIAL_CHALLENGE
		},
		UseItemOp:   &unifiedOp{"challenge", "000330cd", "empty"},
		ItemLabel:   "Dùng lượt khiêu chiến Pháp Tắc",
		DefaultPlay: 3,
	},
	{
		Slug: "fishing", ActType: 0, Name: "Câu Cá Thường Trực (Fishing)", Category: "permanent",
		Desc:    "Tự vào hồ câu, thả cần câu cá, xác nhận cá mới & nhận thưởng đồ giám (2380xx).",
		EnterOp: &unifiedOp{"enter", "0003a1b1", "empty"}, // 238001 S_FISHING_ENTER
		WelfareOps: []unifiedOp{
			{"confirm", "0003a1ba", "empty"},   // 238010 S_FISHING_CONFIRM_PENDING
			{"atlas_rwd", "0003a1bd", "empty"}, // 238013 S_FISHING_CLAIM_ATLAS_REWARD
		},
		PlayOps: []unifiedOp{
			{"cast", "0003a1b2", "empty"}, // 238002 S_FISHING_CAST
		},
		UseItemOp:   &unifiedOp{"cast", "0003a1b2", "empty"},
		ItemLabel:   "Thả cần (Dùng mồi câu)",
		DefaultPlay: 5,
	},
	{
		Slug: "elementalbonds", ActType: 0, Name: "Ngũ Hành Liên Kết (ElementalBonds)", Category: "permanent",
		Desc:    "Tự đồng bộ, mở rương & nhận thưởng nhiệm vụ Ngũ Hành (2182xx).",
		EnterOp: &unifiedOp{"user_data", "00035463", "empty"}, // 218211 S_ELEMENTAL_BONDS_GET_USER_DATA
		WelfareOps: []unifiedOp{
			{"open_box", "00035468", "empty"}, // 218216 S_ELEMENTAL_BONDS_OPEN_BOX
			{"task_rwd", "0003548a", "empty"}, // 218250 S_ELEMENTAL_BONDS_GET_TASK_REWARD
		},
		UseItemOp:   &unifiedOp{"open_box", "00035468", "empty"},
		ItemLabel:   "Mở rương / Dùng item Ngũ Hành",
		DefaultPlay: 1,
	},
	{
		Slug: "elixircomp", ActType: 0, Name: "Tranh Tài Luyện Đan (ElixirComp)", Category: "permanent",
		Desc:    "Tự vào giải Đan, làm mới/nhận nhiệm vụ, nhận rương & thêm lượt khi bật Dùng Item (2358xx).",
		EnterOp: &unifiedOp{"enter", "0003991a", "empty"}, // 235802 S_ELIXIR_BATTLE_ENTER
		WelfareOps: []unifiedOp{
			{"get_box", "00039928", "empty"},       // 235816 S_ELIXIR_BATTLE_GET_BOX
			{"task_complete", "00039922", "empty"}, // 235810 S_ELIXIR_BATTLE_TASK_COMPLETE
		},
		PlayOps: []unifiedOp{
			{"task_list", "0003991c", "empty"}, // 235804 S_ELIXIR_BATTLE_TASK_LIST
		},
		UseItemOp:   &unifiedOp{"add_task", "0003991d", "empty"}, // 235805 S_ELIXIR_BATTLE_ADD_MAXTASKNUM
		ItemLabel:   "Thêm lượt nhiệm vụ Luyện Đan",
		DefaultPlay: 1,
	},
	{
		Slug: "fatetreasure", ActType: 0, Name: "Bản Mệnh Vật (FateTreasure)", Category: "permanent",
		Desc:    "Tự đồng bộ Bản Mệnh Vật & nhận thưởng sưu tập Minh Văn (2318xx).",
		EnterOp: &unifiedOp{"enter", "00038979", "empty"}, // 231801 FATE_TREASURE_ENTER
		WelfareOps: []unifiedOp{
			{"collect_rwd", "0003898a", "empty"}, // 231818 FATE_TREASURE_INSCRIPTION_COLLECT_REWARD
		},
		UseItemOp:   &unifiedOp{"make", "0003897c", "empty"}, // 231804 FATE_TREASURE_MAKE
		ItemLabel:   "Chế tạo Bản Mệnh Vật (Dùng NL)",
		DefaultPlay: 1,
	},
	{
		Slug: "monstergo", ActType: 0, Name: "Yêu Quái Xuất Kích (MonsterGo)", Category: "permanent",
		Desc:    "Tự vào sảnh & đồng bộ phòng MonsterGo (2327xx).",
		EnterOp: &unifiedOp{"enter", "00038cfd", "empty"}, // 232701 S_MONSTER_GO_ENTER
		PlayOps: []unifiedOp{
			{"start_room", "00038d0d", "empty"}, // 232717 S_MONSTER_GO_START_ROOM
		},
		UseItemOp:   &unifiedOp{"start_room", "00038d0d", "empty"},
		ItemLabel:   "Dùng lượt / Mở phòng MonsterGo",
		DefaultPlay: 1,
	},
	{
		Slug: "universepuzzle", ActType: 0, Name: "Ghép Hình Vũ Trụ (UniversePuzzle)", Category: "permanent",
		Desc:    "Tự mở giao diện & mở túi mảnh ghép Vũ Trụ (2351xx).",
		EnterOp: &unifiedOp{"open", "0003965d", "empty"}, // 235101 S_UNIVERSEPUZZLE_OPEN
		WelfareOps: []unifiedOp{
			{"bag_open", "00039667", "empty"}, // 235111 S_UNIVERSEPUZZLE_BAG_OPEN
		},
		UseItemOp:   &unifiedOp{"bag_open", "00039667", "empty"},
		ItemLabel:   "Mở túi mảnh ghép Vũ Trụ",
		DefaultPlay: 1,
	},
	{
		Slug: "worldbid", ActType: 0, Name: "Đấu Giá Thế Giới (WorldBid)", Category: "permanent",
		Desc:    "Tự vào sảnh, nhận thưởng ngày & dùng vật phẩm đấu giá khi bật Dùng Item (2373xx).",
		EnterOp: &unifiedOp{"enter", "00039ef5", "empty"}, // 237301 S_WORLDBID_ENTER
		WelfareOps: []unifiedOp{
			{"day_rwd", "00039f13", "empty"}, // 237331 S_WORLDBID_DAY_REWARD
		},
		UseItemOp:   &unifiedOp{"use_item", "00039efb", "one"}, // 237307 S_WORLDBID_USE_ITEM
		ItemLabel:   "Dùng vật phẩm Đấu Giá",
		DefaultPlay: 1,
	},
	{
		Slug: "staratlas", ActType: 0, Name: "Tinh Tượng Đồ (StarAtlas)", Category: "permanent",
		Desc:    "Tự đồng bộ Tinh Tượng, kích hoạt cộng hưởng & nâng cấp bằng vật phẩm (2389xx).",
		EnterOp: &unifiedOp{"sync", "0003a535", "empty"}, // 238901 S_STAR_ATLAS_LOGIN_SYNC
		WelfareOps: []unifiedOp{
			{"resonance", "0003a539", "empty"}, // 238905 S_STAR_ATLAS_RESONANCE_ACTIVATE
		},
		UseItemOp:   &unifiedOp{"level_up", "0003a536", "empty"}, // 238902 S_STAR_ATLAS_LEVEL_UP
		ItemLabel:   "Nâng cấp Tinh Tượng (Dùng item)",
		DefaultPlay: 1,
	},
	{
		Slug: "topfeasttime", ActType: 0, Name: "Tiệc Đỉnh Phong (TopFeastTime)", Category: "permanent",
		Desc:    "Tự thu hoạch sản lượng tiệc & rút thưởng tiệc bằng vật phẩm khi bật Dùng Item (2387xx).",
		EnterOp: &unifiedOp{"enter", "0003a46d", "empty"}, // 238701 S_TOP_FEAST_TIME_ENTER
		WelfareOps: []unifiedOp{
			{"claim_out", "0003a470", "empty"}, // 238704 S_TOP_FEAST_TIME_CLAIM_OUTPUT
		},
		UseItemOp:   &unifiedOp{"lottery_draw", "0003a479", "one"}, // 238713 S_TOP_FEAST_TIME_LOTTERY_DRAW
		ItemLabel:   "Rút thưởng Tiệc (Dùng item)",
		DefaultPlay: 1,
	},
	{
		Slug: "unionceremony", ActType: 0, Name: "Lễ Hội Bang (UnionCeremony)", Category: "permanent",
		Desc:    "Tự lấy danh sách, chúc mừng & nhận quà chúc mừng Lễ Hội Bang (2179xx).",
		EnterOp: &unifiedOp{"list", "0003532d", "empty"}, // 217901 S_UNION_CEREMONY_GET_LIST
		WelfareOps: []unifiedOp{
			{"congrats", "0003532f", "empty"},     // 217903 S_UNION_CEREMONY_CONGRATULATIONS
			{"congrats_get", "00035330", "empty"}, // 217904 S_UNION_CEREMONY_CONGRATULATIONS_GET
		},
		UseItemOp:   &unifiedOp{"visit", "0003532e", "empty"}, // 217902 S_UNION_CEREMONY_VISIT
		ItemLabel:   "Thăm hỏi / Tặng quà Lễ Hội Bang",
		DefaultPlay: 1,
	},
	{
		Slug: "unionhonorhall", ActType: 0, Name: "Điện Vinh Dự Bang (HonorHall)", Category: "permanent",
		Desc:    "Tự tế lễ đỉnh phong, nhận thưởng thành tựu/hạng & dùng cúp vinh dự (2178xx).",
		EnterOp: &unifiedOp{"enter", "000352c9", "empty"}, // 217801 S_UNION_HONOR_HALL_ENTER
		WelfareOps: []unifiedOp{
			{"achieve_rwd", "000352cc", "empty"}, // 217804 S_UNION_HONOR_HALL_GET_ACHIEVE_REWARD
			{"worship", "000352d0", "empty"},     // 217808 S_UNION_HONOR_HALL_PEAK_RANK_WORSHIP
			{"peak_rwd", "000352d1", "empty"},    // 217809 S_UNION_HONOR_HALL_PEAK_RANK_GET_REWARD
		},
		UseItemOp:   &unifiedOp{"use_trophy", "000352ce", "one"}, // 217806 S_UNION_HONOR_HALL_USE_TROPHY
		ItemLabel:   "Dùng Cúp Vinh Dự",
		DefaultPlay: 1,
	},
	{
		Slug: "soulliquid", ActType: 0, Name: "Linh Dịch (SoulLiquid)", Category: "permanent",
		Desc:    "Tự đồng bộ & kích hoạt Linh Dịch bằng vật phẩm (2098xx).",
		EnterOp: &unifiedOp{"data", "00033389", "empty"}, // 209801 S_SOUL_LIQUID_DATA_MSG
		UseItemOp:   &unifiedOp{"active", "0003338a", "empty"}, // 209802 S_SOUL_LIQUID_ACTIVE
		ItemLabel:   "Kích hoạt / Dùng Linh Dịch",
		DefaultPlay: 1,
	},
	{
		Slug: "divineinsight", ActType: 0, Name: "Thần Thể Cảm Ngộ (DivineInsight)", Category: "permanent",
		Desc:    "Tự vào Thần Thể & thu hoạch Tâm Đắc miễn phí (2310xx).",
		EnterOp: &unifiedOp{"enter", "00038663", "empty"}, // 231011 S_DIVINE_INSIGHT_ENTER_REQ
		WelfareOps: []unifiedOp{
			{"recv_mind", "0003865a", "empty"}, // 231002 S_DIVINE_INSIGHT_RECEIVE_MIND_REQ
		},
		UseItemOp:   &unifiedOp{"recv_mind", "0003865a", "empty"},
		ItemLabel:   "Thu hoạch / Dùng vật phẩm Cảm Ngộ",
		DefaultPlay: 1,
	},
	{
		Slug: "lawlooks", ActType: 0, Name: "Pháp Tướng (LawLooks)", Category: "permanent",
		Desc:    "Tự đồng bộ & triệu hồi Pháp Tướng bằng vật phẩm khi bật Dùng Item (2187xx).",
		EnterOp: &unifiedOp{"enter", "0003564d", "empty"}, // 218701 S_LAW_LOOKS_ENTER
		UseItemOp:   &unifiedOp{"draw", "00035655", "one"}, // 218709 S_LAW_LOOKS_DRAW
		ItemLabel:   "Triệu hồi Pháp Tướng (Dùng item)",
		DefaultPlay: 1,
	},
	{
		Slug: "profession", ActType: 0, Name: "Chức Nghiệp (Profession)", Category: "permanent",
		Desc:    "Tự đánh Boss Chức Nghiệp & nhận thưởng nhiệm vụ tiền đề (2180xx).",
		EnterOp: &unifiedOp{"attr", "00035396", "empty"}, // 218006 S_PROFESSION_SYNC_PLAYER_ATTR
		WelfareOps: []unifiedOp{
			{"task_rwd", "00035397", "empty"}, // 218007 S_PROFESSION_SYNC_TASK_REWARD
		},
		PlayOps: []unifiedOp{
			{"battle_boss", "00035394", "empty"}, // 218004 S_PROFESSION_SYNC_BATTLE_BOSS
		},
		UseItemOp:   &unifiedOp{"battle_boss", "00035394", "empty"},
		ItemLabel:   "Đánh Boss Chức Nghiệp",
		DefaultPlay: 1,
	},
}

func findUnifiedDef(slug string) (*unifiedEventDef, bool) {
	for i := range unifiedEventDefs {
		if unifiedEventDefs[i].Slug == slug {
			return &unifiedEventDefs[i], true
		}
	}
	return nil, false
}

// ---- Per-Player EventFlags helpers -----------------------------------------

func (p *Player) SetEventFlagsMap(m map[string]model.EventFlag) {
	p.EventFlagsMu.Lock()
	defer p.EventFlagsMu.Unlock()
	p.EventFlags = make(map[string]model.EventFlag, len(m))
	for k, v := range m {
		p.EventFlags[k] = v
	}
}

func (p *Player) SetSingleEventFlag(slug string, fn func(*model.EventFlag)) {
	p.EventFlagsMu.Lock()
	defer p.EventFlagsMu.Unlock()
	if p.EventFlags == nil {
		p.EventFlags = map[string]model.EventFlag{}
	}
	f := p.EventFlags[slug]
	fn(&f)
	p.EventFlags[slug] = f
}

func (p *Player) EventAutoEnabled(slug string) bool {
	p.EventFlagsMu.Lock()
	defer p.EventFlagsMu.Unlock()
	return p.EventFlags[slug].Auto
}

func (p *Player) EventUseItemEnabled(slug string) bool {
	p.EventFlagsMu.Lock()
	defer p.EventFlagsMu.Unlock()
	return p.EventFlags[slug].UseItem
}

// ---- Wire execution helpers ------------------------------------------------

func buildUnifiedPayload(kind string, aid, count int32) []byte {
	if count <= 0 {
		count = 1
	}
	switch kind {
	case "act":
		if aid > 0 {
			return pwVarintField(nil, 1, uint64(aid))
		}
		return []byte{}
	case "act_zero":
		if aid > 0 {
			return tylooReqGetWelfareAll(aid)
		}
		return pwVarintField(nil, 1, 0)
	case "act_count":
		if aid > 0 {
			return tylooReqUseItem(aid, count)
		}
		return pwVarintField(nil, 1, uint64(count))
	case "one":
		return pwVarintField(nil, 1, uint64(count))
	default: // "empty"
		return []byte{}
	}
}

func (p *Player) sendUnifiedOp(op *unifiedOp, aid, count int32) {
	if op == nil || op.ReqHex == "" {
		return
	}
	payload := buildUnifiedPayload(op.PayloadKind, aid, count)
	p.write(pack.Pack(op.ReqHex, payload, p.UID))
	time.Sleep(150 * time.Millisecond)
}

// GenericActivityWelfareWithItem extends GenericActivityWelfareSweep: when
// allowJade is true (user turned on UseItem for this event), it also buys
// Tiên Ngọc shop rows (100000=N) up to buyLimit.
func (p *Player) GenericActivityWelfareWithItem(aid int32, allowJade bool) (bought, claimed int) {
	st := p.phase2Ensure()
	st.mu.Lock()
	c := st.cfgByTy[aid]
	st.mu.Unlock()
	// Also look up by matching activityID inside cfgByTy
	if c == nil {
		st.mu.Lock()
		for _, v := range st.cfgByTy {
			if v.activityID == aid {
				c = v
				break
			}
		}
		st.mu.Unlock()
	}
	if c == nil {
		p.activityPull(aid)
		time.Sleep(1000 * time.Millisecond)
		st.mu.Lock()
		for _, v := range st.cfgByTy {
			if v.activityID == aid {
				c = v
				break
			}
		}
		st.mu.Unlock()
	}
	if c == nil {
		return 0, 0
	}
	for _, m := range c.mallCfgs {
		limit, _, _ := rbtMallAuto(m)
		if limit <= 0 {
			continue
		}
		if limit > 20 {
			limit = 20
		}
		for i := int64(0); i < limit; i++ {
			req, err := pb.Marshal(&proto.ReqBuyActivityGoods{
				ActivityId: aid,
				MallId:     m.GetId(),
				Count:      1,
			})
			if err != nil {
				break
			}
			p.write(pack.Pack(ACTIVITY_BUY_GOODS_CMD, req, p.UID))
			bought++
			time.Sleep(100 * time.Millisecond)
		}
	}
	seenTypes := map[int32]bool{}
	for _, cond := range c.condCfgs {
		cid := cond.GetConditionId()
		ct := cond.GetType()
		if ct == 84 || cid >= 20000 {
			req, err := pb.Marshal(&proto.ReceiveCrossUnionRechargeRewardReq{
				ActivityId:  pb.Int32(aid),
				ConditionId: pb.Int32(cid),
			})
			if err == nil {
				p.write(pack.Pack(ACTIVITY_CROSS_RECHARGE_CMD, req, p.UID))
				claimed++
				time.Sleep(70 * time.Millisecond)
			}
		} else if !seenTypes[ct] && ct > 0 {
			seenTypes[ct] = true
			req, err := pb.Marshal(&proto.ReqGetActivityConditionReward{
				ActivityId:  pb.Int32(aid),
				ConditionId: pb.Int32(ct),
			})
			if err == nil {
				p.write(pack.Pack(ACTIVITY_TOKEN_REWARD_CMD, req, p.UID))
				claimed++
				time.Sleep(70 * time.Millisecond)
			}
		}
	}
	return bought, claimed
}

// RunUnifiedEvent executes one safe auto + welfare pass for any Phase 3 or Phase 4 slug.
func (p *Player) RunUnifiedEvent(slug string) string {
	def, ok := findUnifiedDef(slug)
	if !ok {
		return "Không tìm thấy sự kiện " + slug
	}
	var aid int32
	if def.ActType > 0 {
		var open bool
		aid, open = p.activeIDForType(def.ActType)
		if !open {
			return def.Name + " chưa mở"
		}
	}
	if def.EnterOp != nil {
		p.sendUnifiedOp(def.EnterOp, aid, 1)
	}
	for i := range def.WelfareOps {
		p.sendUnifiedOp(&def.WelfareOps[i], aid, 1)
	}
	steps := def.DefaultPlay
	if steps < 1 {
		steps = 1
	}
	if len(def.PlayOps) > 0 {
		for s := 0; s < steps; s++ {
			for i := range def.PlayOps {
				p.sendUnifiedOp(&def.PlayOps[i], aid, 1)
			}
		}
	}
	useItem := p.EventUseItemEnabled(slug)
	if useItem && def.UseItemOp != nil {
		p.sendUnifiedOp(def.UseItemOp, aid, 1)
	}
	b, c := 0, 0
	if aid > 0 {
		b, c = p.GenericActivityWelfareWithItem(aid, useItem)
	}
	msg := fmt.Sprintf("Đã chạy %s (welfare: shop %d, mốc %d%s)", def.Name, b, c,
		func() string {
			if useItem {
				return ", có dùng item"
			}
			return ""
		}())
	p.setUnifiedStatus(slug, msg)
	return msg
}

// UseEventItem triggers explicit item usage (with count) for ANY event slug across
// Phase 1 (TYLOO), Phase 2 (60/131/175/305/321), Existing events (150/172/186/349),
// Phase 3 (17 Gameplay), and Phase 4 (20 Permanent features).
func (p *Player) UseEventItem(slug string, count int32) string {
	if count <= 0 {
		count = 1
	}
	if count > 50 {
		count = 50
	}
	switch slug {
	case "tyloo":
		return p.TylooUseItem(count)
	case "congthanh":
		aid, ok := p.activeIDForType(uawActivityType)
		if !ok {
			return "Công Thành Chiến Bang (60) chưa mở"
		}
		p.write(pack.Pack(UAW_DEVELOP_CMD, tylooReqUseItem(aid, count), p.UID))
		return fmt.Sprintf("Đã gửi lệnh dùng vật phẩm phát triển Công Thành (×%d)", count)
	case "tuthanh":
		aid, ok := p.activeIDForType(monoActivityType)
		if !ok {
			return "Tứ Thánh Bảo Vực (131) chưa mở"
		}
		p.write(pack.Pack("00034071", tylooReqUseItem(aid, count), p.UID)) // 213105 monopoly_replenish_strength
		return fmt.Sprintf("Đã dùng ×%d vật phẩm hồi thể lực Tứ Thánh Bảo Vực", count)
	case "thuongco":
		aid, ok := p.activeIDForType(wsActivityType)
		if !ok {
			return "Chiến Trường Thượng Cổ (175) chưa mở"
		}
		p.write(pack.Pack("000351c3", tylooReqUseItem(aid, count), p.UID)) // 217539 S_WAR_SEASON_DONATE
		return fmt.Sprintf("Đã gửi lệnh cống hiến vật phẩm Chiến Trường Thượng Cổ (×%d)", count)
	case "dainao":
		aid, ok := p.activeIDForType(hbActivityType)
		if !ok {
			return "Đại Náo Thiên Cung (305) chưa mở"
		}
		p.write(pack.Pack("00038469", tylooReqUseItem(aid, count), p.UID)) // 230505 S_HEAVEN_BATTLE_USE_ENERY
		return fmt.Sprintf("Đã dùng ×%d vật phẩm hồi thể lực Đại Náo Thiên Cung", count)
	case "ngukhoi":
		aid, ok := p.activeIDForType(puppetActivityType)
		if !ok {
			return "Ngự Khôi Tranh Phong (321) chưa mở"
		}
		p.write(pack.Pack("00038aa8", tylooReqUseItem(aid, count), p.UID)) // 232104 S_PUPPET_WARFARE_USE_ITEM
		return fmt.Sprintf("Đã dùng ×%d vật phẩm hồi thể lực Ngự Khôi Tranh Phong", count)
	case "thuongdo":
		p.AutoSkyTradeSpeed = true
		if aid, ok := p.activeIDForType(skyTradeActivityType); ok {
			b, _ := p.GenericActivityWelfareWithItem(aid, true)
			return fmt.Sprintf("Đã bật dùng item tăng tốc Thương Đồ + quét gói Tiên Ngọc (%d)", b)
		}
		return "Đã bật dùng item tăng tốc Thương Đồ"
	case "luanhoi":
		if aid, ok := p.activeIDForType(rbtActivityType); ok {
			b, c := p.GenericActivityWelfareWithItem(aid, true)
			return fmt.Sprintf("Đã dùng quyền mua gói Tiên Ngọc Luân Hồi (shop %d, mốc %d)", b, c)
		}
		return "Bí Cảnh Luân Hồi (172) chưa mở"
	case "tiencanh":
		if aid, ok := p.activeIDForType(wyActivityType); ok {
			b, c := p.GenericActivityWelfareWithItem(aid, true)
			return fmt.Sprintf("Đã quét gói Tiên Ngọc & mốc Tiên Cảnh (shop %d, mốc %d)", b, c)
		}
		return "Tiên Cảnh Vị Ương (186) chưa mở"
	case "thuongminh":
		if aid, ok := p.activeIDForType(swActivityType); ok {
			b, c := p.GenericActivityWelfareWithItem(aid, true)
			return fmt.Sprintf("Đã quét gói Tiên Ngọc & mốc Thương Minh (shop %d, mốc %d)", b, c)
		}
		return "Thương Minh Yêu Vực (349) chưa mở"
	}

	// Phase 3 & Phase 4 unified definitions
	if def, ok := findUnifiedDef(slug); ok {
		var aid int32
		if def.ActType > 0 {
			var open bool
			aid, open = p.activeIDForType(def.ActType)
			if !open {
				return def.Name + " chưa mở"
			}
		}
		if def.UseItemOp != nil {
			p.sendUnifiedOp(def.UseItemOp, aid, count)
			return fmt.Sprintf("Đã gửi lệnh %s (×%d) cho %s", def.ItemLabel, count, def.Name)
		}
		if aid > 0 {
			b, c := p.GenericActivityWelfareWithItem(aid, true)
			return fmt.Sprintf("Đã mua gói Tiên Ngọc & nhận mốc %s (shop %d, mốc %d)", def.Name, b, c)
		}
		return fmt.Sprintf("Đã kích hoạt %s (×%d)", def.Name, count)
	}
	return "Sự kiện " + slug + " không hỗ trợ dùng item trực tiếp"
}

type unifiedStatusStore struct {
	mu sync.Mutex
	m  map[string]string
}

func (p *Player) setUnifiedStatus(slug, msg string) {
	p.UnifiedStatusMu.Lock()
	defer p.UnifiedStatusMu.Unlock()
	if p.UnifiedStatus == nil {
		p.UnifiedStatus = map[string]string{}
	}
	p.UnifiedStatus[slug] = msg
}

func (p *Player) UnifiedStatusLine(slug string, actType int32) string {
	p.UnifiedStatusMu.Lock()
	msg := p.UnifiedStatus[slug]
	p.UnifiedStatusMu.Unlock()
	if msg != "" {
		return msg
	}
	if actType == 0 {
		return "Thường trực · Sẵn sàng"
	}
	if _, ok := p.activeIDForType(actType); ok {
		return "Đang mở · Sẵn sàng"
	}
	return "Sự kiện chưa mở"
}

func (p *Player) unifiedEventsAutoLoop() {
	select {
	case <-time.After(35 * time.Second):
	case <-p.ctx.Done():
		return
	}
	for {
		if !p.pdWait(0) { return }
		for _, def := range unifiedEventDefs {
			if !p.EventAutoEnabled(def.Slug) {
				continue
			}
			if def.ActType > 0 {
				if _, ok := p.activeIDForType(def.ActType); !ok {
					continue
				}
			}
			res := p.RunUnifiedEvent(def.Slug)
			if !strings.Contains(res, "chưa mở") {
				log.Printf("[%s] [unified:%s] %s", p.Username, def.Slug, res)
			}
		}
		select {
		case <-time.After(10 * time.Minute):
		case <-p.ctx.Done():
			return
		}
	}
}
