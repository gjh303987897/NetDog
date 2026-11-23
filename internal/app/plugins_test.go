package app

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netdog/internal/domain"
	"netdog/internal/plugins"
)

func appPluginPackage(t *testing.T) (string, domain.Plugin) {
	t.Helper()
	// Installation must not execute code. An empty core module suffices for
	// testing the native installation, grant and removal flows.
	code := []byte{0, 'a', 's', 'm', 1, 0, 0, 0}
	return appPluginPackageWithCode(t, code)
}

func appPluginPackageWithCode(t *testing.T, code []byte) (string, domain.Plugin) {
	t.Helper()
	hash := sha256.Sum256(code)
	p := domain.Plugin{ID: "org.example.ui-test", Name: "UI Test Plugin", Runtime: "wasm", APIVersion: 1,
		Entrypoint: "plugin.wasm", SHA256: hex.EncodeToString(hash[:]), Permissions: []string{"ui", "storage"}}
	filename := filepath.Join(t.TempDir(), "test.netdog-plugin")
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	raw, _ := json.Marshal(p)
	for name, data := range map[string][]byte{"plugin.json": raw, "plugin.wasm": code} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return filename, p
}

func TestPluginNativePreviewPermissionsAndUninstall(t *testing.T) {
	app := New()
	root := t.TempDir()
	manager, err := plugins.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	app.SetPlugins(manager)
	filename, p := appPluginPackage(t)
	app.pluginCandidate, app.pluginInstallPath = &p, filename
	_, colors := app.appearance(false)
	tt := ui.NewTester(func(c *ui.Context) {
		app.stateMu.Lock()
		defer app.stateMu.Unlock()
		app.pluginsPage(c, colors)
	}, 1100, 1000)
	if !tt.HasText("Install UI Test Plugin?") {
		t.Fatal("missing installation preview")
	}
	if len(manager.List()) != 0 {
		t.Fatal("preview installed code")
	}
	if err := tt.Click("Confirm install"); err != nil {
		t.Fatal(err)
	}
	waitPluginUI(t, app)
	tt.Frame()
	if app.pluginError != "" {
		t.Fatal(app.pluginError)
	}
	if len(manager.List()) != 1 || manager.List()[0].Enabled {
		t.Fatal("plugin not installed disabled")
	}
	if !tt.HasText("UI Test Plugin") {
		t.Fatal("installed plugin not shown")
	}
	for _, permission := range []string{"ui", "storage"} {
		if err := tt.Click("Allow " + permission + " for UI Test Plugin"); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(manager.Grants(p.ID), permission) {
			t.Fatal("permission switch not persisted")
		}
	}
	if err := tt.Click("Enable UI Test Plugin"); err != nil {
		t.Fatal(err)
	}
	if !manager.List()[0].Enabled {
		t.Fatal("enable switch not persisted")
	}
	reopened, err := plugins.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.StopAll()
	if !reopened.List()[0].Enabled || len(reopened.Grants(p.ID)) != 2 {
		t.Fatal("native authorization flow not restored")
	}
	if err := tt.Click("Disable UI Test Plugin"); err != nil {
		t.Fatal(err)
	}
	if manager.List()[0].Enabled || manager.State(p.ID) != "stopped" {
		t.Fatal("disable did not persist and stop the plugin")
	}
	reloaded, err := plugins.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.StopAll()
	if reloaded.List()[0].Enabled {
		t.Fatal("disabled plugin restored enabled")
	}
	// Removal requires an explicit in-app confirmation.
	if err := tt.Click("Delete UI Test Plugin"); err != nil {
		t.Fatal(err)
	}
	if len(manager.List()) != 1 || !tt.HasText("Remove this plugin and revoke its permissions? Private data will be retained.") {
		t.Fatal("uninstall skipped confirmation")
	}
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatal(err)
	}
	waitPluginUI(t, app)
	tt.Frame()
	if len(manager.List()) != 0 || app.pluginError != "" {
		t.Fatalf("uninstall: %s", app.pluginError)
	}
}

func appToolsPlugin(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, "tools")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	code := []byte{0, 'a', 's', 'm', 1, 0, 0, 0}
	hash := sha256.Sum256(code)
	p := domain.Plugin{ID: "tools", Name: "Example Tools", Version: "1.0.0", Description: "Example WASM tools", Runtime: "wasm", APIVersion: 1, Entrypoint: "plugin.wasm", SHA256: hex.EncodeToString(hash[:])}
	manifest, _ := json.Marshal(p)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.wasm"), code, 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := plugins.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	if err := manager.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
}

