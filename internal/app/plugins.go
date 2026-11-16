package app

import (
	"slices"

	"github.com/egoist/mygo"

	"netcatty/internal/domain"
	"netcatty/internal/i18n"
	"netcatty/internal/plugins"
)

func (a *App) pluginResult(err error) {
	a.pluginError = ""
	if err != nil {
		a.pluginError = err.Error()
	}
	a.refresh()
}

// ChoosePluginPackage opens a native picker. Validation never executes code.
func (a *App) ChoosePluginPackage() {
	if a.Plugins == nil || a.pluginBusy {
		return
	}
	a.pluginBusy, a.pluginError, a.pluginNotice = true, "", i18n.Message{}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.Window, Title: a.T("Install WASM plugin"),
			Filters: []mygo.FileFilter{{Name: a.T("Netcatty plugin package"), Extensions: []string{"netcatty-plugin", "zip"}}},
		})
		if err != nil || len(paths) == 0 {
			a.update(func() { a.pluginBusy = false; a.pluginResult(err) })
			return
		}
		candidate, err := plugins.InspectPackage(paths[0])
		a.update(func() {
			a.pluginBusy = false
			a.pluginResult(err)
			if err == nil {
				a.pluginCandidate, a.pluginInstallPath = &candidate, paths[0]
			}
		})
	}()
}

func (a *App) InstallPluginPackage() {
	if a.Plugins == nil || a.pluginCandidate == nil || a.pluginBusy {
		return
	}
	candidate, path := *a.pluginCandidate, a.pluginInstallPath
	a.pluginBusy, a.pluginError = true, ""
	go func() {
		p, err := a.Plugins.InstallReviewed(path, candidate)
		a.update(func() {
			a.pluginBusy = false
			a.pluginResult(err)
			if err == nil {
				a.pluginCandidate, a.pluginInstallPath = nil, ""
				a.pluginQuery, a.pluginFilter, a.pluginDetailsID = "", 0, p.ID
				a.pluginNotice = i18n.M("%s installed. Review permissions, then enable and start it.", p.DisplayName())
			}
		})
	}()
}

func (a *App) ReloadPlugins() {
	if a.Plugins == nil || a.pluginBusy {
		return
	}
	a.pluginBusy = true
	go func() {
		err := a.Plugins.Reload()
		a.update(func() {
			a.pluginBusy = false
			clear(a.pluginViews)
			a.pluginResult(err)
		})
	}()
}

func (a *App) StartPlugin(id string) {
	if a.Plugins == nil {
		return
	}
	a.pluginError = ""
	a.pluginDetailsID = id
	showView := false
	for _, p := range a.Plugins.List() {
		if p.ID == id {
			showView = p.RuntimeKind() == domain.PluginRuntimeProcess || p.RuntimeKind() == domain.PluginRuntimeBuiltin || slices.Contains(p.Permissions, domain.PluginPermissionUI)
		}
	}
	go func() {
		err := a.Plugins.Start(id)
		a.update(func() { a.pluginResult(err) })
		if err == nil && showView {
			a.RefreshPluginView(id)
		}
	}()
}

func (a *App) StopPlugin(id string) {
	if a.Plugins != nil {
		a.Plugins.Stop(id)
		delete(a.pluginViews, id)
		a.clearDefaultPluginViews(id)
		a.refresh()
	}
}

func (a *App) EnablePlugin(id string, enabled bool) {
	if a.Plugins == nil {
		return
	}
	a.pluginResult(a.Plugins.SetEnabled(id, enabled))
	if !enabled {
		delete(a.pluginViews, id)
		a.clearDefaultPluginViews(id)
	}
}

func (a *App) GrantPluginPermission(id, permission string, allow bool) {
	if a.Plugins == nil {
		return
	}
	grants := a.Plugins.Grants(id)
	grants = slices.DeleteFunc(grants, func(grant string) bool { return grant == permission })
	if allow {
		grants = append(grants, permission)
	}
	a.pluginResult(a.Plugins.SetGrants(id, grants))
	delete(a.pluginViews, id)
}

func (a *App) UninstallPlugin(id string) {
	if a.Plugins == nil || a.pluginBusy {
		return
	}
	a.pluginBusy = true
	go func() {
		err := a.Plugins.Uninstall(id)
		a.update(func() {
			a.pluginBusy, a.pluginRemoveID = false, ""
			a.pluginResult(err)
			if err == nil {
				delete(a.pluginViews, id)
				a.clearDefaultPluginViews(id)
				if a.pluginDetailsID == id {
					a.pluginDetailsID = ""
				}
				a.pluginNotice = i18n.M("%s uninstalled. Its private data is retained for reinstallation.", id)
			}
		})
	}()
}

func (a *App) RestoreDefaultPlugins() {
	if a.Plugins == nil || a.pluginBusy {
		return
	}
	a.pluginBusy = true
	go func() {
		err := a.Plugins.RestoreDefaults()
		a.update(func() { a.pluginBusy = false; a.pluginResult(err) })
	}()
}

func pluginPermissionDescription(permission string) string {
	switch permission {
	case "ui":
		return "Show native panels and receive their button events"
	case "storage":
		return "Read and write this plugin's private data (up to 1 MiB)"
	default:
		return permission
	}
}
