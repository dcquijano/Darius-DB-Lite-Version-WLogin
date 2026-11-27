package main

import (
	"strings"
	"testing"

	"dariusdb/internal/core"
)

func TestTrayMenuAndServiceActionsRequireLogin(t *testing.T) {
	root := t.TempDir()
	paths := core.NewPaths(root)
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	st := core.LoadSettings(root)
	app := NewAppWithOptions(paths, st, true)

	// Before login: tray menu must disable all service/tool/quit controls; only Sign In is enabled.
	if app.GetAuthStatus().Authenticated {
		t.Fatal("expected app to start unauthenticated")
	}
	if err := app.StartAll(); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected StartAll to require authentication, got %v", err)
	}
	if err := app.StopAll(); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected StopAll to require authentication, got %v", err)
	}
	if err := app.Start("mysql"); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected Start to require authentication, got %v", err)
	}
	if err := app.SaveConfig("apache", "# test"); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected SaveConfig to require authentication, got %v", err)
	}
	if _, err := app.TerminalExec("status"); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected TerminalExec to require authentication, got %v", err)
	}
	if _, err := app.SetAutoRunConfig(true, map[string]bool{"mysql": true}); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected SetAutoRunConfig to require authentication, got %v", err)
	}
	if err := app.SaveGitHubToken("ghp_test"); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected SaveGitHubToken to require authentication, got %v", err)
	}

	lockedMenu := app.buildTrayMenu()
	enabledCount := 0
	for _, it := range lockedMenu {
		if it.Separator {
			continue
		}
		if !it.Disabled {
			enabledCount++
			if !strings.Contains(it.Label, "Sign In") {
				t.Fatalf("expected only Sign In item enabled while locked, found enabled item: %q", it.Label)
			}
		}
	}
	if enabledCount != 1 {
		t.Fatalf("expected exactly 1 enabled tray item while locked, got %d", enabledCount)
	}
	if tip := app.trayTooltip(); !strings.Contains(tip, "Locked") {
		t.Fatalf("expected locked tray tooltip, got %q", tip)
	}

	// After login: Start All, Stop All, Logout, and Quit must be enabled.
	if _, err := app.Login("dariusdb", "admin"); err != nil {
		t.Fatalf("Login with defaults failed: %v", err)
	}
	unlockedMenu := app.buildTrayMenu()
	foundStartAll, foundStopAll, foundLogout, foundQuit := false, false, false, false
	for _, it := range unlockedMenu {
		if it.Disabled || it.Separator {
			continue
		}
		switch {
		case it.Label == "Start All":
			foundStartAll = true
		case it.Label == "Stop All":
			foundStopAll = true
		case strings.Contains(it.Label, "Logout"):
			foundLogout = true
		case strings.HasPrefix(it.Label, "Quit"):
			foundQuit = true
		}
	}
	if !foundStartAll || !foundStopAll || !foundLogout || !foundQuit {
		t.Fatalf("expected Start All, Stop All, Logout, Quit enabled after login; got start=%v stop=%v logout=%v quit=%v",
			foundStartAll, foundStopAll, foundLogout, foundQuit)
	}

	// After logout: tray locks again.
	app.Logout()
	if app.GetAuthStatus().Authenticated {
		t.Fatal("expected unauthenticated after Logout")
	}
	relockedMenu := app.buildTrayMenu()
	for _, it := range relockedMenu {
		if !it.Separator && !it.Disabled && !strings.Contains(it.Label, "Sign In") {
			t.Fatalf("expected item %q disabled after Logout", it.Label)
		}
	}
}
