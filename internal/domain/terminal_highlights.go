package domain

import (
	"errors"
	"regexp"
	"strings"
)

const (
	maxTerminalLogRules = 12
	maxTerminalLogRule  = 256
)

var ErrTerminalLogRules = errors.New("Use up to 12 log rules, one keyword or /regular expression/ per line.")

// CompileTerminalLogRules accepts both literal keywords and slash-delimited Go
// regular expressions. Bound the work for each line of terminal output.
func CompileTerminalLogRules(text string) ([]*regexp.Regexp, error) {
	if len(text) > maxTerminalLogRules*(maxTerminalLogRule+2) {
		return nil, ErrTerminalLogRules
	}
	var rules []*regexp.Regexp
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > maxTerminalLogRule || len(rules) >= maxTerminalLogRules {
			return nil, ErrTerminalLogRules
		}
		pattern := "(?i)" + regexp.QuoteMeta(line)
		if len(line) > 1 && line[0] == '/' && line[len(line)-1] == '/' {
			pattern = line[1 : len(line)-1]
		}
		rule, err := regexp.Compile(pattern)
		if err != nil || rule.MatchString("") {
			return nil, ErrTerminalLogRules
		}
		rules = append(rules, rule)
	}
	return rules, nil
}
