package app

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"netcatty/internal/filemanager"
)

// Cache buffers and native view state by immutable preview identity. Nothing
// here reads a file, reparses JSON, or allocates a new editor on every frame.
type filePreviewState struct {
	path         string
	wrap         bool
	mode         int
	original     bool
	header       bool
	code         *editor.State
	formatted    *editor.State
	json         ui.OutlineState[*filemanager.JSONNode]
	jsonSelected int
	table        ui.ListState
	columns      []ui.TableColumn
	columnLocale string
	columnHeader bool
}

func previewEditor(text string, language *editor.Language) *editor.State {
	buffer := editor.NewBuffer(text)
	buffer.SetLanguage(language)
	return &editor.State{Buffer: buffer, ReadOnly: true, SoftWrap: true, NoScrollPastEnd: true, NoActiveLine: true}
}

func (st *filePreviewState) load(p *filemanager.Preview) {
	if p == nil || p.Kind == filemanager.PreviewLoading {
		return
	}
	if st.path != p.Path {
		*st = filePreviewState{path: p.Path, wrap: true, header: true}
	}
	st.columns, st.table = nil, ui.ListState{}
	st.json = ui.OutlineState[*filemanager.JSONNode]{}
	st.jsonSelected = 0
	st.json.List.Selected = &st.jsonSelected
	st.code, st.formatted = nil, nil
	switch p.Kind {
	case filemanager.PreviewText, filemanager.PreviewJSON, filemanager.PreviewJSONLines, filemanager.PreviewLog, filemanager.PreviewTable:
		language := previewLanguage(p.Path, p.Text)
		if p.Kind == filemanager.PreviewLog {
			language = previewLogLanguage
		} else if p.Kind == filemanager.PreviewJSON || p.Kind == filemanager.PreviewJSONLines {
			language = editor.LanguageNamed("json")
		}
		st.code = previewEditor(p.Text, language)
		if len(p.JSON) > 0 {
			st.formatted = previewEditor(p.Formatted, editor.LanguageNamed("json"))
			for _, root := range p.JSON {
				st.json.Open.Add(root)
			}
		}
	}
}

func previewLanguage(name, text string) *editor.Language {
	normalized := strings.ReplaceAll(name, "\\", "/")
	base := strings.ToLower(path.Base(normalized))
	switch {
	case base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env"):
		return editor.LanguageNamed("shell")
	case strings.HasPrefix(base, "dockerfile.") || strings.HasPrefix(base, "containerfile."):
		return editor.LanguageNamed("dockerfile")
	case base == "ssh_config" || base == "sshd_config" || base == "nginx.conf" || strings.HasSuffix(base, ".conf"):
		return previewConfigLanguage
	case strings.Contains(normalized, "/nginx/") || (base == "config" && strings.Contains(normalized, "/.ssh/")):
		return previewConfigLanguage
	}
	return editor.LanguageForText(name, text)
}

