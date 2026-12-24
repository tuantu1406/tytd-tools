package tytd_go

import (
	"bytes"
	"strings"
	"testing"
	"tytd_go/internal/model"
)

func TestCheckedRosterScope(t *testing.T) {
	webTmpl()
	rows := []model.User{{ID: "1"}, {ID: "2"}}
	for _, ids := range [][]string{nil, {"1", "3"}, {"1", "1"}, {""}} {
		if _, ok := checkedRoster(rows, ids); ok {
			t.Fatal(ids)
		}
	}
	if group, ok := checkedRoster(rows, []string{"2"}); !ok || len(group) != 1 || group[0].ID != "2" {
		t.Fatal(group)
	}
}
func TestPersonalFleetRender(t *testing.T) {
	var page bytes.Buffer
	member := model.User{ID: "123", Username: "demo"}
	data := map[string]any{"Rows": []map[string]any{{"M": member, "T": map[string]bool{}, "Running": true}}, "Open": map[string]bool{}, "AnyLK": false}
	view := webViewModel{User: &model.User{ID: "1"}, Path: "/members", PersonalMode: true, IsLeader: true, Data: data}
	if err := webTmpl()["members"].ExecuteTemplate(&page, "layout", view); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"demo", "accounts", "daily", "events", "fleetnav", "stopPropagation", "X-Tytd-JSON", "</html>"} {
		if !strings.Contains(page.String(), part) {
			t.Fatal(part)
		}
	}
}
