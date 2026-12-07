package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// sqlc reports sqlc.narg inside a cast as an unnamed parameter, so nullability
// alone decides between sqlc.arg and sqlc.narg.
type queryParam struct {
	number     int
	columnName string
	notNull    bool
}

type paramName struct {
	name     string
	nullable bool
}

func assignParamNames(params []queryParam) (map[int]paramName, error) {
	params = slices.Clone(params)
	slices.SortFunc(params, func(a, b queryParam) int { return cmp.Compare(a.number, b.number) })

	names := make(map[int]paramName, len(params))
	used := make(map[string]bool, len(params))
	for _, param := range params {
		base := param.columnName
		if strings.HasPrefix(base, "page_") {
			return nil, fmt.Errorf("parameter $%d name %q uses reserved prefix page_", param.number, base)
		}
		if base == "" {
			base = "arg_" + strconv.Itoa(param.number)
		}
		name := base
		for suffix := 2; used[name]; suffix++ {
			name = base + "_" + strconv.Itoa(suffix)
		}
		used[name] = true
		names[param.number] = paramName{name: name, nullable: !param.notNull}
	}
	return names, nil
}

var bareParamName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

func rewriteParams(text string, names map[int]paramName) (string, error) {
	text = strings.TrimSpace(text)
	scanner := sqlScanner{text: text}
	var result strings.Builder
	written := 0
	end := len(text)
	for {
		token, err := scanner.next()
		if err != nil {
			return "", err
		}
		switch token.kind {
		case tokenEnd:
			result.WriteString(text[written:end])
			return strings.TrimSpace(result.String()), nil
		case ';':
			if token.end == len(text) {
				end = token.start
			}
		case tokenParam:
			placeholder := text[token.start:token.end]
			number, err := strconv.Atoi(placeholder[1:])
			if err != nil {
				return "", fmt.Errorf("invalid parameter %s: %w", placeholder, err)
			}
			param, ok := names[number]
			if !ok {
				return "", fmt.Errorf("no name for parameter %s", placeholder)
			}
			result.WriteString(text[written:token.start])
			if param.nullable {
				result.WriteString("sqlc.narg(")
			} else {
				result.WriteString("sqlc.arg(")
			}
			if bareParamName.MatchString(param.name) {
				result.WriteString(param.name)
			} else {
				result.WriteByte('\'')
				result.WriteString(strings.ReplaceAll(param.name, "'", "''"))
				result.WriteByte('\'')
			}
			result.WriteByte(')')
			written = token.end
		}
	}
}

func topLevelClause(text string) (string, bool, error) {
	scanner := sqlScanner{text: text}
	var clause string
	var depth int
	var afterOrder bool
	for {
		token, err := scanner.next()
		if err != nil {
			return "", false, err
		}
		switch token.kind {
		case tokenEnd:
			return clause, clause != "", nil
		case '(':
			depth++
		case ')':
			depth--
		}
		if token.kind != tokenWord || depth != 0 || clause != "" {
			afterOrder = false
			continue
		}

		word := text[token.start:token.end]
		switch {
		case afterOrder && isKeyword(word, "BY"):
			clause = "ORDER BY"
		case isKeyword(word, "LIMIT"):
			clause = "LIMIT"
		case isKeyword(word, "OFFSET"):
			clause = "OFFSET"
		case isKeyword(word, "FETCH"):
			clause = "FETCH"
		}
		afterOrder = isKeyword(word, "ORDER")
	}
}

func splitWith(text string) (with, body string, err error) {
	scanner := sqlScanner{text: text}
	token, err := scanner.next()
	if err != nil {
		return "", "", err
	}
	if token.kind != tokenWord || !isKeyword(text[token.start:token.end], "WITH") {
		return "", text, nil
	}

	var depth int
	for {
		token, err := scanner.next()
		if err != nil {
			return "", "", err
		}
		switch token.kind {
		case tokenEnd:
			return "", "", fmt.Errorf("base query WITH clause has no SELECT, VALUES, or TABLE body")
		case '(':
			depth++
		case ')':
			depth--
		case tokenWord:
			word := text[token.start:token.end]
			if depth == 0 && (isKeyword(word, "SELECT") || isKeyword(word, "VALUES") || isKeyword(word, "TABLE")) {
				return strings.TrimSpace(text[:token.start]), text[token.start:], nil
			}
		}
	}
}

