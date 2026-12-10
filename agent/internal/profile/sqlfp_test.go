package profile

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// The reference: the regular expressions sqlFingerprint replaced.
var (
	sqlString = regexp.MustCompile(`'(?:[^'\\]|\\.|'')*'`)
	sqlNumber = regexp.MustCompile(`\b\d+(?:\.\d+)?\b`)
	sqlList   = regexp.MustCompile(`\(\s*\?(?:\s*,\s*\?)+\s*\)`)
	sqlSpace  = regexp.MustCompile(`\s+`)
)

// sqlFingerprintRegexp is the reference sqlFingerprint must agree with.
func sqlFingerprintRegexp(label string) string {
	fp := sqlString.ReplaceAllString(label, "?")
	fp = sqlNumber.ReplaceAllString(fp, "?")
	fp = sqlList.ReplaceAllString(fp, "(?)")
	return strings.TrimSpace(sqlSpace.ReplaceAllString(fp, " "))
}

func TestSQLFingerprintMatchesTheRegularExpressions(t *testing.T) {
	cases := []string{
		"SELECT * FROM t WHERE id = 42 AND name = 'bob' AND x IN (1, 2, 3)",
		"select a1, b_2 from t2 where v = 1.5 and w = 1.5x and z = 12ab",
		"WHERE s = 'it''s' AND t = 'a\\'b' AND u = 'open",
		"x = 'a'' AND y = 2", "x = '\\", "x = 'a\\\nb'", "IN ( ? , ? )", "IN (?)", "IN (?, ?", "\t\n SELECT  1 \v",
		"é = 'ü' AND n = 3.", "1", "", "''", "'''", "(1,2)(3 ,4)",
	}
	alphabet := []string{"'", "\\", " ", "\n", "\t", "\v", ",", "(", ")", "?", ".", "0", "7", "a", "_", "é", "\xff", "''", "IN ("}
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 200000; n++ {
		var b strings.Builder
		for k := rng.Intn(16); k >= 0; k-- {
			b.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		cases = append(cases, b.String())
	}
	digits := regexp.MustCompile(`\d+`)
	for _, c := range cases {
		if got, want := sqlFingerprint(c), sqlFingerprintRegexp(c); got != want {
			t.Fatalf("%q: got %q, want %q", c, got, want)
		}
		if got, want := replaceDigitRuns(c), digits.ReplaceAllString(c, "?"); got != want {
			t.Fatalf("digits of %q: got %q, want %q", c, got, want)
		}
	}
}
