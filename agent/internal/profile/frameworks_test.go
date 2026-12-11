package profile

import (
	"testing"

	"github.com/blackmorth/nebula-php-profiler/agent/internal/protocol"
)

func frameworkRequest(sapi, env string) map[string]Recommendation {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: sapi, Method: "GET", URI: "/", IntervalNs: 1_000_000})
	s.Apply(&protocol.Facts{RequestID: 1, Entries: []protocol.Fact{{Key: "APP_ENV", Value: env}}})
	sample := func(weight uint32, frames ...string) {
		s.Apply(&protocol.Sample{RequestID: 1, Weight: weight, Frames: append([]string{"{main}", "App\\Controller::list"}, frames...)})
	}
	sample(50)
	sample(30, "Doctrine\\ORM\\AbstractQuery::execute", "Doctrine\\ORM\\Internal\\Hydration\\ObjectHydrator::hydrateAllData")
	sample(10, "App\\Entity\\Book::getAuthor", "Proxies\\__CG__\\App\\Entity\\Author::getName", "Doctrine\\ORM\\UnitOfWork::loadById")
	sample(4, "App\\Entity\\Book::getPublisher", "Doctrine\\ORM\\Proxy\\ProxyFactory::{closure:Doctrine\\ORM\\Proxy\\ProxyFactory::getProxy():259}")
	sample(5, "Illuminate\\Foundation\\Bootstrap\\LoadConfiguration::loadConfigurationFiles", "require")
	sample(1, "Doctrine\\ORM\\UnitOfWork::computeChangeSets") // under its 10%
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 100_000_000})
	got := map[string]Recommendation{}
	for _, r := range s.Recommendations(Selector{}) {
		got[r.ID] = r
	}
	return got
}

func TestFrameworkRecommendations(t *testing.T) {
	got := frameworkRequest("fpm-fcgi", "prod")
	for id, severity := range map[string]Severity{"doctrine-hydration": SeverityHigh, "doctrine-lazy-loading": SeverityMedium, "laravel-config-cache": SeverityMedium} {
		if got[id].Severity != severity {
			t.Errorf("%s: %+v", id, got[id])
		}
	}
	if r := got["doctrine-hydration"]; r.Detail != "Hydrating the query results into entities takes 30% of the time (30 ms per request)." || r.ImpactNs != 30e6 {
		t.Errorf("hydration: %+v", r)
	}
	if _, ok := got["doctrine-flush"]; ok {
		t.Error("a rule under its share is reported")
	}
}

func TestCachesFilledAtDeploymentAreExpectedInDevelopment(t *testing.T) {
	if r := frameworkRequest("fpm-fcgi", "local")["laravel-config-cache"]; r.Severity != SeverityLow || r.Fix[:28] != "Expected with APP_ENV=local." {
		t.Errorf("local: %+v", r)
	}
	if r := frameworkRequest("fpm-fcgi", "local")["doctrine-hydration"]; r.Severity != SeverityHigh {
		t.Errorf("hydration is slow in any environment: %+v", r)
	}
	if _, ok := frameworkRequest("cli", "prod")["laravel-config-cache"]; ok {
		t.Error("a command filling a cache is reported")
	}
}
