package tytd_go

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"

	"google.golang.org/protobuf/encoding/protowire"
)

// Pháp Bảo (MagicTreasure) & Tạo Hóa Chí Bảo (Artifact) Optional Chest Opener & Activator.
// Verified against Bag.proto, MagicTreasure.proto, Artifact.proto, script.js & GameBoxDB/MagicTreasureDB/ArtifactDB:
//   - S_BAG_DATA_SYNC_MSG              = 20301  -> resp "012d" (already routed in player.go)
//   - S_BAG_USE_PROP                   = 20302  -> cmd "00004f4e", resp "012e"
//     UsePropReq { f1=propId(int32), f2=count(string), f3=extraParam(bytes UseOptionalBoxParam) }
//     UseOptionalBoxParam { f1=repeated BagDataMsg{ f1=propId(int32), f2=num(string = boxCount) } }
//     UsePropResp { f1=ret(int32), f2=reward(string) }
//   - S_MAGIC_TREASURE_PLAYER_DATA_MSG = 26301  -> resp "189d" (26301-20000=6301)
//     MagicTreasurePlayerDataMsg { f1=repeated MagicTreasureDataMsg{ f1=magicTreasureId, f2=starLv, f3=lv } }
//   - S_MAGIC_TREASURE_ACTIVE_REQ      = 26304  -> cmd "000066c0", resp "18a0" (26304-20000=6304)
//     MagicTreasureActiveReq { f1=magicTreasureId(int32) } -> MagicTreasureActiveRsp { f1=ret(int32) }
//   - S_MAGIC_TREASURE_SYNC_DATA_MSG   = 26306  -> resp "18a2" (26306-20000=6306)
//   - S_ARTIFACT_LVUP                  = 233401 -> cmd "00038fb9", resp "8279" (233401-200000=33401)
//     ArtifactLvUpReq { f1=artifactId(int32) } -> ArtifactLvUpResp { f1=ret(int32), f2=lv(int32) }
//   - S_ARTIFACT_SYNC                  = 233403 -> resp "827b" (233403-200000=33403)
//     ArtifactSync { f1=repeated ArtifactData{ f1=id(int32), f2=lv(int32) } }
const (
	BAG_USE_PROP_CMD = "00004f4e" // 20302
	SERVER_BAG_USE   = "012e"     // 302

	SERVER_MAGIC_TREASURE_PLAYER_DATA = "189d" // 26301 - 20000
	MAGIC_TREASURE_ACTIVE_CMD         = "000066c0"
	SERVER_MAGIC_TREASURE_ACTIVE      = "18a0" // 26304 - 20000
	SERVER_MAGIC_TREASURE_SYNC_DATA   = "18a2" // 26306 - 20000

	ARTIFACT_LVUP_CMD    = "00038fb9" // 233401
	SERVER_ARTIFACT_LVUP = "8279"     // 33401
	SERVER_ARTIFACT_SYNC = "827b"     // 33403
)

var (
	treasureTrackedItem  map[int32]bool
	treasureByKey        map[string]treasureDef
	treasurePieceKind    map[int32]string // pieceID -> "pb" | "cb"
	treasureBoxesByPiece map[int32][]treasureBoxDef
	treasureSortedBoxes  []treasureBoxDef
)

func init() {
	treasureTrackedItem = make(map[int32]bool, len(treasureCatalog)+len(treasureBoxCatalog))
	treasureByKey = make(map[string]treasureDef, len(treasureCatalog))
	treasurePieceKind = make(map[int32]string, len(treasureCatalog))
	for _, d := range treasureCatalog {
		treasureTrackedItem[d.PieceID] = true
		treasureByKey[treasureKey(d.Kind, d.ID)] = d
		treasurePieceKind[d.PieceID] = d.Kind
	}

	// Sort all boxes Old -> New: narrower boxes (fewer options) first, then lower BoxID first.
	treasureSortedBoxes = make([]treasureBoxDef, 0, len(treasureBoxCatalog))
	for _, b := range treasureBoxCatalog {
		treasureSortedBoxes = append(treasureSortedBoxes, b)
	}
	sort.Slice(treasureSortedBoxes, func(i, j int) bool {
		if len(treasureSortedBoxes[i].Options) != len(treasureSortedBoxes[j].Options) {
			return len(treasureSortedBoxes[i].Options) < len(treasureSortedBoxes[j].Options)
		}
		return treasureSortedBoxes[i].BoxID < treasureSortedBoxes[j].BoxID
	})

	treasureBoxesByPiece = make(map[int32][]treasureBoxDef, len(treasureCatalog))
	for _, b := range treasureSortedBoxes {
		treasureTrackedItem[b.BoxID] = true
		for pid := range b.Options {
			treasureBoxesByPiece[pid] = append(treasureBoxesByPiece[pid], b)
		}
	}
}

