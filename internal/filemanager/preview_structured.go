package filemanager

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	PreviewTableRows    = 200
	PreviewTableColumns = 50
	PreviewJSONNodes    = 5000
	PreviewJSONDepth    = 64
	previewPrettyLimit  = 1 << 20
)

// JSONNode preserves object order, duplicate keys and exact numeric values.
// Children and all other published preview data are immutable.
type JSONNode struct {
	Name, Value string
	Kind        string
	Children    []*JSONNode
}

// PreviewTableData includes the first record, so the UI can let the user
// choose whether it is a header without reading the file again.
type PreviewTableData struct {
	Rows             [][]string
	Columns          int
	ColumnsTruncated bool
}

func (p *Preview) parseJSON(lines bool) {
	if p.Truncated && !lines {
		p.Warning = "This JSON is incomplete or exceeds preview limits. Showing original text."
		return
	}
	records := []string{p.Text}
	if lines {
		text := p.Text
		if p.Truncated {
			if i := strings.LastIndexByte(text, '\n'); i >= 0 {
				text = text[:i]
			} else {
				text = ""
			}
		}
		records = strings.Split(text, "\n")
	}
	var roots []*JSONNode
	var pretty bytes.Buffer
	nodes := 0
	for _, record := range records {
		if lines && strings.TrimSpace(record) == "" {
			continue
		}
		if len(roots) == PreviewTableRows {
			p.Truncated = true
			break
		}
		decoder := json.NewDecoder(strings.NewReader(record))
		decoder.UseNumber()
		root, err := readJSONNode(decoder, &nodes, 0)
		if err == nil {
			_, err = decoder.Token()
			if err == io.EOF {
				err = nil
			} else if err == nil {
				err = errors.New("multiple JSON values")
			}
		}
		if err != nil {
			p.Warning = "This JSON is incomplete or exceeds preview limits. Showing original text."
			return
		}
		root.Name = "$"
		if lines {
			root.Name = "[" + strconv.Itoa(len(roots)+1) + "]"
		}
		roots = append(roots, root)
		if pretty.Len() <= previewPrettyLimit {
			if pretty.Len() > 0 {
				pretty.WriteByte('\n')
			}
			_ = json.Indent(&pretty, []byte(record), "", "  ")
		}
	}
	if len(roots) == 0 {
		p.Warning = "This JSON is incomplete or exceeds preview limits. Showing original text."
		return
	}
	p.JSON = roots
	if pretty.Len() <= previewPrettyLimit {
		p.Formatted = pretty.String()
	} else {
		// The tree stays available even if indentation would be excessive.
		p.Formatted = p.Text
		p.Warning = "Formatted text exceeds preview limits. The tree and original text remain available."
	}
}

func readJSONNode(d *json.Decoder, count *int, depth int) (*JSONNode, error) {
	(*count)++
	if *count > PreviewJSONNodes || depth > PreviewJSONDepth {
		return nil, errors.New("JSON preview limit")
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	node := &JSONNode{}
	switch value := token.(type) {
	case json.Delim:
		if value != '{' && value != '[' {
			return nil, errors.New("invalid JSON container")
		}
		node.Kind = "object"
		if value == '[' {
			node.Kind = "array"
		}
		for d.More() {
			name := "[" + strconv.Itoa(len(node.Children)) + "]"
			if value == '{' {
				key, err := d.Token()
				if err != nil {
					return nil, err
				}
				s, ok := key.(string)
				if !ok {
					return nil, errors.New("invalid JSON key")
				}
				encoded, _ := json.Marshal(s)
				name = string(encoded)
			}
			child, err := readJSONNode(d, count, depth+1)
			if err != nil {
				return nil, err
			}
			child.Name = name
			node.Children = append(node.Children, child)
		}
		end, err := d.Token()
		if err != nil || (value == '{' && end != json.Delim('}')) || (value == '[' && end != json.Delim(']')) {
			return nil, errors.New("invalid JSON closing delimiter")
		}
		node.Value = fmt.Sprintf("{%d}", len(node.Children))
		if value == '[' {
			node.Value = fmt.Sprintf("[%d]", len(node.Children))
		}
	case string:
		data, _ := json.Marshal(value)
		node.Kind, node.Value = "string", string(data)
	case json.Number:
		node.Kind, node.Value = "number", value.String()
	case bool:
		node.Kind, node.Value = "boolean", strconv.FormatBool(value)
	case nil:
		node.Kind, node.Value = "null", "null"
	default:
		return nil, errors.New("invalid JSON value")
	}
	return node, nil
}

func (p *Preview) parseTable(tsv bool) {
	reader := csv.NewReader(strings.NewReader(p.Text))
	reader.FieldsPerRecord = -1
	if tsv {
		reader.Comma = '\t'
	}
	table := &PreviewTableData{}
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if p.Truncated {
				break // Keep only complete records from the bounded prefix.
			}
			p.Warning = "This table could not be parsed. Showing original text."
			return
		}
		if p.Truncated && reader.InputOffset() == int64(len(p.Text)) && !strings.HasSuffix(p.Text, "\n") {
			break // The last record may have been cut in an unquoted field.
		}
		if len(table.Rows) == PreviewTableRows {
			p.Truncated = true
			break
		}
		if len(record) > PreviewTableColumns {
			record = record[:PreviewTableColumns]
			table.ColumnsTruncated = true
		}
		table.Columns = max(table.Columns, len(record))
		table.Rows = append(table.Rows, record)
	}
	p.Table = table
}

func isLogFile(name string) bool {
	base := strings.ToLower(path.Base(name))
	switch base {
	case "syslog", "messages", "dmesg", "secure":
		return true
	}
	if strings.HasSuffix(base, ".log") {
		return true
	}
	if i := strings.LastIndex(base, ".log."); i >= 0 {
		_, err := strconv.ParseUint(base[i+5:], 10, 32)
		return err == nil
	}
	return false
}

func (f *FS) logPreviewText(ctx context.Context, name string, size int64, tail bool) (string, bool, error) {
	if !tail || size <= PreviewLimit {
		return f.previewText(ctx, name)
	}
	in, err := f.openContext(ctx, name)
	if err != nil {
		return "", false, err
	}
	defer in.Close()
	stop := context.AfterFunc(ctx, func() { _ = in.Close() })
	defer stop()
	seeker, ok := in.(io.Seeker)
	if !ok {
		return "", false, errors.New("file does not support ranged reads")
	}
	// Include the preceding byte to distinguish a complete first line from
	// a partial line, without reading earlier parts of a remote log.
	if _, err := seeker.Seek(size-PreviewLimit-1, io.SeekStart); err != nil {
		return "", false, err
	}
	data, err := io.ReadAll(io.LimitReader(&contextReader{ctx, in}, PreviewLimit+1))
	if err != nil {
		return "", false, err
	}
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		data = data[i+1:]
	} else if len(data) > 0 {
		data = data[1:]
		for len(data) > 0 && !utf8.RuneStart(data[0]) {
			data = data[1:]
		}
	}
	if !utf8.Valid(data) || bytes.ContainsRune(data, '\x00') {
		return "", false, errors.New("binary log")
	}
	return string(data), true, ctx.Err()
}
