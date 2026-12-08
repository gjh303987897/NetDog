package filemanager

import (
	"strings"

	"netdog/internal/domain"
)

// FileAction describes a touch action on the current directory. The session
// resolves paths against its own listing so old rows cannot retarget a job.
type FileAction uint8

const (
	OpenEntry FileAction = iota
	SelectEntry
	ParentDirectory
	ReloadDirectory
	UploadFiles
	DownloadEntry
	ActivateEntry
	ToggleEntry
	ClearSelection
	CopyEntries
	CutEntries
	PasteEntries
	RenameEntry
	CreateDirectory
	DeleteEntries
	GoToDirectory
	FilterEntries
	ToggleHidden
	SortByName
	SortBySize
	SortByModified
	DownloadSelection
	SubmitPrompt
	CancelPrompt
)

type fileAction struct {
	kind FileAction
	path string
}

func (s *Session) Act(action FileAction, path string) {
	select {
	case s.actions <- fileAction{kind: action, path: path}:
	case <-s.done:
	default:
	}
}

func (s *Session) handleFileAction(m *model, action fileAction) {
	if m.fs == nil {
		return
	}
	if m.Busy {
		if m.Navigating {
			switch action.kind {
			case ParentDirectory:
				m.nextNavigation = &action
			case OpenEntry:
				for _, entry := range m.Entries {
					if entry.Path == action.path && entry.Mode.IsDir() {
						m.nextNavigation = &action
						break
					}
				}
			}
		}
		return
	}
	if m.Prompt != "" {
		switch action.kind {
		case SubmitPrompt:
			if len(action.path) <= 4096 && !strings.ContainsRune(action.path, 0) {
				m.Input = action.path
				s.inputChanged(m)
				s.submit(m)
				s.requestPreview(m)
			}
		case CancelPrompt:
			s.key(m, "escape")
		}
		return
	}
	m.pending, m.help = "", false
	switch action.kind {
	case ParentDirectory:
		s.navigate(m, m.fs.Parent(m.Path), m.Path)
	case ReloadDirectory:
		s.reload(m)
	case UploadFiles:
		s.transfer(m, true)
	case DownloadSelection:
		s.transfer(m, false)
	case ClearSelection:
		s.key(m, "u")
	case CopyEntries:
		s.key(m, "y")
	case CutEntries:
		s.key(m, "d")
	case PasteEntries:
		s.key(m, "p")
	case RenameEntry:
		s.key(m, "r")
	case CreateDirectory:
		s.key(m, "a")
	case DeleteEntries:
		s.key(m, "D")
	case GoToDirectory:
		s.key(m, ":")
	case FilterEntries:
		s.key(m, "/")
	case ToggleHidden:
		s.key(m, ".")
	case SortByName, SortBySize, SortByModified:
		entry, _ := s.current(m)
		m.Sort = domain.FileSort(action.kind - SortByName)
		s.filter(m, entry.Path)
	case OpenEntry, SelectEntry, DownloadEntry, ActivateEntry, ToggleEntry:
		for i, entry := range m.Entries {
			if entry.Path != action.path {
				continue
			}
			m.Cursor = i
			switch action.kind {
			case OpenEntry:
				if entry.Mode.IsDir() {
					s.open(m)
				}
			case SelectEntry:
				s.requestPreview(m)
			case ToggleEntry:
				s.key(m, " ")
			case ActivateEntry:
				s.open(m)
			case DownloadEntry:
				if !entry.Mode.IsDir() {
					s.transfer(m, false)
				}
			}
			return
		}
	}
}