func treasureKey(kind string, id int32) string {
	return fmt.Sprintf("%s:%d", kind, id)
}

type playerTreasureState struct {
	mu        sync.Mutex
	bag       map[int32]int   // tracked pieceID / boxID -> count
	activePB  map[int32]int32 // magicTreasureId -> starLv (>=0 means activated)
	activeCB  map[int32]int32 // artifactId -> lv (>0 means activated)
	bagLoaded bool
	pbLoaded  bool
	cbLoaded  bool
	lastMsg   string
}

var playerTreasureStore = struct {
	mu sync.Mutex
	by map[*Player]*playerTreasureState
}{
	by: map[*Player]*playerTreasureState{},
}

func (p *Player) treasureState() *playerTreasureState {
	playerTreasureStore.mu.Lock()
	defer playerTreasureStore.mu.Unlock()
	st := playerTreasureStore.by[p]
	if st == nil {
		st = &playerTreasureState{
			bag:      map[int32]int{},
			activePB: map[int32]int32{},
			activeCB: map[int32]int32{},
		}
		playerTreasureStore.by[p] = st
	}
	return st
}

// treasureMergeBagSync captures all Pháp Bảo / Chí Bảo fragments and optional chests from 012d bag sync frames.
func (p *Player) treasureMergeBagSync(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	updates := map[int32]int{}
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var propID int32
			var numStr string
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					propID = int32(v)
					sub = sub[k:]
				} else if sn == 2 && styp == protowire.BytesType {
					s, k := protowire.ConsumeString(sub)
					if k < 0 {
						break
					}
					numStr = s
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if propID > 0 && treasureTrackedItem[propID] {
				v, _ := strconv.Atoi(strings.TrimSpace(numStr))
				updates[propID] = v
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	st := p.treasureState()
	st.mu.Lock()
	st.bagLoaded = true
	for id, v := range updates {
		if v <= 0 {
			delete(st.bag, id)
		} else {
			st.bag[id] = v
		}
	}
	st.mu.Unlock()
}

// treasureMergeMagicTreasureSync parses 189d (26301) and 18a2 (26306) MagicTreasure sync packets.
// Both carry f1 = repeated MagicTreasureDataMsg{ f1=magicTreasureId, f2=starLv, f3=lv }.
func (p *Player) treasureMergeMagicTreasureSync(data []byte, fullReplace bool) {
	if p == nil || len(data) == 0 {
		return
	}
	parsed := map[int32]int32{}
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var mtID, starLv int32
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					mtID = int32(v)
					sub = sub[k:]
				} else if sn == 2 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					starLv = int32(v)
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if mtID > 0 {
				if starLv <= 0 {
					starLv = 1
				}
				parsed[mtID] = starLv
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	st := p.treasureState()
	st.mu.Lock()
	st.pbLoaded = true
	if fullReplace {
		st.activePB = parsed
	} else {
		for id, lv := range parsed {
			st.activePB[id] = lv
		}
	}
	st.mu.Unlock()
}

// treasureMergeArtifactSync parses 827b (233403) ArtifactSync:
// f1 = repeated ArtifactData{ f1=id(int32), f2=lv(int32) }.
func (p *Player) treasureMergeArtifactSync(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	parsed := map[int32]int32{}
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var artID, lv int32
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					artID = int32(v)
					sub = sub[k:]
				} else if sn == 2 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					lv = int32(v)
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if artID > 0 {
				parsed[artID] = lv
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	st := p.treasureState()
	st.mu.Lock()
	st.cbLoaded = true
	for id, lv := range parsed {
		if lv > 0 {
			st.activeCB[id] = lv
		} else {
			delete(st.activeCB, id)
		}
	}
	st.mu.Unlock()
}

type treasureBagBox struct {
	BoxID       int32
	Name        string
	Count       int
	OptionCount int
	KindLabel   string // "Chí Bảo" | "Pháp Bảo"
	PerBoxMin   int
	PerBoxMax   int
}

type treasureOpenStep struct {
	BoxID       int32
	BoxName     string
	HaveBox     int
	OpenCount   int
	PerBox      int
	Gain        int
	OptionCount int
}

type treasurePlan struct {
	Kind        string // "pb" | "cb"
	KindLabel   string
	ID          int32
	Name        string
	Quality     int32
	QualLabel   string
	PieceID     int32
	Need        int
	InBag       int
	FromBoxes   int
	Total       int
	Missing     int
	CanActivate bool
	Steps       []treasureOpenStep
	PlanSummary string
}

func treasureQualityLabel(kind string, q int32) string {
	if kind == "cb" {
		return "Chí Bảo"
	}
	switch q {
	case 4:
		return "Đỏ (Tiên Phẩm)"
	case 3:
		return "Cam"
	case 2:
		return "Tím"
	case 1:
		return "Lam"
	default:
		return fmt.Sprintf("Bậc %d", q)
	}
}

// computeTreasurePlans computes all unactivated Pháp Bảo & Chí Bảo plans by summing
// bag fragments + all matching optional chests ordered Old -> New (narrowest -> broadest).
func computeTreasurePlans(bag map[int32]int, activePB, activeCB map[int32]int32) (ready []treasurePlan, partial []treasurePlan, boxesInBag []treasureBagBox) {
	// 1. Inventory of matching chests in bag (already sorted Old -> New).
	for _, b := range treasureSortedBoxes {
		cnt := bag[b.BoxID]
		if cnt <= 0 {
			continue
		}
		kindLabel := "Pháp Bảo"
		minP, maxP := 0, 0
		for pid, qty := range b.Options {
			if treasurePieceKind[pid] == "cb" {
				kindLabel = "Chí Bảo"
			}
			if minP == 0 || qty < minP {
				minP = qty
			}
			if qty > maxP {
				maxP = qty
			}
		}
		boxesInBag = append(boxesInBag, treasureBagBox{
			BoxID:       b.BoxID,
			Name:        b.Name,
			Count:       cnt,
			OptionCount: len(b.Options),
			KindLabel:   kindLabel,
			PerBoxMin:   minP,
			PerBoxMax:   maxP,
		})
	}

	// 2. Evaluate every unactivated Pháp Bảo & Chí Bảo.
	for _, def := range treasureCatalog {
		if def.Kind == "pb" && activePB[def.ID] > 0 {
			continue
		}
		if def.Kind == "cb" && activeCB[def.ID] > 0 {
			continue
		}
		inBag := bag[def.PieceID]
		needMore := def.Need - inBag
		if needMore < 0 {
			needMore = 0
		}
		fromBoxes := 0
		var steps []treasureOpenStep
		for _, box := range treasureBoxesByPiece[def.PieceID] {
			haveBox := bag[box.BoxID]
			if haveBox <= 0 {
				continue
			}
			perBox := box.Options[def.PieceID]
			if perBox <= 0 {
				continue
			}
			fromBoxes += haveBox * perBox
			if needMore > 0 {
				openN := (needMore + perBox - 1) / perBox
				if openN > haveBox {
					openN = haveBox
				}
				gain := openN * perBox
				steps = append(steps, treasureOpenStep{
					BoxID:       box.BoxID,
					BoxName:     box.Name,
					HaveBox:     haveBox,
					OpenCount:   openN,
					PerBox:      perBox,
					Gain:        gain,
					OptionCount: len(box.Options),
				})
				needMore -= gain
			}
		}
		total := inBag + fromBoxes
		if total <= 0 {
			continue
		}
		missing := def.Need - total
		if missing < 0 {
			missing = 0
		}
		kindLabel := "Pháp Bảo"
		if def.Kind == "cb" {
			kindLabel = "Tạo Hóa Chí Bảo"
		}
		var parts []string
		if len(steps) == 0 && inBag >= def.Need {
			parts = append(parts, fmt.Sprintf("Đủ sẵn %d/%d mảnh trong túi (không cần mở rương)", inBag, def.Need))
		} else {
			for _, st := range steps {
				parts = append(parts, fmt.Sprintf("Mở %d× %s (+%d mảnh)", st.OpenCount, st.BoxName, st.Gain))
			}
		}
		plan := treasurePlan{
			Kind:        def.Kind,
			KindLabel:   kindLabel,
			ID:          def.ID,
			Name:        def.Name,
			Quality:     def.Quality,
			QualLabel:   treasureQualityLabel(def.Kind, def.Quality),
			PieceID:     def.PieceID,
			Need:        def.Need,
			InBag:       inBag,
			FromBoxes:   fromBoxes,
			Total:       total,
			Missing:     missing,
			CanActivate: total >= def.Need,
			Steps:       steps,
			PlanSummary: strings.Join(parts, " → "),
		}
		if plan.CanActivate {
			ready = append(ready, plan)
		} else {
			partial = append(partial, plan)
		}
	}

	sort.Slice(ready, func(i, j int) bool {
		if ready[i].Kind != ready[j].Kind {
			return ready[i].Kind == "cb" // Chí Bảo first
		}
		if ready[i].Quality != ready[j].Quality {
			return ready[i].Quality > ready[j].Quality
		}
		if ready[i].InBag != ready[j].InBag {
			return ready[i].InBag > ready[j].InBag
		}
		return ready[i].ID < ready[j].ID
	})
	sort.Slice(partial, func(i, j int) bool {
		if partial[i].Missing != partial[j].Missing {
			return partial[i].Missing < partial[j].Missing
		}
		if partial[i].Kind != partial[j].Kind {
			return partial[i].Kind == "cb"
		}
		return partial[i].ID < partial[j].ID
	})
	return ready, partial, boxesInBag
}

// encodeUseOptionalBoxReq builds UsePropReq with UseOptionalBoxParam.
// Verified in client script.js: BagDataMsg.num == String(boxCount), UsePropReq.count == String(boxCount).
func encodeUseOptionalBoxReq(boxID int32, boxCount int, pieceID int32) []byte {
	cntStr := strconv.Itoa(boxCount)
	var item []byte
	item = protowire.AppendTag(item, 1, protowire.VarintType)
	item = protowire.AppendVarint(item, uint64(pieceID))
	item = protowire.AppendTag(item, 2, protowire.BytesType)
	item = protowire.AppendString(item, cntStr)

	var optParam []byte
	optParam = protowire.AppendTag(optParam, 1, protowire.BytesType)
	optParam = protowire.AppendBytes(optParam, item)

	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(boxID))
	req = protowire.AppendTag(req, 2, protowire.BytesType)
	req = protowire.AppendString(req, cntStr)
	req = protowire.AppendTag(req, 3, protowire.BytesType)
	req = protowire.AppendBytes(req, optParam)
	return req
}

