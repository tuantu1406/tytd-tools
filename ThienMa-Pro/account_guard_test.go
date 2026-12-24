package tytd_go

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"tytd_go/internal/model"
)

func TestAccountGuardStrongPassword(t *testing.T) {
	p1 := agGenStrongPassword(12)
	p2 := agGenStrongPassword(12)
	if len(p1) != 12 || len(p2) != 12 {
		t.Fatalf("expected 12-char passwords, got %d and %d", len(p1), len(p2))
	}
	if p1 == p2 {
		t.Fatalf("expected distinct random passwords, got %q", p1)
	}
}

func TestAccountGuardPageRendersHTML(t *testing.T) {
	tb := &TeleBot{}
	req := httptest.NewRequest(http.MethodGet, "/bao-mat", nil)
	rec := httptest.NewRecorder()
	tb.agPage(rec, req, 1, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /bao-mat, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "btnScanAll") || !strings.Contains(body, "btnChangePwd") || !strings.Contains(body, "btnWatchStart") || !strings.Contains(body, "alertBanner") {
		t.Fatalf("missing expected controls in account_guard.html")
	}
}

func TestAccountGuardWatchdogDefaultsAndPersist(t *testing.T) {
	cfgPath := t.TempDir() + "/account_guard_config.json"
	tb1 := &TeleBot{agStatePath: cfgPath}
	h1 := tb1.agHub(1)
	if !h1.autoWatch || !h1.desktopAlert || h1.intervalSec != 300 {
		t.Fatalf("expected watchdog default ON (300s, desktopAlert=true), got %+v", h1)
	}
	h1.mu.Lock()
	h1.intervalSec = 180
	h1.checkBinds = true
	h1.ntfyTopic = "tytd-test-topic"
	h1.telegramChatID = "12345"
	h1.panicEnabled = true
	h1.panicThreshold = 5
	h1.backupPassword = "BackupPass123"
	h1.delayMs = 2000
	h1.proxies = []string{"1.2.3.4:8080:u:p"}
	h1.mu.Unlock()
	tb1.agSaveState(h1)

	tb2 := &TeleBot{agStatePath: cfgPath}
	h2 := tb2.agHub(1)
	if !h2.autoWatch || h2.intervalSec != 180 || !h2.checkBinds || !h2.desktopAlert || h2.ntfyTopic != "tytd-test-topic" || h2.telegramChatID != "12345" || !h2.panicEnabled || h2.panicThreshold != 5 || h2.backupPassword != "BackupPass123" || !h2.skipKnownWrong || !h2.canaryMode || h2.delayMs != 2000 || len(h2.proxies) != 1 {
		t.Fatalf("persisted guard config not restored: %+v", h2)
	}
}

func TestAccountGuardPrunesDeletedUsers(t *testing.T) {
	tb := &TeleBot{}
	h := tb.agHub(1)
	h.mu.Lock()
	h.statuses["keep"] = &agAccountStatus{ID: "keep", CheckStatus: "ok"}
	h.statuses["gone"] = &agAccountStatus{ID: "gone", CheckStatus: "wrong_pass"}
	h.alertedWrong["keep"] = true
	h.alertedWrong["gone"] = true
	h.activeAlerts = []agAlertItem{
		{ID: "keep", Username: "u_keep"},
		{ID: "gone", Username: "u_gone"},
	}
	agPruneStaleLocked(h, []model.User{{ID: "keep"}})
	if _, ok := h.statuses["gone"]; ok {
		h.mu.Unlock()
		t.Fatalf("expected deleted user status to be pruned")
	}
	if h.alertedWrong["gone"] {
		h.mu.Unlock()
		t.Fatalf("expected deleted user alertedWrong to be pruned")
	}
	if len(h.activeAlerts) != 1 || h.activeAlerts[0].ID != "keep" {
		h.mu.Unlock()
		t.Fatalf("expected only alive alert to remain, got %+v", h.activeAlerts)
	}
	h.mu.Unlock()

	// Also verify agForgetUser immediately purges a specific user ID.
	tb.agForgetUser(1, "keep")
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.statuses) != 0 || len(h.alertedWrong) != 0 || len(h.activeAlerts) != 0 {
		t.Fatalf("expected agForgetUser to purge all state for keep, got statuses=%d alerted=%d alerts=%d", len(h.statuses), len(h.alertedWrong), len(h.activeAlerts))
	}
}
