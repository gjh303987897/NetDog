package filemanager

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
	if m.fs == nil || m.Busy {
		return
	}
	switch action.kind {
	case ParentDirectory:
		s.navigate(m, m.fs.Parent(m.Path), m.Path)
	case ReloadDirectory:
		s.reload(m)
	case UploadFiles:
		s.transfer(m, true)
	case OpenEntry, SelectEntry, DownloadEntry:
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
			case DownloadEntry:
				if !entry.Mode.IsDir() {
					s.transfer(m, false)
				}
			}
			return
		}
	}
}
