package database

import (
	"encoding/csv"
	"io"
	"strings"
)

// WriteCSV exports the same bounded data presented in the workspace.
func (result Result) WriteCSV(out io.Writer) error {
	writer := csv.NewWriter(out)
	header := make([]string, len(result.Columns))
	for i, name := range result.Columns {
		header[i] = csvText(name)
	}
	if err := writer.Write(header); err != nil {
		return err
	}
	record := make([]string, len(header))
	for _, row := range result.Rows {
		for i, cell := range row {
			switch {
			case cell.Null:
				record[i] = ""
			case cell.Binary:
				record[i] = "[binary: " + cell.Text + " bytes]"
			case cell.Truncated:
				record[i] = csvText(cell.Text) + "…"
			default:
				record[i] = csvText(cell.Text)
			}
		}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

// Spreadsheet applications may interpret cells as formulas on import, even
// when CSV escaping adds double quotes. Preserve numeric values as numbers.
func csvText(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@':
		if _, ok := Numeric(Cell{Text: trimmed}); !ok {
			return "'" + value
		}
	}
	if strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") || strings.HasPrefix(value, "\n") {
		return "'" + value
	}
	return value
}
