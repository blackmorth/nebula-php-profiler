// Package alert watches the profiles the agent keeps and posts a message to a webhook when production goes
// wrong: an endpoint clearly slower than it was, a fatal error not seen before, a budget of .nebula.yaml exceeded
// by a real request. Each subject alerts at most once per Config.Every, so a lasting problem is not a flood.
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/assert"
	"github.com/blackmorth/nebula-php-profiler/agent/internal/profile"
)

// Format is how a message is posted.
type Format string

const (
	// FormatText posts the detail as plain text, the title in a Title header: ntfy reads both.
	FormatText Format = "text"
	// FormatSlack posts {"text": ...}, which Slack, Mattermost and Rocket.Chat incoming webhooks take.
	FormatSlack Format = "slack"
	// FormatJSON posts the Alert as JSON, for a script of your own.
	FormatJSON Format = "json"
)

// ParseFormat reads the -alert-format flag.
func ParseFormat(s string) (Format, error) {
	switch f := Format(s); f {
	case FormatText, FormatSlack, FormatJSON:
		return f, nil
	}
	return "", fmt.Errorf("unknown alert format %q: text, slack or json", s)
}

// Config says where alerts go and when they fire.
type Config struct {
	Webhook string
	Format  Format
	// SlowerPct is how much slower the newer half of an endpoint's requests must be than the older half.
	SlowerPct int
	// Every is the least time between two alerts on the same subject.
	Every time.Duration
	// Budgets are checked against every finished request.
	Budgets []assert.Rule
	// LinkBase is the address of the interface in messages, as the people who get them reach it.
	LinkBase string
}

// Alert is one message.
type Alert struct {
	Kind    string `json:"kind"`    // regression, fatal, budget
	Subject string `json:"subject"` // what it is about: an endpoint, an error site; one alert per Every
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Link    string `json:"link,omitempty"`
}

// Watcher checks the store now and then and sends the alerts.
type Watcher struct {
	cfg    Config
	store  *profile.Store
	client *http.Client

	mu        sync.Mutex
	lastSent  map[string]time.Time // by kind and subject
	knownSite map[string]bool      // fatal error sites already seen
	checked   map[string]bool      // requests whose budgets were checked
	started   bool
}

// NewWatcher watches store; nothing is sent before Run or Check.
func NewWatcher(cfg Config, store *profile.Store) *Watcher {
	return &Watcher{cfg: cfg, store: store, client: &http.Client{Timeout: 10 * time.Second},
		lastSent: map[string]time.Time{}, knownSite: map[string]bool{}, checked: map[string]bool{}}
}

// Run checks every interval until stop is closed.
func (w *Watcher) Run(interval time.Duration, stop <-chan struct{}) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-ticker.C:
			for _, a := range w.Check(now) {
				if err := w.send(a); err != nil {
					log.Printf("alert %q not sent: %v", a.Title, err)
				}
			}
		}
	}
}

// Check returns the alerts due at now, each subject at most once per Every. The first check only learns what is
// already there: fatal errors and requests the agent held before it started watching do not alert.
func (w *Watcher) Check(now time.Time) []Alert {
	w.mu.Lock()
	defer w.mu.Unlock()
	found := w.regressions()
	found = append(found, w.newFatalErrors()...)
	found = append(found, w.budgetsExceeded()...)
	w.started = true
	var due []Alert
	for _, a := range found {
		key := a.Kind + "\x00" + a.Subject
		if last, ok := w.lastSent[key]; ok && now.Sub(last) < w.cfg.Every {
			continue
		}
		w.lastSent[key] = now
		due = append(due, a)
	}
	return due
}

func (w *Watcher) regressions() []Alert {
	var out []Alert
	several := len(w.store.Sites()) > 1
	for _, e := range w.store.Endpoints() {
		if e.ChangePct < w.cfg.SlowerPct {
			continue
		}
		name := endpointName(several, e.Site, e.Endpoint)
		out = append(out, Alert{Kind: "regression", Subject: name,
			Title: fmt.Sprintf("%s is %d%% slower", name, e.ChangePct),
			Detail: fmt.Sprintf("Median wall time of its latest %d requests against the %d before; p95 %s.",
				e.Requests-e.Requests/2, e.Requests/2, assert.Format("wall", float64(e.P95WallNs))),
			Link: w.link("#endpoints")})
	}
	return out
}

