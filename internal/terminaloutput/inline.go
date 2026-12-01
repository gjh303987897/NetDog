package terminaloutput

import "strings"

// ScreenRow is a physical row in the terminal, identified by its emulator.
// A wrapped row continues into the next row without a hard newline.
type ScreenRow struct {
	ID      any // a comparable emulator row identity
	Text    string
	Wrapped bool
}

const MaxScreenRows = 512

// ScreenHistory joins physical rows for the command parsers and remembers
// their byte positions so only a command's output can be decorated.
func ScreenHistory(rows []ScreenRow) (string, []int) {
	var text strings.Builder
	offsets := make([]int, len(rows))
	for i, row := range rows {
		offsets[i] = text.Len()
		text.WriteString(row.Text)
		if !row.Wrapped || i == len(rows)-1 {
			text.WriteByte('\n')
		}
	}
	return text.String(), offsets
}

// OutputRange describes the bytes occupied by the completed command's
// output in an already plain-text snapshot. It excludes both prompts.
func OutputRange(snapshot string) (start, end int) {
	_, output, ok := CompletedTerminalCommand(snapshot)
	if !ok || output == "" {
		return 0, 0
	}
	end = strings.LastIndexByte(strings.TrimSuffix(snapshot, "\n"), '\n')
	return end - len(output), end
}