func encodeTreasureSingleID(id int32) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(id))
	return b
}

func extractFirstVarint(raw []byte, field protowire.Number) (int32, bool) {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == field && typ == protowire.VarintType {
			v, k := protowire.ConsumeVarint(b)
			if k < 0 {
				break
			}
			return int32(v), true
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return 0, false
}

// ActivateTreasureFromBoxes opens the exact minimal chests (Old -> New) for (kind, treasureID)
// and immediately activates the Pháp Bảo (26304) or Tạo Hóa Chí Bảo (233401).
func (p *Player) ActivateTreasureFromBoxes(ctx context.Context, kind string, treasureID int32) (string, error) {
	if p == nil || !p.Running {
		return "", fmt.Errorf("tài khoản đang offline")
	}
	def, ok := treasureByKey[treasureKey(kind, treasureID)]
	if !ok {
		return "", fmt.Errorf("không tìm thấy %s #%d trong dữ liệu game", kind, treasureID)
	}

	st := p.treasureState()
	st.mu.Lock()
	bagSnap := make(map[int32]int, len(st.bag))
	for k, v := range st.bag {
		bagSnap[k] = v
	}
	pbSnap := make(map[int32]int32, len(st.activePB))
	for k, v := range st.activePB {
		pbSnap[k] = v
	}
	cbSnap := make(map[int32]int32, len(st.activeCB))
	for k, v := range st.activeCB {
		cbSnap[k] = v
	}
	st.mu.Unlock()

	if kind == "pb" && pbSnap[treasureID] > 0 {
		return "", fmt.Errorf("%s đã kích hoạt rồi", def.Name)
	}
	if kind == "cb" && cbSnap[treasureID] > 0 {
		return "", fmt.Errorf("%s đã kích hoạt rồi", def.Name)
	}

	ready, _, _ := computeTreasurePlans(bagSnap, pbSnap, cbSnap)
	var chosen *treasurePlan
	for i := range ready {
		if ready[i].Kind == kind && ready[i].ID == treasureID {
			chosen = &ready[i]
			break
		}
	}
	if chosen == nil || !chosen.CanActivate {
		return "", fmt.Errorf("%s chưa đủ mảnh (%d/%d)", def.Name, bagSnap[def.PieceID], def.Need)
	}

	var openedLog []string
	for idx, step := range chosen.Steps {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if idx > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(180 * time.Millisecond):
			}
		}
		payload := encodeUseOptionalBoxReq(step.BoxID, step.OpenCount, def.PieceID)
		raw, err := p.phase2RoundTrip(BAG_USE_PROP_CMD, SERVER_BAG_USE, payload, 4000*time.Millisecond)
		if err != nil {
			return "", fmt.Errorf("lỗi mở rương %s (%d): %v", step.BoxName, step.BoxID, err)
		}
		ret, hasRet := extractFirstVarint(raw, 1)
		if hasRet && ret != 0 {
			return "", fmt.Errorf("mở rương %s bị từ chối (ret=%d)", step.BoxName, ret)
		}
		st.mu.Lock()
		if cur := st.bag[step.BoxID] - step.OpenCount; cur <= 0 {
			delete(st.bag, step.BoxID)
		} else {
			st.bag[step.BoxID] = cur
		}
		st.bag[def.PieceID] += step.Gain
		st.mu.Unlock()
		openedLog = append(openedLog, fmt.Sprintf("%d×%s(+%d)", step.OpenCount, step.BoxName, step.Gain))
	}

	if len(chosen.Steps) > 0 {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(220 * time.Millisecond):
		}
	}

	// Activate Pháp Bảo (26304) or Tạo Hóa Chí Bảo (233401).
	cmdHex := MAGIC_TREASURE_ACTIVE_CMD
	respHex := SERVER_MAGIC_TREASURE_ACTIVE
	if kind == "cb" {
		cmdHex = ARTIFACT_LVUP_CMD
		respHex = SERVER_ARTIFACT_LVUP
	}
	rawAct, err := p.phase2RoundTrip(cmdHex, respHex, encodeTreasureSingleID(treasureID), 4000*time.Millisecond)
	if err != nil {
		return "", fmt.Errorf("đã mở rương [%s] nhưng lỗi kích hoạt %s: %v", strings.Join(openedLog, ", "), def.Name, err)
	}
	retAct, hasRet := extractFirstVarint(rawAct, 1)
	if hasRet && retAct != 0 {
		return "", fmt.Errorf("đã mở rương [%s] nhưng kích hoạt %s bị từ chối (ret=%d)", strings.Join(openedLog, ", "), def.Name, retAct)
	}

	st.mu.Lock()
	if kind == "pb" {
		st.activePB[treasureID] = 1
	} else {
		st.activeCB[treasureID] = 1
	}
	if cur := st.bag[def.PieceID] - def.Need; cur <= 0 {
		delete(st.bag, def.PieceID)
	} else {
		st.bag[def.PieceID] = cur
	}
	msg := fmt.Sprintf("✨ Đã kích hoạt %s!", def.Name)
	if len(openedLog) > 0 {
		msg = fmt.Sprintf("✨ Đã mở [%s] & kích hoạt %s!", strings.Join(openedLog, " + "), def.Name)
	}
	st.lastMsg = msg
	st.mu.Unlock()
	log.Printf("[PhapBao] %s: %s", p.Username, msg)
	return msg, nil
}

