package server

import (
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The interface is plain ES modules, without a build step or JavaScript tooling: a name used from another module
// but not imported, or not exported, only fails in the browser. This test stands in for that linter.

var (
	topLevelName  = regexp.MustCompile(`(?m)^(export )?(?:async )?(?:function|const|let) (\w+|\$)`)
	importLine    = regexp.MustCompile(`(?m)^import \{ ([^}]*) \} from '\./([\w.]+)';\n`)
	singleQuoted  = regexp.MustCompile(`'(?:\\.|[^'\\\n])*'`)
	doubleQuoted  = regexp.MustCompile(`"(?:\\.|[^"\\\n])*"`)
	templateText  = regexp.MustCompile("`(?:\\\\.|[^`\\\\])*`")
	placeholder   = regexp.MustCompile(`\$\{([^}]*)\}`)
	lineComment   = regexp.MustCompile(`//[^\n]*`)
	identifier    = regexp.MustCompile(`[A-Za-z_$][\w$]*`)
	notIdentifier = regexp.MustCompile(`[^\w$.]`)
)

// codeOf keeps what can name a module-level binding: no strings, no comments, only the expressions of templates.
func codeOf(src string) string {
	src = singleQuoted.ReplaceAllString(src, "''")
	src = doubleQuoted.ReplaceAllString(src, `""`)
	src = templateText.ReplaceAllStringFunc(src, func(t string) string {
		var parts []string
		for _, m := range placeholder.FindAllStringSubmatch(t, -1) {
			parts = append(parts, m[1])
		}
		return strings.Join(parts, " ")
	})
	return lineComment.ReplaceAllString(src, "")
}

// identifiersIn lists the names used in code, leaving out properties (obj.name).
func identifiersIn(code string) map[string]bool {
	used := map[string]bool{}
	for _, loc := range identifier.FindAllStringIndex(code, -1) {
		if loc[0] > 0 && !notIdentifier.MatchString(code[loc[0]-1:loc[0]]) {
			continue
		}
		used[code[loc[0]:loc[1]]] = true
	}
	return used
}

func TestUIModulesImportWhatTheyUse(t *testing.T) {
	sources := map[string]string{}
	files, err := fs.Glob(uiFiles, "ui/*.js")
	if err != nil || len(files) == 0 {
		t.Fatalf("no modules: %v", err)
	}
	definedIn, exported := map[string]string{}, map[string]bool{}
	for _, path := range files {
		b, err := fs.ReadFile(uiFiles, path)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimPrefix(path, "ui/")
		sources[name] = string(b)
		for _, m := range topLevelName.FindAllStringSubmatch(string(b), -1) {
			definedIn[m[2]] = name
			exported[m[2]] = exported[m[2]] || m[1] != ""
		}
	}
	importedAnywhere := map[string]bool{}
	for module, src := range sources {
		imported := map[string]string{}
		for _, m := range importLine.FindAllStringSubmatch(src, -1) {
			for _, n := range strings.Split(m[1], ",") {
				n = strings.TrimSpace(n)
				imported[n] = m[2]
				importedAnywhere[n] = true
				if definedIn[n] != m[2] {
					t.Errorf("%s imports %s from %s, which does not define it", module, n, m[2])
				}
			}
		}
		var missing []string
		for n := range identifiersIn(codeOf(importLine.ReplaceAllString(src, ""))) {
			from, ok := definedIn[n]
			if !ok || from == module {
				continue
			}
			if !exported[n] {
				t.Errorf("%s uses %s, which %s does not export", module, n, from)
			}
			if _, ok := imported[n]; !ok {
				missing = append(missing, n)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s uses without importing: %s", module, strings.Join(missing, ", "))
		}
	}
	for n, isExported := range exported {
		if isExported && !importedAnywhere[n] {
			t.Errorf("%s exports %s, which no module imports", definedIn[n], n)
		}
	}
}
