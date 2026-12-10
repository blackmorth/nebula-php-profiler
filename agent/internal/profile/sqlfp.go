package profile

import "strings"

// sqlFingerprint replaces the values of a statement: quoted strings and numbers become ?, a list of values
// (?, ?, ?) becomes (?), runs of white space one space. It gives what the regular expressions of the reference
// (sqlFingerprintRegexp, in the tests) give, in one pass per step, several times faster: the I/O view
// fingerprints every query it has not seen.
func sqlFingerprint(label string) string {
	return strings.TrimSpace(collapseSpace(replaceLists(replaceNumbers(replaceStrings(label)))))
}

// isSpace is \s of Go's regular expressions.
func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r' }

func isWord(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// stringEnd is the end of the quoted string opening at i ('...' with \x escapes and ” for a quote), or -1.
// Like the regular expression, it takes a ” as an escaped quote and falls back on the last one as the closing
// quote when the string does not close.
func stringEnd(s string, i int) int {
	lastClose := -1
	for j := i + 1; j < len(s); {
		switch s[j] {
		case '\\':
			if j+1 >= len(s) || s[j+1] == '\n' {
				return lastClose
			}
			j += 2
		case '\'':
			if j+1 < len(s) && s[j+1] == '\'' {
				lastClose = j + 1
				j += 2
				continue
			}
			return j + 1
		default:
			j++
		}
	}
	return lastClose
}

func replaceStrings(s string) string {
	if strings.IndexByte(s, '\'') < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\'' {
			if end := stringEnd(s, i); end > 0 {
				b.WriteByte('?')
				i = end
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// replaceNumbers replaces \b\d+(\.\d+)?\b.
func replaceNumbers(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if isDigit(s[i]) && (i == 0 || !isWord(s[i-1])) {
			j := i
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			end := -1
			if j+1 < len(s) && s[j] == '.' && isDigit(s[j+1]) {
				k := j + 1
				for k < len(s) && isDigit(s[k]) {
					k++
				}
				if k == len(s) || !isWord(s[k]) {
					end = k
				}
			}
			if end < 0 && (j == len(s) || !isWord(s[j])) {
				end = j
			}
			if end >= 0 {
				b.WriteByte('?')
				i = end
				continue
			}
			b.WriteString(s[i:j]) // digits glued to a word: not a value
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// listEnd is the end of the list of two or more ? opening at i, \(\s*\?(?:\s*,\s*\?)+\s*\), or -1.
func listEnd(s string, i int) int {
	skip := func(j int) int {
		for j < len(s) && isSpace(s[j]) {
			j++
		}
		return j
	}
	j := skip(i + 1)
	if j >= len(s) || s[j] != '?' {
		return -1
	}
	j++
	values := 1
	for {
		k := skip(j)
		if k >= len(s) || s[k] != ',' {
			break
		}
		k = skip(k + 1)
		if k >= len(s) || s[k] != '?' {
			break
		}
		j = k + 1
		values++
	}
	j = skip(j)
	if values < 2 || j >= len(s) || s[j] != ')' {
		return -1
	}
	return j + 1
}

func replaceLists(s string) string {
	if !strings.Contains(s, "?") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '(' {
			if end := listEnd(s, i); end > 0 {
				b.WriteString("(?)")
				i = end
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func collapseSpace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if isSpace(s[i]) {
			for i < len(s) && isSpace(s[i]) {
				i++
			}
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