var (
	previewConfigTokens   = regexp.MustCompile(`#[^\n]*|"(?:\\.|[^"\\])*"|'[^']*'|\$[A-Za-z_][A-Za-z0-9_]*|[A-Za-z_][A-Za-z0-9_.-]*|[0-9]+(?:\.[0-9]+)*|[{}[\]=:;]`)
	previewLogTokens      = regexp.MustCompile(`(?i)\b(?:error|err|fatal|panic|critical|warn|warning|info|notice|debug|trace)\b|\b[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9:.]+(?:Z|[+-][0-9:]+)?`)
	previewConfigLanguage = &editor.Language{Name: "Configuration", Tokenizer: editor.TokenizerFunc(func(line string, _ uint64, tokens []editor.Token) ([]editor.Token, uint64) {
		start := len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
		for _, match := range previewConfigTokens.FindAllStringIndex(line, -1) {
			from, end := match[0], match[1]
			if from > 0 && (len(tokens) == 0 || tokens[len(tokens)-1].End < from) {
				tokens = append(tokens, editor.Token{End: from, Kind: editor.TokenText})
			}
			word := line[from:end]
			kind := editor.TokenText
			switch {
			case word[0] == '#':
				kind = editor.TokenComment
			case word[0] == '"' || word[0] == '\'':
				kind = editor.TokenString
			case word[0] == '$':
				kind = editor.TokenVariable
			case word[0] >= '0' && word[0] <= '9':
				kind = editor.TokenNumber
			case strings.ContainsAny(word[:1], "{}[]=:;"):
				kind = editor.TokenPunctuation
			case from == start:
				kind = editor.TokenProperty
			case word == "on" || word == "off" || word == "true" || word == "false":
				kind = editor.TokenConstant
			}
			tokens = append(tokens, editor.Token{End: end, Kind: kind})
		}
		return tokens, 0
	})}
	previewLogLanguage = &editor.Language{Name: "Log", Tokenizer: editor.TokenizerFunc(func(line string, _ uint64, tokens []editor.Token) ([]editor.Token, uint64) {
		for _, match := range previewLogTokens.FindAllStringIndex(line, -1) {
			if match[0] > 0 && (len(tokens) == 0 || tokens[len(tokens)-1].End < match[0]) {
				tokens = append(tokens, editor.Token{End: match[0], Kind: editor.TokenText})
			}
			kind := editor.TokenComment
			switch strings.ToLower(line[match[0]:match[1]]) {
			case "error", "err", "fatal", "panic", "critical":
				kind = editor.TokenInvalid
			case "warn", "warning":
				kind = editor.TokenType
			case "info", "notice":
				kind = editor.TokenFunction
			default:
				if line[match[0]] >= '0' && line[match[0]] <= '9' {
					kind = editor.TokenMeta
				}
			}
			tokens = append(tokens, editor.Token{End: match[1], Kind: kind})
		}
		return tokens, 0
	})}
)

func (a *App) filePreviewControls(c *ui.Context, pane *fileManagerPane, p *filemanager.Preview) {
	st := &pane.previewUI
	if len(p.JSON) > 0 {
		ui.Segmented(c.Key("json-preview-mode"), &st.mode, a.T("Tree"), a.T("Formatted"), a.T("Original text")).
			FillWidth().MinWidth(0).Label(a.T("JSON preview mode"))
	}
	if p.Kind == filemanager.PreviewTable && p.Table != nil {
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			ui.Toggle(c, &st.original, a.T("Original text"))
			if !st.original {
				ui.Checkbox(c, &st.header, a.T("First row is a header"))
			}
		})
	}
	if p.Kind == filemanager.PreviewLog && p.Format != "gzip" {
		mode := 0
		if p.Tail {
			mode = 1
		}
		if ui.Segmented(c.Key("log-preview-position"), &mode, a.T("Beginning"), a.T("End")).
			FillWidth().Label(a.T("Log preview position")).Changed() {
			pane.session.SetLogPreviewTail(mode == 1)
		}
	}
	if st.code != nil && (p.Kind == filemanager.PreviewLog ||
		(len(p.JSON) > 0 && st.mode != 0) || (p.Kind == filemanager.PreviewTable && (st.original || p.Table == nil)) ||
		(p.Kind == filemanager.PreviewText && st.code.Buffer.Language() != nil) ||
		((p.Kind == filemanager.PreviewJSON || p.Kind == filemanager.PreviewJSONLines) && len(p.JSON) == 0)) {
		ui.Checkbox(c, &st.wrap, a.T("Wrap lines"))
	}
}

// Limit the single-line representations of untrusted cells and JSON values;
// their full bounded source remains selectable in the original text view.
func previewCell(value string) string {
	var out strings.Builder
	count := 0
	for _, r := range value {
		if count >= 512 {
			out.WriteRune('…')
			break
		}
		if r == '\n' || r == '\r' {
			r = '↵'
		} else if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			r = ' '
		}
		out.WriteRune(r)
		count++
	}
	return out.String()
}