// endpointName adds the site when the agent serves several.
func endpointName(severalSites bool, site, endpoint string) string {
	if !severalSites || site == "" {
		return endpoint
	}
	return endpoint + " of " + site
}

func (w *Watcher) newFatalErrors() []Alert {
	var out []Alert
	for _, g := range w.store.Errors(profile.Selector{}).Groups {
		if g.Level != profile.LevelFatal {
			continue
		}
		site := fmt.Sprintf("%s:%d %s", g.File, g.Line, g.Type)
		if w.knownSite[site] {
			continue
		}
		w.knownSite[site] = true
		message, _, _ := strings.Cut(g.Message, "\n")
		out = append(out, Alert{Kind: "fatal", Subject: site, Title: "Fatal error: " + message,
			Detail: fmt.Sprintf("%s:%d, in %d request(s).", g.File, g.Line, g.Requests),
			Link:   w.link("#errors&request=" + url.QueryEscape(g.RequestID))})
	}
	if !w.started {
		return nil // known before watching
	}
	return out
}

func (w *Watcher) budgetsExceeded() []Alert {
	if len(w.cfg.Budgets) == 0 {
		return nil
	}
	recent := w.store.Requests(profile.Selector{}, 500)
	several := len(w.store.Sites()) > 1
	seen := make(map[string]bool, len(recent))
	var out []Alert
	for _, r := range recent {
		if !r.Done {
			continue
		}
		seen[r.ID] = true
		if w.checked[r.ID] {
			continue
		}
		if !w.started {
			continue // held before watching
		}
		id, err := profile.ParseID(r.ID)
		if err != nil {
			continue
		}
		summary, measures, ok := w.store.RequestMeasures(id)
		if !ok {
			continue
		}
		for _, res := range assert.Check(w.cfg.Budgets, summary.Endpoint, measures) {
			if res.Passed {
				continue
			}
			name := endpointName(several, summary.Site, summary.Endpoint)
			out = append(out, Alert{Kind: "budget", Subject: name + " " + res.Metric,
				Title: fmt.Sprintf("%s: %s %s", name, res.Metric, res.Text),
				Detail: fmt.Sprintf("Measured %s on %s %s.", assert.Format(res.Metric, res.Actual), summary.Method,
					summary.URI),
				Link: w.link("#flame&request=" + url.QueryEscape(summary.ID))})
		}
	}
	// Only the requests still kept are remembered: the set stays as small as the store.
	w.checked = seen
	return out
}

func (w *Watcher) link(fragment string) string {
	if w.cfg.LinkBase == "" {
		return ""
	}
	return strings.TrimRight(w.cfg.LinkBase, "/") + "/" + fragment
}

// send posts one alert in the configured format.
func (w *Watcher) send(a Alert) error {
	var body []byte
	contentType := "text/plain; charset=utf-8"
	switch w.cfg.Format {
	case FormatSlack:
		text := "*" + a.Title + "*\n" + a.Detail
		if a.Link != "" {
			text += "\n" + a.Link
		}
		body, _ = json.Marshal(map[string]string{"text": text})
		contentType = "application/json"
	case FormatJSON:
		body, _ = json.Marshal(a)
		contentType = "application/json"
	default:
		text := a.Detail
		if a.Link != "" {
			text += "\n" + a.Link
		}
		body = []byte(text)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.cfg.Webhook, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	if w.cfg.Format == FormatText {
		req.Header.Set("Title", "Nebula: "+a.Title)
		req.Header.Set("Tags", a.Kind)
		if a.Link != "" {
			req.Header.Set("Click", a.Link)
		}
	}
	res, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("webhook answered %s", res.Status)
	}
	return nil
}
