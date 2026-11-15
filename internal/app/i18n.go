package app

import (
	"github.com/egoist/mygo"
	mygoi18n "github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"netcatty/internal/domain"
	"netcatty/internal/i18n"
)

// Locale is safe for background tasks that build native dialog titles.
func (a *App) Locale() string {
	if chosen := a.language.Load(); chosen != nil && *chosen != domain.LanguageSystem {
		return *chosen
	}
	return mygoi18n.Locale()
}

// T translates host-owned UI text, leaving user and plugin data untouched.
func (a *App) T(source string, args ...any) string {
	return i18n.Tr(a.Locale(), source, args...)
}

// ApplyLanguage synchronizes MyGo's controls, menus and OS language handling.
// Call on startup after loading settings, before creating the window.
func (a *App) ApplyLanguage() {
	language := domain.NormalizeLanguage(a.Settings.Language)
	a.language.Store(&language)
	if mygo.App.IsReady() {
		tag := ""
		if language != domain.LanguageSystem {
			tag = language
		}
		mygo.App.SetLocale(tag)
	}
}

// SetLanguage immediately updates the UI and saves the user's preference.
func (a *App) SetLanguage(language string) error {
	unlock := a.lockStateIfNeeded()
	defer unlock()
	a.Settings.Language = domain.NormalizeLanguage(language)
	a.ApplyLanguage()
	err := a.persist()
	a.refresh()
	return err
}

// selectValue separates translated labels from durable protocol/config values.
func (a *App) selectValue(c *ui.Context, value *string, values []string, labels []string, label string) ui.Element {
	options := make([]string, len(values))
	selected := ""
	for i, key := range values {
		options[i] = a.T(labels[i])
		if key == *value {
			selected = options[i]
		}
	}
	element := ui.Select(c, &selected, options).Label(a.T(label))
	if element.Changed() {
		for i, text := range options {
			if text == selected {
				*value = values[i]
				break
			}
		}
	}
	return element
}

func (a *App) sessionStatusLabel(session domain.Session) string {
	if session.Status == domain.SessionClosed && session.Error == "" && session.ExitCode != nil {
		return a.T("Exited %d", *session.ExitCode)
	}
	return a.T(session.StatusLabel())
}

func pluginStateLabel(state string) string {
	switch state {
	case "running":
		return "Running"
	case "starting":
		return "Starting"
	case "error":
		return "Error"
	case "disabled":
		return "Disabled"
	default:
		return "Stopped"
	}
}

func pluginPermissionName(permission string) string {
	switch permission {
	case "ui":
		return "Native UI"
	case "storage":
		return "Private storage"
	default:
		return permission
	}
}
