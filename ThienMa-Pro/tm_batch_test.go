package tytd_go

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTMImport(t *testing.T) {
	rows := parseEventLines("a|dummy|710068\r\nA|dummy|710068\nb\tdummy|pass\t710069\na|dummy\nwrong\n|dummy\nc|dummy|abc\nd|dummy|710068", "710069", map[string]bool{eventKey("D", 710068): true})
	if len(rows) != 8 {
		t.Fatal(len(rows))
	}
	for i, r := range rows {
		if r.Valid != (i == 0 || i == 2 || i == 3) {
			t.Fatal(i)
		}
	}
	if rows[2].password != "dummy|pass" || rows[3].Server != 710069 {
		t.Fatal("columns")
	}
	b, _ := json.Marshal(rows)
	if strings.Contains(string(b), "dummy") {
		t.Fatal("secret in response")
	}
}
