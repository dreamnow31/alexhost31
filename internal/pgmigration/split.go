package pgmigration

import (
	"errors"
	"strings"
)

// Split separates PostgreSQL migration statements without splitting semicolons
// inside quoted strings, identifiers, comments, or dollar-quoted function bodies.
func Split(source string) ([]string, error) {
	var statements []string
	var current strings.Builder
	var dollarQuote string
	var inSingleQuote, inEscapeString, inDoubleQuote, inLineComment, inBlockComment bool

	for i := 0; i < len(source); i++ {
		ch := source[i]
		next := byte(0)
		if i+1 < len(source) {
			next = source[i+1]
		}

		if inLineComment {
			if ch == '\n' {
				inLineComment = false
				current.WriteByte(ch)
			}
			continue
		}
		if inBlockComment {
			if ch == '*' && next == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if dollarQuote != "" {
			if strings.HasPrefix(source[i:], dollarQuote) {
				current.WriteString(dollarQuote)
				i += len(dollarQuote) - 1
				dollarQuote = ""
				continue
			}
			current.WriteByte(ch)
			continue
		}
		if inSingleQuote {
			current.WriteByte(ch)
			if inEscapeString && ch == '\\' && i+1 < len(source) {
				current.WriteByte(source[i+1])
				i++
				continue
			}
			if ch == '\'' {
				if next == '\'' {
					current.WriteByte(next)
					i++
				} else {
					inSingleQuote = false
					inEscapeString = false
				}
			}
			continue
		}
		if inDoubleQuote {
			current.WriteByte(ch)
			if ch == '"' {
				if next == '"' {
					current.WriteByte(next)
					i++
				} else {
					inDoubleQuote = false
				}
			}
			continue
		}

		if ch == '-' && next == '-' {
			inLineComment = true
			i++
			continue
		}
		if ch == '/' && next == '*' {
			inBlockComment = true
			i++
			continue
		}
		if ch == '\'' {
			inSingleQuote = true
			inEscapeString = i > 0 && (source[i-1] == 'E' || source[i-1] == 'e') && (i < 2 || !isIdentifierChar(source[i-2]))
			current.WriteByte(ch)
			continue
		}
		if ch == '"' {
			inDoubleQuote = true
			current.WriteByte(ch)
			continue
		}
		if ch == '$' {
			if delimiter := dollarQuoteDelimiter(source, i); delimiter != "" {
				dollarQuote = delimiter
				current.WriteString(delimiter)
				i += len(delimiter) - 1
				continue
			}
		}
		if ch == ';' {
			if statement := strings.TrimSpace(current.String()); statement != "" {
				statements = append(statements, statement)
			}
			current.Reset()
			continue
		}
		current.WriteByte(ch)
	}

	if inSingleQuote || inDoubleQuote || inBlockComment || dollarQuote != "" {
		return nil, errors.New("migration contains an unterminated SQL quote or comment")
	}
	if statement := strings.TrimSpace(current.String()); statement != "" {
		statements = append(statements, statement)
	}
	if len(statements) == 0 {
		return nil, errors.New("migration contains no SQL statements")
	}
	return statements, nil
}

func dollarQuoteDelimiter(source string, start int) string {
	if start >= len(source) || source[start] != '$' || start > 0 && isIdentifierChar(source[start-1]) {
		return ""
	}
	relativeEnd := strings.IndexByte(source[start+1:], '$')
	if relativeEnd < 0 {
		return ""
	}
	tag := source[start+1 : start+1+relativeEnd]
	for i := 0; i < len(tag); i++ {
		ch := tag[i]
		if !(ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || i > 0 && ch >= '0' && ch <= '9') {
			return ""
		}
	}
	return "$" + tag + "$"
}

func isIdentifierChar(ch byte) bool {
	return ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9'
}