// webTreasurePage renders and handles /ev/phapbao.
func (t *TeleBot) webTreasurePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	accs := t.allManagedAccounts(leaderID)

	type onlineAccOpt struct {
		ID        string
		Username  string
		Ingame    string
		Server    int
		ReadyN    int
		BoxTypesN int
		BoxTotalN int
		BagLoaded bool
		Player    *Player
	}
	var onlineOpts []onlineAccOpt
	byID := map[string]*onlineAccOpt{}

	for _, a := range accs {
		idNum, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		v, ok := t.session.Load(idNum)
		p, okP := v.(*Player)
		if !ok || !okP || !p.Running {
			continue
		}
		st := p.treasureState()
		st.mu.Lock()
		bagSnap := make(map[int32]int, len(st.bag))
		for k, val := range st.bag {
			bagSnap[k] = val
		}
		pbSnap := make(map[int32]int32, len(st.activePB))
		for k, val := range st.activePB {
			pbSnap[k] = val
		}
		cbSnap := make(map[int32]int32, len(st.activeCB))
		for k, val := range st.activeCB {
			cbSnap[k] = val
		}
		loaded := st.bagLoaded
		st.mu.Unlock()

		rdy, _, boxes := computeTreasurePlans(bagSnap, pbSnap, cbSnap)
		boxTot := 0
		for _, bx := range boxes {
			boxTot += bx.Count
		}
		ig := strings.TrimSpace(p.Name)
		if ig == "" {
			ig = strings.TrimSpace(a.IngameName)
		}
		if ig == "" {
			ig = a.Username
		}
		opt := onlineAccOpt{
			ID:        a.ID,
			Username:  a.Username,
			Ingame:    ig,
			Server:    p.ServerID,
			ReadyN:    len(rdy),
			BoxTypesN: len(boxes),
			BoxTotalN: boxTot,
			BagLoaded: loaded,
			Player:    p,
		}
		onlineOpts = append(onlineOpts, opt)
	}
	for i := range onlineOpts {
		byID[onlineOpts[i].ID] = &onlineOpts[i]
	}

	selID := strings.TrimSpace(r.URL.Query().Get("acc"))
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		if fAcc := strings.TrimSpace(r.FormValue("acc")); fAcc != "" {
			selID = fAcc
		}
		action := strings.TrimSpace(r.FormValue("action"))
		opt := byID[selID]
		if opt == nil || opt.Player == nil {
			t.webRedirectMsg(w, r, "/ev/phapbao", "!!Tài khoản chưa online hoặc không hợp lệ")
			return
		}
		redir := "/ev/phapbao?acc=" + opt.ID
		switch action {
		case "activate":
			kind := strings.TrimSpace(r.FormValue("kind"))
			idVal, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("id")))
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			msg, err := opt.Player.ActivateTreasureFromBoxes(ctx, kind, int32(idVal))
			if err != nil {
				t.pushNotify(chatID, "!!"+opt.Ingame+": "+err.Error())
				t.webRedirectMsg(w, r, redir, "!!"+err.Error())
				return
			}
			t.pushNotify(chatID, opt.Ingame+": "+msg)
			t.webRedirectMsg(w, r, redir, msg)
			return
		default:
			t.webRedirectMsg(w, r, redir, "!!Thao tác không hợp lệ")
			return
		}
	}

	if selID == "" || byID[selID] == nil {
		// Prefer first online account with ready items, otherwise first online account.
		for _, o := range onlineOpts {
			if o.ReadyN > 0 {
				selID = o.ID
				break
			}
		}
		if selID == "" && len(onlineOpts) > 0 {
			selID = onlineOpts[0].ID
		}
	}

	var selected *onlineAccOpt
	var readyPlans, partialPlans []treasurePlan
	var boxesInBag []treasureBagBox
	var activePBCount, activeCBCount int
	var bagLoaded, pbLoaded, cbLoaded bool
	var lastMsg string

	if opt := byID[selID]; opt != nil && opt.Player != nil {
		selected = opt
		st := opt.Player.treasureState()
		st.mu.Lock()
		bagSnap := make(map[int32]int, len(st.bag))
		for k, val := range st.bag {
			bagSnap[k] = val
		}
		pbSnap := make(map[int32]int32, len(st.activePB))
		for k, val := range st.activePB {
			pbSnap[k] = val
		}
		cbSnap := make(map[int32]int32, len(st.activeCB))
		for k, val := range st.activeCB {
			cbSnap[k] = val
		}
		activePBCount = len(st.activePB)
		activeCBCount = len(st.activeCB)
		bagLoaded = st.bagLoaded
		pbLoaded = st.pbLoaded
		cbLoaded = st.cbLoaded
		lastMsg = st.lastMsg
		st.mu.Unlock()

		readyPlans, partialPlans, boxesInBag = computeTreasurePlans(bagSnap, pbSnap, cbSnap)
	}

	t.webRender(w, r, "ev_phapbao", chatID, u, webCSRFOf(r), map[string]any{
		"OnlineAccs":    onlineOpts,
		"Selected":      selected,
		"SelectedID":    selID,
		"ReadyPlans":    readyPlans,
		"PartialPlans":  partialPlans,
		"BoxesInBag":    boxesInBag,
		"ActivePBCount": activePBCount,
		"ActiveCBCount": activeCBCount,
		"BagLoaded":     bagLoaded,
		"PBLoaded":      pbLoaded,
		"CBLoaded":      cbLoaded,
		"LastMsg":       lastMsg,
	})
}
