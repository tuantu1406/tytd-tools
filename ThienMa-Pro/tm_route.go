package tytd_go

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
)

//go:embed tm-roads.json
var tmRoadJSON []byte
var tmRoads map[int32]map[int32]int

func init() {
	if err := json.Unmarshal(tmRoadJSON, &tmRoads); err != nil {
		panic(err)
	}
}

// The local proto models only part of GameInfo. Read the extra optional fields.
func tmExtra(data []byte) (map[string]bool, int32) {
	f := map[string]bool{}
	var atk int32
	for len(data) > 0 {
		n, t, l := protowire.ConsumeTag(data)
		if l < 0 {
			break
		}
		data = data[l:]
		k := protowire.ConsumeFieldValue(n, t, data)
		if k < 0 {
			break
		}
		if t == protowire.VarintType {
			x, _ := protowire.ConsumeVarint(data)
			if (n == 4 || n == 25) && x > 0 {
				f[fmt.Sprint(x)] = true
			}
			if n == 14 {
				atk = int32(x)
			}
		}
		if n == 4 && t == protowire.BytesType {
			b, _ := protowire.ConsumeBytes(data)
			for len(b) > 0 {
				x, m := protowire.ConsumeVarint(b)
				if m < 0 {
					break
				}
				if x > 0 {
					f[fmt.Sprint(x)] = true
				}
				b = b[m:]
			}
		}
		data = data[k:]
	}
	return f, atk
}

type tmPlan struct {
	Path           []int32
	Next           int32
	Action, Reason string
	Recover, Done  bool
}

func tmPath(v tmView, goal int32, pvp, back bool) []int32 {
	start := v.Location
	dist := map[int32]int{start: 0}
	prev := map[int32]int32{}
	seen := map[int32]bool{}
	for {
		var a int32
		best := 1 << 30
		for i, d := range dist {
			if !seen[i] && (d < best || d == best && i < a) {
				best = d
				a = i
			}
		}
		if a == 0 {
			return nil
		}
		if a == goal {
			r := []int32{a}
			for a != start {
				a = prev[a]
				r = append(r, a)
			}
			for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
				r[i], r[j] = r[j], r[i]
			}
			return r
		}
		seen[a] = true
		for b, w := range tmRoads[a] {
			c, ok := v.Cities[b]
			if !ok || c.Owner == "" || v.Detail[b].Dead {
				continue
			}
			if c.Owner != v.Own {
				blocked := false
				for _, h := range v.People {
					if h.To == b && h.Side != "Cùng bang" && (!pvp || v.Friends[h.Union]) {
						blocked = true
						break
					}
				}
				if blocked {
					continue
				}
				if back || v.Friends[c.Owner] || (!pvp && (c.Owner != "0" || c.Fight)) || a == start && v.Cities[a].Owner != v.Own {
					continue
				}
				if b != goal && b >= 1001 && b <= 1016 {
					continue
				}
			}
			if old, ok := dist[b]; !ok || best+w < old {
				dist[b] = best + w
				prev[b] = a
			}
		}
	}
}
func tmMission(v tmView, goal int32, pvp, recovering bool) tmPlan {
	return tmMissionAt(v, goal, pvp, recovering, 100)
}
func tmMissionAt(v tmView, goal int32, pvp, recovering bool, level int32) (r tmPlan) {
	r.Recover = recovering
	if !v.Ready || v.MapTime == 0 || v.Epoch-v.MapTime > 12000 || !v.Known || v.Max <= 0 || v.Cities[v.Home].Owner != v.Own || v.Cities[v.Location].Owner == "" || v.Cities[goal].Owner == "" || tmRoads[goal] == nil {
		r.Reason = "Chờ bản đồ, vị trí và Linh Lực"
		return
	}
	if !v.aboveMin() {
		r.Recover = true
	}
	if v.Dead || v.Moving {
		r.Reason = "Chờ hồi sinh hoặc kết thúc hành quân"
		return
	}
	if v.Power < tmGoal(v.Max, level) && v.Location == v.Home && v.Location != goal {
		r.Recover = true
	}
	if r.Recover {
		if v.Location != v.Home {
			if v.Cities[v.Location].Owner == v.Own {
				r.Path = []int32{v.Location, v.Home}
			} else {
				r.Path = tmPath(v, v.Home, false, true)
				if len(r.Path) == 0 {
					for id := range tmRoads[v.Location] {
						if v.Cities[id].Owner == v.Own && !v.Detail[id].Dead && (len(r.Path) == 0 || id < r.Path[1]) {
							r.Path = []int32{v.Location, id, v.Home}
						}
					}
				}
			}
			if len(r.Path) < 2 {
				r.Reason = "Chờ điểm kề thuộc bang để rút"
				return
			}
			r.Next = r.Path[1]
			r.Action = "move"
			if r.Next == v.Home {
				r.Action = "return"
			}
			r.Reason = "Rút về nhà, ghi nhớ đích"
			return
		}
		if v.Power < tmGoal(v.Max, level) && v.BallKnown && v.Ball > 0 && v.Epoch-v.BallTime < 75000 {
			r.Action = "heal"
			r.Next = v.Home
			r.Reason = "Hồi từ Bóng theo mức đã chọn"
			return
		}
		if !v.aboveMin() {
			r.Reason = "Chờ Linh Lực trên 35%"
			return
		}
		r.Recover = false
	}
	if v.Location == goal && v.Cities[goal].Owner == v.Own {
		r.Done = true
		r.Reason = "Đã đến và kiểm soát mục tiêu"
		return
	}
	if v.Cities[v.Location].Owner != v.Own {
		r.Reason = "Đã đến điểm giao tranh, chờ đổi chủ"
		return
	}
	r.Path = tmPath(v, goal, pvp, false)
	if len(r.Path) < 2 {
		r.Reason = "Chưa có đường hợp lệ trong chế độ đã chọn"
		return
	}
	r.Next = r.Path[1]
	c := v.Cities[r.Next]
	r.Action = "move"
	r.Reason = "Đi qua điểm của bang"
	if c.Owner != v.Own {
		if v.AutoCity == r.Next {
			r.Action = "move"
			r.Reason = "Trở lại điểm đã bật tự đánh trên máy chủ"
			return
		}
		r.Action = "guard"
		r.Reason = "Tiến quân và đánh Thủ Vệ"
		if c.Owner != "0" || c.Fight {
			r.Action = "fight"
			r.Reason = "Tiến quân và giao chiến"
		}
	}
	return
}

func tmOrderResult(b []byte) (int32, bool) {
	for len(b) > 0 {
		n, t, k := protowire.ConsumeTag(b)
		if k < 0 {
			break
		}
		b = b[k:]
		if n == 1 && t == protowire.VarintType {
			x, m := protowire.ConsumeVarint(b)
			return int32(x), m > 0
		}
		k = protowire.ConsumeFieldValue(n, t, b)
		if k < 0 {
			break
		}
		b = b[k:]
	}
	return 0, false
}
