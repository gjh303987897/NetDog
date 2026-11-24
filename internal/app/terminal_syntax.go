package app

import (
	"regexp"

	"github.com/egoist/mygo/ui/editor"
)

// MyGo's built-in Shell lexer handles Bash, Zsh and Fish. Its language list
// does not have a PowerShell lexer, so color the common tokens in a command.
var powerShellLanguage = &editor.Language{
	Name:        "PowerShell",
	LineComment: "#",
	Tokenizer:   editor.TokenizerFunc(tokenizePowerShellCommand),
}

var powerShellTokens = regexp.MustCompile(`(?i)(#.*)|('(?:[^']|'')*'?|"(?:[^"\x60]|\x60.)*"?)|` +
	`(\$\{[^}]*\}?|\$(?:[\p{L}\p{N}_:]+|[?$^]))|` +
	`(\b(?:if|else|elseif|while|foreach|for|in|function|param|return|switch|throw|try|catch|finally|begin|process|end|continue|break|exit)\b)|` +
	`(\b[a-z][a-z0-9]*-[a-z][a-z0-9-]*\b)|(-[\p{L}][\p{L}\p{N}-]*|[|&;=<>]+)`)

func tokenizePowerShellCommand(line string, _ uint64, tokens []editor.Token) ([]editor.Token, uint64) {
	kinds := [...]editor.TokenKind{editor.TokenComment, editor.TokenString, editor.TokenVariable,
		editor.TokenKeyword, editor.TokenFunction, editor.TokenOperator}
	end := 0
	for _, match := range powerShellTokens.FindAllStringSubmatchIndex(line, -1) {
		if match[0] > end {
			tokens = append(tokens, editor.Token{End: match[0], Kind: editor.TokenText})
		}
		for i, kind := range kinds {
			if match[2+2*i] != -1 {
				tokens = append(tokens, editor.Token{End: match[1], Kind: kind})
				break
			}
		}
		end = match[1]
	}
	if end < len(line) {
		tokens = append(tokens, editor.Token{End: len(line), Kind: editor.TokenText})
	}
	return tokens, 0
}
