package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildJobsSeqRandAndList(t *testing.T) {
	jobs, err := buildJobs(startReq{
		NameMode: "seq",
		Prefix:   "beeclone",
		StartNum: 100,
		Count:    3,
		PwdMode:  "same",
		FixedPwd: "Pass1234",
	})
	if err != nil || len(jobs) != 3 || jobs[0].Username != "beeclone100" || jobs[2].Username != "beeclone102" {
		t.Fatalf("unexpected seq jobs: %+v err=%v", jobs, err)
	}

	rJobs, err := buildJobs(startReq{
		NameMode: "rand",
		Prefix:   "acc_",
		Count:    4,
		PwdMode:  "random",
	})
	if err != nil || len(rJobs) != 4 || len(rJobs[0].Password) != 12 {
		t.Fatalf("unexpected rand jobs: %+v err=%v", rJobs, err)
	}

	lJobs, err := buildJobs(startReq{
		NameMode: "list",
		ListText: "user1111|Custom99\nuser2222",
		PwdMode:  "same",
		FixedPwd: "Default88",
	})
	if err != nil || len(lJobs) != 2 || lJobs[0].Password != "Custom99" || lJobs[1].Password != "Default88" {
		t.Fatalf("unexpected list jobs: %+v err=%v", lJobs, err)
	}
}

func TestParseProxyURL(t *testing.T) {
	u, err := parseProxyURL("103.1.2.3:8080:myuser:mypass")
	if err != nil || u == nil || u.Host != "103.1.2.3:8080" || u.User.Username() != "myuser" {
		t.Fatalf("unexpected proxy parse: %v err=%v", u, err)
	}
}

func TestHandleIndexRendersHTML(t *testing.T) {
	app := newRegApp(t.TempDir())
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	app.handleIndex(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "TYTD Reg Tool") {
		t.Fatalf("unexpected index response: code=%d", rec.Code)
	}
}
