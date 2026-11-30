// Package terminaloutput recognizes supported commands in bounded terminal snapshots.
package terminaloutput

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"netdog/internal/i18n"
)

const MaxSnapshot = 64 << 10

func snapshotToken(snapshot string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(snapshot))) }

// CompletedTerminalCommand reads the latest command only. The snapshot is
// terminal history, with soft-wrapped rows already joined by the host.
func CompletedTerminalCommand(snapshot string) (command, output string, ok bool) {
	if len(snapshot) > MaxSnapshot || !utf8.ValidString(snapshot) {
		return "", "", false
	}
	text := strings.TrimSuffix(TerminalText(snapshot), "\n")
	before, prompt, found := cutLastLine(text)
	if !found {
		return "", "", false
	}
	marker := strings.TrimRight(prompt, " \t")
	last, _ := utf8.DecodeLastRuneInString(marker)
	if marker == prompt || !strings.ContainsRune("$#>%❯➜", last) {
		return "", "", false
	}
	for end := len(before); end >= 0; {
		previous, line, more := cutLastLine(before[:end])
		if command, yes := strings.CutPrefix(line, prompt); yes {
			command = strings.TrimSpace(command)
			start := end + 1
			if start > len(before) {
				start = len(before)
			}
			return command, before[start:], command != ""
		}
		if !more {
			break
		}
		end = len(previous)
	}
	return "", "", false
}

// TerminalText strips styles and terminal metadata while preserving whitespace.
func TerminalText(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\x1b':
			if i+1 >= len(text) {
				continue
			}
			i++
			switch text[i] {
			case '[':
				for i+1 < len(text) {
					i++
					if text[i] >= '@' && text[i] <= '~' {
						break
					}
				}
			case ']':
				for i+1 < len(text) {
					i++
					if text[i] == '\a' {
						break
					}
					if text[i] == '\x1b' && i+1 < len(text) && text[i+1] == '\\' {
						i++
						break
					}
				}
			}
		case '\r', '\a':
		default:
			out.WriteByte(text[i])
		}
	}
	return out.String()
}

func cutLastLine(text string) (string, string, bool) {
	i := strings.LastIndexByte(text, '\n')
	if i < 0 {
		return "", text, false
	}
	return text[:i], text[i+1:], true
}

// Tail returns at most limit bytes without starting in a partial UTF-8 rune.
func Tail(data []byte, limit int) []byte {
	if len(data) > limit {
		data = data[len(data)-limit:]
	}
	for len(data) > 0 && !utf8.RuneStart(data[0]) {
		data = data[1:]
	}
	return data
}

// Lens is the summary of a completed command.
type Lens struct {
	Command, Title, Token string
	Rows                  []i18n.Message
	Compose               *ComposePSResult
	Directory             *DirectoryListing
	Filesystems           *FilesystemUsage
	Report                *CommandReport
}

const FFmpegCommand = "ffmpeg"

// FormattedCommands returns the preference keys and display names of the
// built-in formatters. Aliases and options share the same key.
func FormattedCommands() []string {
	commands := []string{FFmpegCommand, "git status", "git diff", "git log", "docker ps", "docker compose ps", "ls", "df"}
	commands = slices.AppendSeq(commands, maps.Keys(reportParsers))
	slices.Sort(commands)
	return commands
}

func InspectLens(snapshot string) *Lens {
	command, output, ok := CompletedTerminalCommand(snapshot)
	if !ok || !readableOutput(output) {
		return nil
	}
	args, ok := commandWords(command)
	if !ok {
		return nil
	}
	result := Lens{Command: args[0], Title: command}
	switch args[0] {
	case "git":
		if len(args) >= 2 {
			result.Command = "git " + args[1]
			if args[1] == "status" {
				result.Title, result.Rows = result.Command, gitStatus(args[1:], output)
			} else {
				result.Report = inspectGitReport(args[1], args[2:], output)
			}
		}
	case "docker":
		if len(args) < 2 {
			return nil
		}
		if args[1] == "compose" {
			result.Command, result.Compose = "docker compose ps", dockerComposePS(args[1:], output)
		} else {
			result.Command, result.Title = "docker ps", "docker ps"
			result.Rows = dockerPS(args[1:], output)
		}
	case "ls":
		result.Directory = inspectLS(args[1:], output)
	case "df":
		result.Filesystems = inspectDF(args[1:], output)
	default:
		switch args[0] {
		case "ping6":
			result.Command = "ping"
		case "curl":
			result.Command = "curl -I"
		}
		if parse := reportParsers[result.Command]; parse != nil && !commandError(args[0], output) {
			result.Report = parse(args[1:], output)
		}
	}
	if len(result.Rows) == 0 && result.Compose == nil && result.Directory == nil && result.Filesystems == nil && result.Report == nil {
		return nil
	}
	result.Token = snapshotToken(snapshot)
	return &result
}