func (a *App) filePreviewEditor(c *ui.Context, p *filemanager.Preview, st *filePreviewState, formatted bool) {
	view := st.code
	if formatted && st.formatted != nil {
		view = st.formatted
	}
	view.SoftWrap = st.wrap
	view.Label = a.T("Text preview of %s", p.Name)
	view.Placeholder = a.T("Nothing to preview.")
	editor.View(c.Key("file-preview-editor-"+p.Path+"-"+strconv.FormatBool(formatted)), view).
		Grow(1).FillWidth().MinWidth(0).MinHeight(0)
}

func (a *App) filePreviewJSON(c *ui.Context, p *filemanager.Preview, st *filePreviewState) {
	if len(p.JSON) == 0 || st.mode != 0 {
		a.filePreviewEditor(c, p, st, st.mode == 1)
		return
	}
	ui.Outline(c.Key("file-preview-json-"+p.Path), &st.json, p.JSON,
		func(node *filemanager.JSONNode) []*filemanager.JSONNode { return node.Children },
		func(node *filemanager.JSONNode) {
			ui.Text(c, previewCell(node.Name)+": "+previewCell(node.Value)).SingleLine().
				TextColor(c.Theme().Text).Tooltip(previewCell(node.Name))
		}).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Label(a.T("JSON structure"))
}

func (a *App) filePreviewTable(c *ui.Context, p *filemanager.Preview, st *filePreviewState) {
	if st.original || p.Table == nil {
		a.filePreviewEditor(c, p, st, false)
		return
	}
	data := p.Table
	if st.columns == nil || st.columnHeader != st.header || st.columnLocale != a.Locale() {
		st.columnHeader, st.columnLocale = st.header, a.Locale()
		st.columns = []ui.TableColumn{{ID: "row", Title: "#", Width: 48, Fixed: true, RowHeader: true}}
		for i := range data.Columns {
			title := a.T("Column %d", i+1)
			if st.header && len(data.Rows) > 0 && i < len(data.Rows[0]) && data.Rows[0][i] != "" {
				title = previewCell(data.Rows[0][i])
			}
			st.columns = append(st.columns, ui.TableColumn{
				ID: strconv.Itoa(i), Title: title, Width: 160, MinWidth: 70, MaxWidth: 600,
			})
		}
	}
	rows := data.Rows
	if st.header && len(rows) > 0 {
		rows = rows[1:]
	}
	ui.Table(c.Key("file-preview-table-"+p.Path), &st.table, st.columns, len(rows), func(row, col int) {
		value := strconv.Itoa(row + 1)
		if col > 0 {
			value = ""
			if col-1 < len(rows[row]) {
				value = previewCell(rows[row][col-1])
			}
		}
		ui.Text(c, value).SingleLine().Tooltip(value)
	}).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Label(a.T("Table preview"))
	if data.ColumnsTruncated {
		ui.Text(c, a.T("Only the first 50 columns are shown.")).Padding(10).FontSize(11).TextColor(c.Theme().TextMuted)
	}
}

func (a *App) filePreviewArchive(c *ui.Context, p *filemanager.Preview, st *filePreviewState) {
	columns := []ui.TableColumn{
		{ID: "name", Title: a.T("Name"), Width: 300, MinWidth: 120},
		{ID: "kind", Title: a.T("Type"), Width: 90},
		{ID: "size", Title: a.T("Size"), Width: 120},
	}
	ui.Table(c.Key("file-preview-archive-"+p.Path), &st.table, columns, len(p.Archive), func(row, col int) {
		entry := p.Archive[row]
		value := previewCell(entry.Name)
		switch col {
		case 0:
			if entry.Kind == "directory" && !strings.HasSuffix(value, "/") {
				value += "/"
			}
		case 1:
			switch entry.Kind {
			case "directory":
				value = a.T("Directory")
			case "link":
				value = a.T("Link")
			case "special":
				value = a.T("Special file")
			default:
				value = a.T("File")
			}
		case 2:
			value = strconv.FormatUint(entry.Size, 10) + " B"
		}
		ui.Text(c, value).SingleLine().Tooltip(value)
	}).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Label(a.T("Archive contents"))
}
