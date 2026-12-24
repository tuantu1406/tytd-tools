package tytd_go

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTMSupplyEnvelope(t *testing.T) {
	d := tmCmd{Scope: "a", Action: "free", Activity: 1, Account: "1"}
	e := d
	e.Account = "2"
	valid := tmBulk{Scope: "a", Commands: []tmCmd{d, e}}
	if !tmSupplyBatchValid(valid) {
		t.Fatal("rejected valid")
	}
	for _, bad := range []tmCmd{d, {Account: "2", Scope: "b", Action: "free", Activity: 1}, {Account: "2", Scope: "a", Action: "speed", Activity: 1}, {Account: "", Scope: "a", Action: "free", Activity: 1}} {
		if tmSupplyBatchValid(tmBulk{Scope: "a", Commands: []tmCmd{d, bad}}) {
			t.Fatal(bad)
		}
	}
	valid.CheckOnly = true
	if tmSupplyBatchValid(valid) {
		t.Fatal("check only")
	}
}
func TestTMBatchGzip(t *testing.T) {
	for _, v := range []string{"gzip, deflate", "gzip;q=0", ""} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", v)
		sample := obj{"text": "Đội 1", "rows": []any{"17", "99"}}
		tmWriteBatch(w, r, sample, true)
		var body io.Reader = w.Body
		if v == "gzip, deflate" {
			z, err := gzip.NewReader(body)
			if err != nil {
				t.Fatal(err)
			}
			body = z
			defer z.Close()
		} else if w.Header().Get("Content-Encoding") != "" {
			t.Fatal("encoding")
		}
		var got obj
		if err := json.NewDecoder(body).Decode(&got); err != nil || !reflect.DeepEqual(sample, got) {
			t.Fatal(got, err)
		}
	}
}
func TestTMFastOrdersKeepChecks(t *testing.T) {
	p := tmTestPlayer()
	now := time.Now()
	full := p.tmRead(now)
	quick := p.tmReadMode(now, false)
	full.Bag = nil
	full.UID = ""
	full.Strength = ""
	full.People = nil
	if !reflect.DeepEqual(full, quick) {
		t.Fatal("changed command state")
	}
	for _, action := range []string{"move", "fight", "return", "heal", "guard", "fruit"} {
		cmd := tmCmd{Action: action, Scope: "different", Target: 1011, Activity: 123}
		if p.tmSubmit(cmd, false) == nil || len(p.writeChan) != 0 {
			t.Fatal(action)
		}
	}
}

func TestTMDashboardTemplate(t *testing.T) {
	if strings.Contains(tmDashboard, "/*TM_PANEL*/null") || !strings.Contains(tmDashboard, "window.tmLaunch") || strings.Count(tmDashboard, "</script>") != strings.Count(tmMulti, "</script>") {
		t.Fatal("panel template")
	}
}
