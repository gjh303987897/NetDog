package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestTerminalLogRulesTreatKeywordsAsLiteral(t *testing.T) {
	rules, err := CompileTerminalLogRules(" \n  Retry [A+B]\r\n /HTTP [45][0-9]{2}/ \n ")
	if err != nil || len(rules) != 2 {
		t.Fatalf("compiled %d rules: %v", len(rules), err)
	}
	if !rules[0].MatchString("retry [a+b]") || rules[0].MatchString("retry a") {
		t.Fatal("keyword should be literal and case insensitive")
	}
	if !rules[1].MatchString("proxy: HTTP 503") || rules[1].MatchString("HTTP 200") {
		t.Fatal("slash-delimited rule should be a regular expression")
	}
}

func TestTerminalLogRulesValidation(t *testing.T) {
	for _, text := range []string{"/[/", "/a*/", "//", strings.Repeat("ok\n", 13), strings.Repeat("a", 257)} {
		if _, err := CompileTerminalLogRules(text); !errors.Is(err, ErrTerminalLogRules) {
			t.Errorf("invalid rules %q returned %v", text, err)
		}
	}
}