func isKeyword(word, keyword string) bool {
	return len(word) == len(keyword) && strings.EqualFold(word, keyword)
}

const (
	tokenEnd byte = iota
	tokenOther
	tokenWord
	tokenParam
)

type sqlToken struct {
	kind       byte
	start, end int
}

type sqlScanner struct {
	text string
	pos  int
}

func (s *sqlScanner) next() (sqlToken, error) {
	for s.pos < len(s.text) {
		start := s.pos
		rest := s.text[start:]
		kind := tokenOther
		var err error
		switch c := rest[0]; {
		case strings.ContainsRune(" \t\r\n\f\v", rune(c)):
			s.pos++
			continue
		case strings.HasPrefix(rest, "--"):
			s.pos += len(rest)
			if end := strings.IndexAny(rest, "\r\n"); end >= 0 {
				s.pos = start + end
			}
			continue
		case strings.HasPrefix(rest, "/*"):
			if err := s.skipBlockComment(); err != nil {
				return sqlToken{}, err
			}
			continue
		case c == '\'' || c == '"':
			err = s.skipQuoted(c, false)
		case (c == 'E' || c == 'e') && len(rest) > 1 && rest[1] == '\'':
			s.pos++
			err = s.skipQuoted('\'', true)
		case c == '$':
			s.pos++
			for s.pos < len(s.text) && isDigit(s.text[s.pos]) {
				s.pos++
			}
			if s.pos > start+1 {
				kind = tokenParam
			} else if delimiter := dollarDelimiter(rest); delimiter != "" {
				end := strings.Index(rest[len(delimiter):], delimiter)
				if end < 0 {
					return sqlToken{}, fmt.Errorf("unterminated dollar-quoted string at byte %d", start)
				}
				s.pos = start + 2*len(delimiter) + end
			}
		case isIdentStart(c) || c >= 0x80:
			kind = tokenWord
			s.pos++
			for s.pos < len(s.text) {
				c := s.text[s.pos]
				if !(isIdentStart(c) || isDigit(c) || c == '$' || c >= 0x80) {
					break
				}
				s.pos++
			}
		case c == '(' || c == ')' || c == ';':
			kind = c
			s.pos++
		default:
			s.pos++
		}
		if err != nil {
			return sqlToken{}, err
		}
		return sqlToken{kind: kind, start: start, end: s.pos}, nil
	}
	return sqlToken{kind: tokenEnd}, nil
}

func (s *sqlScanner) skipQuoted(quote byte, escapes bool) error {
	start := s.pos
	for s.pos++; s.pos < len(s.text); s.pos++ {
		switch {
		case escapes && s.text[s.pos] == '\\':
			s.pos++
		case s.text[s.pos] == quote:
			s.pos++
			if s.pos == len(s.text) || s.text[s.pos] != quote {
				return nil
			}
		}
	}
	return fmt.Errorf("unterminated quoted literal or identifier at byte %d", start)
}

func (s *sqlScanner) skipBlockComment() error {
	start := s.pos
	depth := 1
	for s.pos += 2; s.pos < len(s.text); {
		rest := s.text[s.pos:]
		switch {
		case strings.HasPrefix(rest, "/*"):
			depth++
			s.pos += 2
		case strings.HasPrefix(rest, "*/"):
			depth--
			s.pos += 2
			if depth == 0 {
				return nil
			}
		default:
			s.pos++
		}
	}
	return fmt.Errorf("unterminated block comment at byte %d", start)
}

func dollarDelimiter(text string) string {
	if len(text) < 2 {
		return ""
	}
	if text[1] == '$' {
		return text[:2]
	}
	if !isIdentStart(text[1]) {
		return ""
	}
	end := 2
	for end < len(text) && (isIdentStart(text[end]) || isDigit(text[end])) {
		end++
	}
	if end < len(text) && text[end] == '$' {
		return text[:end+1]
	}
	return ""
}

func isIdentStart(c byte) bool {
	return c == '_' || 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
}

func isDigit(c byte) bool {
	return '0' <= c && c <= '9'
}
