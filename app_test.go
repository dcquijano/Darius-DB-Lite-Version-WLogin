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

func TestAllSensitiveIPCMethodsRequireAuthAndRedactSecrets(t *testing.T) {
	root := t.TempDir()
	paths := core.NewPaths(root)
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	st := core.LoadSettings(root)
	_ = st.Update(func(s *core.Settings) {
		s.Theme = "light"
		s.Density = "compact"
		s.GitHubToken = "ghp_secret_value"
		s.Engines["mysql"].Password = "mysql_secret"
		s.CloudConnections = []core.CloudConnection{{ID: "c1", Engine: "mysql", Host: "db.example.com", Password: "cloud_secret"}}
	})
	app := NewAppWithOptions(paths, st, true)

	// Safe appearance getter works before login and never exposes secrets.
	appearance := app.GetAppearance()
	if appearance.Theme != "light" || appearance.Density != "compact" {
		t.Fatalf("unexpected appearance: %+v", appearance)
	}

	// Unauthenticated GetSettings / CloudProfiles / Schedules / ConnectionString must redact secrets.
	lockedSettings := app.GetSettings()
	if lockedSettings.GitHubToken != "" || len(lockedSettings.Engines) != 0 || len(lockedSettings.CloudConnections) != 0 {
		t.Fatalf("expected unauthenticated GetSettings to withhold engines/cloud/token, got %+v", lockedSettings)
	}
	if got := app.CloudProfiles(); len(got) != 0 {
		t.Fatalf("expected empty CloudProfiles while locked, got %d", len(got))
	}
	if got := app.Schedules(); len(got) != 0 {
		t.Fatalf("expected empty Schedules while locked, got %d", len(got))
	}
	if got := app.ConnectionString("mysql", "app"); got != "" {
		t.Fatalf("expected empty ConnectionString while locked, got %q", got)
	}
	if got := app.HasGitHubToken(); got {
		t.Fatal("expected HasGitHubToken=false while locked")
	}

	// Every newly gated IPC method must reject unauthenticated calls.
	checks := map[string]error{
		"ReadConfig":                func() error { _, e := app.ReadConfig("mysql"); return e }(),
		"IDESnippet":                func() error { _, e := app.IDESnippet("mysql", "app"); return e }(),
		"ListDatabases":             func() error { _, e := app.ListDatabases("mysql"); return e }(),
		"RunQuery":                  func() error { _, e := app.RunQuery("mysql", "app", "SELECT 1"); return e }(),
		"InsertRow":                 app.InsertRow("mysql", "app", "t", nil),
		"UpdateRow":                 app.UpdateRow("mysql", "app", "t", nil, nil, false),
		"DeleteRow":                 app.DeleteRow("mysql", "app", "t", nil, false),
		"DropTable":                 app.DropTable("mysql", "app", "t"),
		"DropDatabase":              app.DropDatabase("mysql", "app"),
		"SaveCloudProfile":          func() error { _, e := app.SaveCloudProfile(core.CloudConnection{}); return e }(),
		"DeleteCloudProfile":        func() error { _, e := app.DeleteCloudProfile("c1"); return e }(),
		"CloudSyncDatabase":         func() error { _, e := app.CloudSyncDatabase("mysql", "a", "cloud:c1", "b"); return e }(),
		"SaveSchedule":              func() error { _, e := app.SaveSchedule(core.BackupSyncSchedule{}); return e }(),
		"DeleteSchedule":            func() error { _, e := app.DeleteSchedule("s1"); return e }(),
		"RunScheduleNow":            func() error { _, e := app.RunScheduleNow("s1", "sync"); return e }(),
		"SetWindowsTask":            app.SetWindowsTask("02:00", true),
		"ClearSyncLogs":             app.ClearSyncLogs(),
		"OpenSyncLogFile":           app.OpenSyncLogFile(),
		"RedisCommand":              func() error { _, e := app.RedisCommand(0, "PING"); return e }(),
		"RedisDelete":               app.RedisDelete(0, "k"),
		"CloudRedisCommand":         func() error { _, e := app.CloudRedisCommand("cloud:c1", 0, "PING"); return e }(),
		"CloudRedisDelete":          app.CloudRedisDelete("cloud:c1", 0, "k"),
		"CheckSystemUpdate":         func() error { _, e := app.CheckSystemUpdate(); return e }(),
		"SyncFromGitHub":            func() error { _, e := app.SyncFromGitHub(); return e }(),
		"ResetCredentialsToDefault": func() error { _, e := app.ResetCredentialsToDefault(); return e }(),
	}
	for name, err := range checks {
		if err == nil || !strings.Contains(err.Error(), "authentication required") {
			t.Fatalf("expected %s to reject unauthenticated call, got %v", name, err)
		}
	}

	// Sign in: GitHubToken must remain redacted from GetSettings, and SaveSettings must preserve it.
	if _, err := app.Login("dariusdb", "admin"); err != nil {
		t.Fatal(err)
	}
	authedSettings := app.GetSettings()
	if authedSettings.GitHubToken != "" {
		t.Fatal("expected GitHubToken to stay redacted in GetSettings even when authenticated")
	}
	if !app.HasGitHubToken() {
		t.Fatal("expected HasGitHubToken=true when authenticated")
	}
	if err := app.SaveSettings(authedSettings); err != nil {
		t.Fatal(err)
	}
	if got := st.Get().GitHubToken; got != "ghp_secret_value" {
		t.Fatalf("expected SaveSettings with redacted GitHubToken to preserve stored token, got %q", got)
	}

	// Password policy must enforce at least 8 characters.
	if _, err := app.UpdateCredentials("admin", "dariusdb", "short"); err == nil {
		t.Fatal("expected UpdateCredentials to reject passwords shorter than 8 characters")
	}
}

func TestLoginLockoutAfterRepeatedFailures(t *testing.T) {
	root := t.TempDir()
	paths := core.NewPaths(root)
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	app := NewAppWithOptions(paths, core.LoadSettings(root), true)

	for i := 0; i < loginMaxFailuresBeforeLock; i++ {
		if _, err := app.Login("dariusdb", "wrong-password"); err == nil {
			t.Fatalf("expected failure on attempt %d", i+1)
		}
	}
	// Even the correct password must be blocked while locked out.
	if _, err := app.Login("dariusdb", "admin"); err == nil || !strings.Contains(err.Error(), "too many failed") {
		t.Fatalf("expected temporary lockout error, got %v", err)
	}
}
