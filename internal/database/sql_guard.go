package database

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"netcatty/internal/domain"
)

// The scanner limits the console to one SELECT or WITH statement. Database
// permissions and the native read-only controls still apply to that statement.
func readStatement(engine domain.DatabaseEngine, text string) bool {
	if len(text) > 128<<10 || strings.ContainsRune(text, 0) || !utf8.ValidString(text) {
		return false
	}
	postgres := engine == domain.PostgreSQL
	mysql := engine == domain.MySQL || engine == domain.MariaDB
	started, ended := false, false
	for i := 0; i < len(text); {
		if strings.ContainsRune(" \t\n\r\f\v", rune(text[i])) {
			i++
			continue
		}
		if strings.HasPrefix(text[i:], "--") && (!mysql || (i+2 < len(text) && text[i+2] <= ' ')) || mysql && text[i] == '#' {
			end := strings.IndexByte(text[i:], '\n')
			if end < 0 {
				break
			}
			i += end + 1
			continue
		}
		if strings.HasPrefix(text[i:], "/*") {
			if mysql && (strings.HasPrefix(text[i:], "/*!") || strings.HasPrefix(strings.ToUpper(text[i:min(i+4, len(text))]), "/*M!")) {
				return false
			}
			end := blockCommentEnd(text, i+2, postgres)
			if end < 0 {
				return false
			}
			i = end
			continue
		}
		if ended {
			return false
		}
		if text[i] == ';' {
			if !started {
				return false
			}
			ended = true
			i++
			continue
		}
		r, _ := utf8.DecodeRuneInString(text[i:])
		if r == '_' || unicode.IsLetter(r) || r >= utf8.RuneSelf {
			end := identifierEnd(text, i, true)
			token := strings.ToUpper(text[i:end])
			if !started {
				if token != "SELECT" && token != "WITH" {
					return false
				}
				started = true
			}
			// SELECT INTO can write files in MySQL. DML and locking clauses can also
			// follow WITH, including operations on temporary tables on some engines.
			switch token {
			case "INTO", "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE", "CALL", "SET", "LOCK", "UNLOCK":
				return false
			}
			if postgres && token == "E" && end < len(text) && text[end] == '\'' {
				end = quotedEnd(text, end, '\'', true, false)
				if end < 0 {
					return false
				}
			}
			i = end
			continue
		}
		if !started {
			return false
		}
		if postgres && text[i] == '$' {
			end := identifierEnd(text, i+1, false)
			if end < len(text) && text[end] == '$' {
				tag := text[i : end+1]
				close := strings.Index(text[end+1:], tag)
				if close < 0 {
					return false
				}
				i = end + 1 + close + len(tag)
				continue
			}
		}
		if text[i] == '\'' || text[i] == '"' || (mysql || engine == domain.SQLite) && text[i] == '`' || engine == domain.SQLite && text[i] == '[' {
			delimiter := text[i]
			if delimiter == '[' {
				delimiter = ']'
			}
			i = quotedEnd(text, i, delimiter, false, mysql && delimiter != '`')
			if i < 0 {
				return false
			}
			continue
		}
		i++
	}
	return started
}

func identifierEnd(s string, i int, dollar bool) int {
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !(r == '_' || dollar && r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) || r >= utf8.RuneSelf) {
			break
		}
		i += n
	}
	return i
}

func quotedEnd(text string, i int, delimiter byte, escape, rejectBackslash bool) int {
	for i++; i < len(text); i++ {
		if text[i] == '\\' {
			if rejectBackslash {
				return -1
			}
			if escape {
				i++
				continue
			}
		}
		if text[i] == delimiter {
			if delimiter != ']' && i+1 < len(text) && text[i+1] == delimiter {
				i++
				continue
			}
			return i + 1
		}
	}
	return -1
}

func blockCommentEnd(text string, i int, nested bool) int {
	for depth := 1; i+1 < len(text); i++ {
		switch text[i : i+2] {
		case "/*":
			if nested {
				depth++
				i++
			}
		case "*/":
			depth--
			if depth == 0 {
				return i + 2
			}
			i++
		}
	}
	return -1
}