func TestPluginManagementSearchFiltersAndWASMDeletion(t *testing.T) {
	app := New()
	app.Query = "unrelated vault search"
	root := t.TempDir()
	appToolsPlugin(t, root)
	manager, err := plugins.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	filename, _ := appPluginPackage(t)
	if _, err := manager.Install(filename); err != nil {
		t.Fatal(err)
	}
	app.SetPlugins(manager)
	app.Section = SectionPlugins
	tt := ui.NewTester(app.View, 1180, 900)
	assertNames := func(wasm, local bool) {
		t.Helper()
		if tt.HasText("UI Test Plugin") != wasm || tt.HasText("Example Tools") != local {
			t.Fatalf("unexpected visible plugins: %v", tt.Texts())
		}
	}
	assertNames(true, true)
	if !tt.HasText("2 installed · 1 enabled · 1 disabled") {
		t.Fatal("missing plugin totals")
	}
	if tt.HasText("Allow storage") {
		t.Fatal("permission controls should be in details")
	}
	if err := tt.Click("Search plugins"); err != nil {
		t.Fatal(err)
	}
	tt.Type("ui-test")
	assertNames(true, false)
	app.pluginQuery = ""
	tt.Frame()
	if err := tt.Click("Enabled"); err != nil {
		t.Fatal(err)
	}
	assertNames(false, true)
	if err := tt.Click("Disabled"); err != nil {
		t.Fatal(err)
	}
	assertNames(true, false)
	if err := tt.Click("Search plugins"); err != nil {
		t.Fatal(err)
	}
	tt.Type("no such plugin")
	if !tt.HasText("No matching plugins") {
		t.Fatal("missing filtered empty state")
	}
	if err := tt.Click("Clear filters"); err != nil {
		t.Fatal(err)
	}
	assertNames(true, true)
	if err := tt.Click("Details for Example Tools"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("WASM · API v1") {
		t.Fatal("WASM runtime details not shown")
	}
	if err := tt.Click("Delete Example Tools"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Cancel delete"); err != nil {
		t.Fatal(err)
	}
	if len(manager.List()) != 2 || app.pluginRemoveID != "" {
		t.Fatal("cancel deleted a plugin")
	}
	if err := tt.Click("Delete Example Tools"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatal(err)
	}
	waitPluginUI(t, app)
	tt.Frame()
	assertNames(true, false)
	if app.pluginError != "" || len(manager.List()) != 1 {
		t.Fatalf("WASM plugin deletion failed: %s", app.pluginError)
	}
}

func TestPluginPageNavigationPreservesSessions(t *testing.T) {
	app := New()
	manager, err := plugins.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	app.SetPlugins(manager)
	app.Sessions = []domain.Session{{ID: "existing", Title: "Existing terminal", Status: domain.SessionConnecting}}
	app.Active = "existing"
	tt := ui.NewTester(app.View, 1180, 760)
	if !tt.HasText("Connecting...") {
		t.Fatal("terminal not initially visible")
	}
	if err := tt.Click("Plugins"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("No plugins installed") || tt.HasText("Connecting...") {
		t.Fatal("plugin page not shown over existing terminal")
	}
	if len(app.Sessions) != 1 || app.Active != "existing" {
		t.Fatal("opening plugin page changed terminal session")
	}
	if err := tt.Click("Existing terminal"); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionHosts || !tt.HasText("Connecting...") || tt.HasText("Install package") {
		t.Fatal("terminal tab did not restore terminal workspace")
	}
	if err := tt.Click("Plugins"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Known Hosts"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("New host"); err != nil {
		t.Fatal(err)
	}
	if app.Section != SectionHosts || !app.hostEditor || tt.HasText("Install package") {
		t.Fatal("new host editor did not open after leaving plugins")
	}
}

func waitPluginUI(t *testing.T, app *App) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		app.stateMu.Lock()
		busy := app.pluginBusy
		app.stateMu.Unlock()
		if !busy {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("plugin UI operation did not finish")
}

func TestWASMNativePanelButtonEndToEnd(t *testing.T) {
	guest := filepath.Join(t.TempDir(), "counter.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", guest, "./plugins/examples/counter")
	cmd.Dir = "../.."
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GOOS=") && !strings.HasPrefix(entry, "GOARCH=") &&
			!strings.HasPrefix(entry, "GOFLAGS=") && !strings.HasPrefix(entry, "CGO_ENABLED=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build guest: %v\n%s", err, output)
	}
	code, err := os.ReadFile(guest)
	if err != nil {
		t.Fatal(err)
	}
	filename, p := appPluginPackageWithCode(t, code)
	manager, err := plugins.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer manager.StopAll()
	if _, err := manager.Install(filename); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetGrants(p.ID, p.Permissions); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	app := New()
	app.Section = SectionPlugins
	app.SetPlugins(manager)
	app.StartPlugin(p.ID)
	waitView := func(text string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			app.stateMu.Lock()
			view := app.pluginViews[p.ID]
			found := view != nil && view.Root != nil && len(view.Root.Children) > 0 && view.Root.Children[0].Text == text
			errText := app.pluginError
			if view != nil && view.Error != "" {
				errText = view.Error
			}
			app.stateMu.Unlock()
			if errText != "" {
				t.Fatal(errText)
			}
			if found {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("native plugin view did not reach %q", text)
	}
	waitView("WASM counter: 0")
	tt := ui.NewTester(app.View, 1180, 900)
	if !tt.HasText("WASM counter: 0") {
		t.Fatal("WASM result not rendered as native UI")
	}
	if err := tt.Click("Increment counter"); err != nil {
		t.Fatal(err)
	}
	waitView("WASM counter: 1")
	tt.Frame()
	if !tt.HasText("WASM counter: 1") {
		t.Fatal("native button event did not round trip through WASM")
	}
}
