package terminaloutput

import "strings"

// commandWords recognizes a single command line from terminal history. The
// shell has already run it. This lexer never expands or executes anything.
func commandWords(command string) ([]string, bool) {
	var args []string
	var word strings.Builder
	var quote byte
	started := false
	for index := 0; index < len(command); index++ {
		ch := command[index]
		if ch == '\'' && quote != '"' || ch == '"' && quote != '\'' {
			started = true
			if quote == ch {
				quote = 0
			} else {
				quote = ch
			}
			continue
		}
		if ch == '\\' && quote != '\'' {
			if index+1 == len(command) {
				return nil, false
			}
			next := command[index+1]
			if quote == 0 || strings.ContainsRune(`\"$`+"`", rune(next)) {
				word.WriteByte(next)
				index++
				started = true
				continue
			}
		}
		if quote == 0 {
			switch ch {
			case ' ', '\t':
				if started {
					args = append(args, word.String())
					word.Reset()
					started = false
				}
				continue
			case '|', '&', ';', '<', '>', '(', ')', '{', '}':
				return nil, false
			case '#':
				if !started {
					return nil, false
				}
			}
		}
		if quote != '\'' && (ch == '$' || ch == '`') || ch < ' ' && ch != '\t' || ch == 127 {
			return nil, false
		}
		word.WriteByte(ch)
		started = true
	}
	if quote != 0 {
		return nil, false
	}
	if started {
		args = append(args, word.String())
	}
	return args, len(args) > 0
}

type commandOption struct{ name, value string }

// The short alphabet uses ':' to mark options with a required value and '?'
// for options with an optional numeric value. A
// trailing '=' marks long options with a required value and '?' one with an
// optional value (accepted only after '='). Unknown options keep the raw view.
func parseOptions(args []string, short, long string) (options []commandOption, operands []string, ok bool) {
	longNames := strings.Fields(long)
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--":
			return options, append(operands, args[index+1:]...), true
		case strings.HasPrefix(arg, "--"):
			name, value, provided := strings.Cut(arg, "=")
			switch {
			case containsField(longNames, name+"="):
				if !provided {
					index++
					if index == len(args) {
						return nil, nil, false
					}
					value = args[index]
				}
			case containsField(longNames, name+"?"):
			case !provided && containsField(longNames, name):
			default:
				return nil, nil, false
			}
			options = append(options, commandOption{name, value})
		case len(arg) > 1 && arg[0] == '-':
			for offset := 1; offset < len(arg); offset++ {
				letter := arg[offset]
				position := strings.IndexByte(short, letter)
				if position < 0 || letter == ':' || letter == '?' {
					return nil, nil, false
				}
				value := ""
				if position+1 < len(short) && short[position+1] == ':' {
					value = arg[offset+1:]
					if value == "" {
						index++
						if index == len(args) {
							return nil, nil, false
						}
						value = args[index]
					}
					offset = len(arg)
				} else if position+1 < len(short) && short[position+1] == '?' {
					if tail := arg[offset+1:]; signedNumber(tail) {
						value, offset = tail, len(arg)
					} else if tail == "" && index+1 < len(args) && signedNumber(args[index+1]) {
						index++
						value = args[index]
					}
				}
				options = append(options, commandOption{"-" + string(letter), value})
			}
		default:
			operands = append(operands, arg)
		}
	}
	return options, operands, true
}

func signedNumber(text string) bool {
	return unsigned(strings.TrimPrefix(strings.TrimPrefix(text, "-"), "+"))
}

func hasOption(options []commandOption, names ...string) bool {
	for _, option := range options {
		for _, name := range names {
			if option.name == name {
				return true
			}
		}
	}
	return false
}

func optionValue(options []commandOption, names ...string) string {
	for index := len(options) - 1; index >= 0; index-- {
		for _, name := range names {
			if options[index].name == name {
				return options[index].value
			}
		}
	}
	return ""
}

func readableOutput(output string) bool {
	return !strings.ContainsFunc(output, func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\n' || r == 127
	})
}
