// Recommendations that know frameworks: the functions a stack goes through say what Doctrine, Eloquent, Laravel,
// Symfony or Twig were doing, and the classic fix of each case.

package profile

import (
	"fmt"
	"regexp"
	"strings"
)

// frameworkRule is found when the stacks that go through one of its functions take at least minShare of the time.
type frameworkRule struct {
	id    string
	match func(frame string) bool
	// minShare and highShare: from minShare of the time the rule is reported, from highShare as high.
	minShare, highShare float64
	title               string
	detail              string // followed by how much time it takes
	fix                 string
	// warmup: a cache that a deployment fills, so that the work is expected in development and in commands.
	warmup bool
	// filling: what the rule's work does when it fills a cache, to report it when only the first requests do it
	// ("Twig compiles templates"); empty for work that does not fill a cache.
	filling string
	// unless: stacks that go through such a frame belong to another recommendation.
	unless func(frame string) bool
}

func prefix(p string) func(string) bool {
	return func(f string) bool { return strings.HasPrefix(f, p) }
}

func anyOf(matches ...func(string) bool) func(string) bool {
	return func(f string) bool {
		for _, m := range matches {
			if m(f) {
				return true
			}
		}
		return false
	}
}

var frameworkRules = []frameworkRule{
	{id: "doctrine-metadata", match: prefix("Doctrine\\Persistence\\Mapping\\AbstractClassMetadataFactory::loadMetadata"),
		unless:   isDoctrineParameterValue,
		minShare: 0.02, highShare: 0.10, warmup: true,
		title:   "Doctrine reads the mapping of the entities on every request",
		filling: "Doctrine reads the mapping of the entities",
		detail:  "Loading the metadata of the entities (attributes, XML) instead of reading it from a cache takes ",
		fix:     "Give Doctrine a metadata cache that lasts between requests: in Symfony, the prod environment sets one (doctrine.orm.metadata_cache_driver); elsewhere, setMetadataCache() with an APCu or file PSR-6 pool."},
	{id: "doctrine-proxies", match: func(f string) bool {
		return strings.HasPrefix(f, "Doctrine\\") && strings.HasSuffix(f, "::generateProxyClass")
	},
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:   "Doctrine generates proxy classes during requests",
		filling: "Doctrine generates proxy classes",
		detail:  "Writing the proxy classes of the entities takes ",
		fix:     "auto_generate_proxy_classes: false in production, and generate them when deploying (cache:warmup in Symfony, orm:generate-proxies otherwise)."},
	{id: "doctrine-hydration", match: prefix("Doctrine\\ORM\\Internal\\Hydration\\"),
		minShare: 0.10, highShare: 0.25,
		title:  "Doctrine spends long turning rows into objects",
		detail: "Hydrating the query results into entities takes ",
		fix:    "Fetch fewer rows (pagination, a narrower WHERE), only the columns used (a DTO with SELECT NEW, or getArrayResult() for read-only lists), and avoid fetch joins of large collections."},
	{id: "doctrine-lazy-loading", match: anyOf(prefix("Doctrine\\ORM\\PersistentCollection::initialize"),
		prefix("Doctrine\\ORM\\UnitOfWork::loadCollection"),
		// The initializer of a lazy entity: a closure of the ProxyFactory (ORM 3), or a method of a generated proxy class.
		prefix("Doctrine\\ORM\\Proxy\\ProxyFactory::{closure"), func(f string) bool { return strings.Contains(f, "\\__CG__\\") }),
		minShare: 0.05, highShare: 0.20,
		title:  "Doctrine loads relations one by one (lazy loading)",
		detail: "Loading related entities and collections when they are first used takes ",
		fix:    "Load the relations with the query that fetches the entities: a fetch join (leftJoin + addSelect), or fetch: 'EAGER' on a relation always used; for a collection of collections, a second query with WHERE IN."},
	{id: "doctrine-flush", match: prefix("Doctrine\\ORM\\UnitOfWork::computeChangeSets"),
		minShare: 0.10, highShare: 0.25,
		title:  "Doctrine compares many entities to find what changed",
		detail: "flush() checks every managed entity for changes, which takes ",
		fix:    "Keep fewer entities managed: clear() between batches, read-only queries (Query::HINT_READ_ONLY) for what is only displayed, or the DEFERRED_EXPLICIT change tracking policy."},
	{id: "eloquent-hydration", match: anyOf(prefix("Illuminate\\Database\\Eloquent\\Builder::hydrate"), prefix("Illuminate\\Database\\Eloquent\\Model::newFromBuilder")),
		minShare: 0.10, highShare: 0.25,
		title:  "Eloquent spends long turning rows into models",
		detail: "Creating a model for each row takes ",
		fix:    "Fetch fewer rows (paginate(), a narrower where), only the columns used (select()), toBase() or the query builder for read-only lists, and chunk() or lazy() for large ones."},
	{id: "laravel-config-cache", match: prefix("Illuminate\\Foundation\\Bootstrap\\LoadConfiguration::loadConfigurationFiles"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:   "Laravel reads its configuration files on every request",
		filling: "Laravel reads its configuration files",
		detail:  "Loading every file of config/ takes ",
		fix:     "php artisan config:cache when deploying (php artisan optimize caches the configuration, routes, events and views)."},
	{id: "laravel-route-cache", match: prefix("Illuminate\\Foundation\\Support\\Providers\\RouteServiceProvider::loadRoutes"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:   "Laravel registers its routes on every request",
		filling: "Laravel registers its routes",
		detail:  "Reading the route files and registering each route takes ",
		fix:     "php artisan route:cache when deploying (part of php artisan optimize)."},
	{id: "blade-compile", match: prefix("Illuminate\\View\\Compilers\\BladeCompiler::compile"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:   "Blade compiles templates during requests",
		filling: "Blade compiles templates",
		detail:  "Compiling templates into PHP takes ",
		fix:     "php artisan view:cache when deploying, so that no request compiles a view."},
	{id: "twig-compile", match: prefix("Twig\\Environment::compileSource"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:   "Twig compiles templates during requests",
		filling: "Twig compiles templates",
		detail:  "Compiling templates into PHP takes ",
		fix:     "Give Twig a cache directory that survives requests, with auto_reload off in production, and warm it when deploying (cache:warmup in Symfony)."},
	{id: "symfony-container-build", match: prefix("Symfony\\Component\\DependencyInjection\\ContainerBuilder::compile"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:   "Symfony builds its service container during a request",
		filling: "Symfony builds its service container",
		detail:  "Compiling the container takes ",
		fix:     "Run php bin/console cache:warmup --env=prod when deploying, and make var/cache writable by the deploy user only, so that requests find the container built."},
	{id: "debug-toolbar", match: anyOf(prefix("Barryvdh\\Debugbar\\"), prefix("Laravel\\Telescope\\"), prefix("Clockwork\\"),
		prefix("Symfony\\Bundle\\WebProfilerBundle\\")),
		minShare: 0.03, highShare: 0.15, warmup: true,
		title:  "A debug toolbar or request recorder runs",
		detail: "Collecting data for Debugbar, Telescope, Clockwork or the Symfony profiler takes ",
		fix:    "Install it as a dev dependency only and keep it off in production (APP_DEBUG=false, TELESCOPE_ENABLED=false); profile with it off for timings close to production."},
}

// frameworks reports the framework rules whose functions take enough of the time.
func (f *findings) frameworks() {
	if f.sampledNs == 0 {
		return
	}
	spent := make([]uint64, len(frameworkRules))
	inRequests := make([]int, len(frameworkRules)) // how many requests went through the rule's functions
	for _, r := range f.requests {
		for i := range frameworkRules {
			var inRequest uint64
			for _, st := range r.stacks {
				if st.frameworkRules()&(1<<i) != 0 {
					inRequest += st.Ticks * r.IntervalNs
				}
			}
			spent[i] += inRequest
			if inRequest > 0 {
				inRequests[i]++
			}
		}
	}
	for i, rule := range frameworkRules {
		share := f.share(spent[i])
		if share < rule.minShare {
			continue
		}
		if rule.warmup && f.allCLI {
			continue // commands build caches, and their time is not a page's
		}
		severity := severityFor(share, rule.highShare)
		title, detail, fix := rule.title, rule.detail+f.costs(spent[i])+".", rule.fix
		switch {
		case rule.warmup && devEnvironments[f.env]:
			severity = SeverityLow
			fix = "Expected with APP_ENV=" + f.facts["APP_ENV"] + ". In production: " + fix
		case rule.filling != "" && len(f.requests) < minRequestsForWarmup:
			// Too few requests to tell a cache filled once from one never kept.
			title = rule.filling + " during 1 request"
			if len(f.requests) > 1 {
				title = fmt.Sprintf("%s in %d of %d requests", rule.filling, inRequests[i], len(f.requests))
			}
			detail += " Select more requests of the endpoint to tell a cache filled once from one never kept."
		case rule.filling != "" && 2*inRequests[i] <= len(f.requests):
			// The other requests found the cache filled: the first ones after a deployment or a cache clear paid.
			severity = SeverityLow
			title = fmt.Sprintf("%s in %d of %d requests", rule.filling, inRequests[i], len(f.requests))
			detail += " The other requests read it from the cache: the first ones after a deployment, a cache clear or a worker start pay for it."
			fix = "Fill the cache when deploying, before the first request: " + fix
		}
		f.add(Recommendation{ID: rule.id, Severity: severity, Title: title, Detail: detail, Fix: fix,
			ImpactNs: f.perRequest(spent[i]), cause: f.loopThrough(rule)})
	}
}

// loopThrough is the costliest query loop made by the functions of a rule: relations loaded one by one are the loop
// of their queries, not a second problem. Empty without one.
func (f *findings) loopThrough(rule frameworkRule) string {
	for _, g := range f.io.Groups {
		if g.Kind == "sql" && g.Repeated && rule.matches(g.loopStack) {
			return ioCause(g.Kind, g.Fingerprint)
		}
	}
	return ""
}

// minRequestsForWarmup: with fewer requests, work done in some of them only cannot be told from chance.
const minRequestsForWarmup = 4

// frameworkRules are the rules whose functions the stack goes through, one bit each in the order of the table
// of the same name. They are worked out once: comparing every frame of every stack with every rule on each view
// took most of the time of the recommendations.
func (st *Stack) frameworkRules() uint64 {
	if !st.rulesKnown {
		for i, rule := range frameworkRules {
			if rule.matches(st.Frames) {
				st.rules |= 1 << i
			}
		}
		st.rulesKnown = true
	}
	return st.rules
}

// matches tells whether a stack goes through one of the rule's functions.
func (rule frameworkRule) matches(frames []string) bool {
	found := false
	for _, frame := range frames {
		if rule.unless != nil && rule.unless(frame) {
			return false
		}
		if !found && rule.match(frame) {
			found = true
			if rule.unless == nil {
				return true
			}
		}
	}
	return found
}

// isDoctrineParameterValue: Doctrine guessing the type of a query parameter from its value.
func isDoctrineParameterValue(frame string) bool {
	return frame == "Doctrine\\ORM\\AbstractQuery::processParameterValue"
}

// notAnEntity reads the class Doctrine looked for in the message of its MappingException.
var notAnEntity = regexp.MustCompile(`The class '([^']+)' was not found in the chain configured namespaces`)

// isUntypedDoctrineParameter: a MappingException thrown because a query parameter without a type was taken for
// an entity. Doctrine does not remember the failure, so every query with such a parameter pays it again.
func isUntypedDoctrineParameter(g ErrorGroup) bool {
	if g.Kind != "exception" || !notAnEntity.MatchString(g.Message) {
		return false
	}
	for _, frame := range g.Stack {
		if isDoctrineParameterValue(frame) {
			return true
		}
	}
	return false
}

// doctrineParameterTypes reports the query parameters Doctrine takes for entities: a DateTimeImmutable or a value
// object given to setParameter() without its type.
func (f *findings) doctrineParameterTypes() {
	var spent uint64
	for _, r := range f.requests {
		for _, st := range r.stacks {
			for _, frame := range st.Frames {
				if isDoctrineParameterValue(frame) {
					spent += st.Ticks * r.IntervalNs
					break
				}
			}
		}
	}
	for _, g := range f.errors.Groups {
		if !isUntypedDoctrineParameter(g) {
			continue
		}
		class := notAnEntity.FindStringSubmatch(g.Message)[1]
		f.add(Recommendation{ID: "doctrine-parameter-type", Severity: SeverityMedium,
			Title: fmt.Sprintf("Doctrine takes a %s query parameter for an entity, from %s", class, g.Origin),
			Detail: fmt.Sprintf("A parameter given without its type: Doctrine looks for the mapping of %s, fails and throws a MappingException, %d times in %s. "+
				"It does not remember the failure, so each such query pays again%s.",
				class, g.Count, plural(g.Requests, "request", "requests"), f.measuredCost("guessing the types of parameters", spent)),
			Fix:      "Give the type to setParameter(): setParameter('since', $date, Types::DATETIME_IMMUTABLE) for a date, the value itself (->toString(), ->id) or its custom DBAL type for a value object.",
			ImpactNs: f.perRequest(spent)})
	}
}

// measuredCost adds what the work costs when the samples caught it: "; doing it takes 3% of the time (…)".
func (f *findings) measuredCost(doing string, ns uint64) string {
	if ns == 0 {
		return ""
	}
	return "; " + doing + " takes " + f.costs(ns)
}
