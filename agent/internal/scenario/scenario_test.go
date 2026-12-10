package scenario

import (
	"strings"
	"testing"
)

const login = `@host = https://staging.example.org
@base = {{host}}/app

### Login page
# @capture token name="_token" value="([^"]+)"
# @noprofile
GET {{base}}/login HTTP/1.1

### Log in
POST {{base}}/login
Content-Type: application/x-www-form-urlencoded
# a comment between headers

_username=demo&_token={{token}}
second line

###
{{base}}/dashboard
`

func TestParseReadsStepsHeadersAndBodies(t *testing.T) {
	sc, err := Parse(strings.NewReader(login))
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Steps) != 3 {
		t.Fatalf("%d steps, want 3", len(sc.Steps))
	}
	page, post, dash := sc.Steps[0], sc.Steps[1], sc.Steps[2]
	if page.Title != "Login page" || page.Method != "GET" || page.URL != "{{base}}/login" || page.Profile || len(page.Captures) != 1 {
		t.Errorf("login page: %+v", page)
	}
	if page.Captures[0].Name != "token" || page.Captures[0].Pattern.FindStringSubmatch(`<input name="_token" value="abc">`)[1] != "abc" {
		t.Errorf("capture: %+v", page.Captures[0])
	}
	if post.Method != "POST" || !post.Profile || len(post.Headers) != 1 || post.Headers[0].Value != "application/x-www-form-urlencoded" {
		t.Errorf("post: %+v", post)
	}
	if post.Body != "_username=demo&_token={{token}}\nsecond line" {
		t.Errorf("body: %q", post.Body)
	}
	if dash.Method != "GET" || dash.URL != "{{base}}/dashboard" || dash.Line != 18 {
		t.Errorf("bare URL: %+v", dash)
	}
}

func TestVariablesReferToEachOtherAndYieldToOverrides(t *testing.T) {
	sc, err := Parse(strings.NewReader(login))
	if err != nil {
		t.Fatal(err)
	}
	vars, err := sc.Variables(nil)
	if err != nil {
		t.Fatal(err)
	}
	if vars["base"] != "https://staging.example.org/app" {
		t.Errorf("base: %q", vars["base"])
	}
	vars, err = sc.Variables(map[string]string{"host": "http://localhost:8080"})
	if err != nil || vars["base"] != "http://localhost:8080/app" {
		t.Errorf("overridden host: %q, %v", vars["base"], err)
	}
}

func TestExpand(t *testing.T) {
	t.Setenv("NEBULA_TEST_SECRET", "s3cret")
	got, err := Expand("{{ base }}/login?p={{$processEnv NEBULA_TEST_SECRET}}", map[string]string{"base": "http://x"})
	if err != nil || got != "http://x/login?p=s3cret" {
		t.Errorf("Expand: %q, %v", got, err)
	}
	if _, err := Expand("{{token}}", map[string]string{}); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("an unknown variable must fail, got %v", err)
	}
	if _, err := Expand("{{$processEnv NEBULA_TEST_UNSET_VARIABLE}}", nil); err == nil {
		t.Error("an unset environment variable must fail")
	}
}

func TestParseErrors(t *testing.T) {
	for file, want := range map[string]string{
		"":                                    "no request",
		"GET /a\nnot a header\n":              "line 2: expected a header",
		"# @capture token nogroup\nGET /a\n":  "needs a group",
		"# @capture token\nGET /a\n":          "expected \"# @capture NAME REGEXP\"",
		"FETCH the page\n":                    "line 1: expected a request",
		"@a = {{b}}\n@b = {{a}}\nGET {{a}}\n": "", // parses; the cycle fails in Variables
	} {
		sc, err := Parse(strings.NewReader(file))
		if want == "" {
			if err != nil {
				t.Errorf("%q: %v", file, err)
			} else if _, err := sc.Variables(nil); err == nil {
				t.Errorf("%q: variables referring to each other must fail", file)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want an error with %q", file, err, want)
		}
	}
}
