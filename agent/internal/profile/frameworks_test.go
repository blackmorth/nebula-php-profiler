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
	if r := got["laravel-config-cache"]; r.Title != "Laravel reads its configuration files during 1 request" {
		t.Errorf("one request cannot tell every request: %+v", r)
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

func TestCacheFilledByTheFirstRequestsOnlyIsAWarmup(t *testing.T) {
	s := NewStore(10)
	for id := uint64(1); id <= 4; id++ {
		s.Apply(&protocol.RequestBegin{RequestID: id, SAPI: "frankenphp", Method: "GET", URI: "/", IntervalNs: 1_000_000})
		s.Apply(&protocol.Sample{RequestID: id, Weight: 20, Frames: []string{"{main}", "App\\Controller::list"}})
		if id == 1 {
			s.Apply(&protocol.Sample{RequestID: id, Weight: 10, Frames: []string{"{main}", "Twig\\Environment::compileSource"}})
		}
		s.Apply(&protocol.RequestEnd{RequestID: id, WallNs: 30_000_000})
	}
	for _, r := range s.Recommendations(Selector{}) {
		if r.ID == "twig-compile" {
			if r.Severity != SeverityLow || r.Title != "Twig compiles templates in 1 of 4 requests" {
				t.Errorf("warm-up: %+v", r)
			}
			return
		}
	}
	t.Error("twig-compile not reported")
}

func TestUntypedDoctrineParameterIsNamed(t *testing.T) {
	s := NewStore(10)
	s.Apply(&protocol.RequestBegin{RequestID: 1, SAPI: "fpm-fcgi", Method: "GET", URI: "/stock", IntervalNs: 1_000_000})
	s.Apply(&protocol.Frames{RequestID: 1, Entries: []protocol.Frame{
		{ID: 0, Name: "Doctrine\\Persistence\\Mapping\\Driver\\MappingDriverChain::loadMetadataForClass"},
		{ID: 1, Name: "Doctrine\\ORM\\AbstractQuery::processParameterValue"},
		{ID: 2, Name: "App\\Paginator::page"}, {ID: 3, Name: "{main}"}}})
	s.Apply(&protocol.Errors{RequestID: 1, Entries: []protocol.ErrorSite{{Kind: protocol.ErrorKindException, Count: 8,
		Message: "Doctrine\\Persistence\\Mapping\\MappingException: The class 'DateTimeImmutable' was not found in the chain configured namespaces App\\Entity",
		File:    "/app/vendor/MappingException.php", Line: 22, Frames: []uint32{0, 1, 2, 3}}}})
	frames := []string{"{main}", "App\\Paginator::page", "Doctrine\\ORM\\AbstractQuery::processParameterValue",
		"Doctrine\\Persistence\\Mapping\\AbstractClassMetadataFactory::loadMetadata"}
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 5, Frames: frames})
	s.Apply(&protocol.Sample{RequestID: 1, Weight: 15, Frames: frames[:2]})
	s.Apply(&protocol.RequestEnd{RequestID: 1, WallNs: 20_000_000})
	got := map[string]Recommendation{}
	for _, r := range s.Recommendations(Selector{}) {
		got[r.ID] = r
	}
	if r := got["doctrine-parameter-type"]; r.Title != "Doctrine takes a DateTimeImmutable query parameter for an entity, from App\\Paginator::page" || r.ImpactNs != 5e6 {
		t.Errorf("parameter type: %+v", r)
	}
	for _, id := range []string{"exception-loop", "doctrine-metadata"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s reports the same cause", id)
		}
	}
}
