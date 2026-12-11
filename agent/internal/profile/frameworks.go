// Recommendations that know frameworks: the functions a stack goes through say what Doctrine, Eloquent, Laravel,
// Symfony or Twig were doing, and the classic fix of each case.

package profile

import "strings"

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
		minShare: 0.02, highShare: 0.10, warmup: true,
		title:  "Doctrine reads the mapping of the entities on every request",
		detail: "Loading the metadata of the entities (attributes, XML) instead of reading it from a cache takes ",
		fix:    "Give Doctrine a metadata cache that lasts between requests: in Symfony, the prod environment sets one (doctrine.orm.metadata_cache_driver); elsewhere, setMetadataCache() with an APCu or file PSR-6 pool."},
	{id: "doctrine-proxies", match: func(f string) bool {
		return strings.HasPrefix(f, "Doctrine\\") && strings.HasSuffix(f, "::generateProxyClass")
	},
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:  "Doctrine generates proxy classes during requests",
		detail: "Writing the proxy classes of the entities takes ",
		fix:    "auto_generate_proxy_classes: false in production, and generate them when deploying (cache:warmup in Symfony, orm:generate-proxies otherwise)."},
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
		title:  "Laravel reads its configuration files on every request",
		detail: "Loading every file of config/ takes ",
		fix:    "php artisan config:cache when deploying (php artisan optimize caches the configuration, routes, events and views)."},
	{id: "laravel-route-cache", match: prefix("Illuminate\\Foundation\\Support\\Providers\\RouteServiceProvider::loadRoutes"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:  "Laravel registers its routes on every request",
		detail: "Reading the route files and registering each route takes ",
		fix:    "php artisan route:cache when deploying (part of php artisan optimize)."},
	{id: "blade-compile", match: prefix("Illuminate\\View\\Compilers\\BladeCompiler::compile"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:  "Blade compiles templates during requests",
		detail: "Compiling templates into PHP takes ",
		fix:    "php artisan view:cache when deploying, so that no request compiles a view."},
	{id: "twig-compile", match: prefix("Twig\\Environment::compileSource"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:  "Twig compiles templates during requests",
		detail: "Compiling templates into PHP takes ",
		fix:    "Give Twig a cache directory that survives requests, with auto_reload off in production, and warm it when deploying (cache:warmup in Symfony)."},
	{id: "symfony-container-build", match: prefix("Symfony\\Component\\DependencyInjection\\ContainerBuilder::compile"),
		minShare: 0.01, highShare: 0.10, warmup: true,
		title:  "Symfony builds its service container during a request",
		detail: "Compiling the container takes ",
		fix:    "Run php bin/console cache:warmup --env=prod when deploying, and make var/cache writable by the deploy user only, so that requests find the container built."},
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
	for _, r := range f.requests {
		for _, st := range r.stacks {
			for i, rule := range frameworkRules {
				for _, frame := range st.Frames {
					if rule.match(frame) {
						spent[i] += st.Ticks * r.IntervalNs
						break
					}
				}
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
		fix := rule.fix
		if rule.warmup && devEnvironments[f.env] {
			severity = SeverityLow
			fix = "Expected with APP_ENV=" + f.facts["APP_ENV"] + ". In production: " + fix
		}
		f.add(Recommendation{ID: rule.id, Severity: severity, Title: rule.title,
			Detail: rule.detail + f.costs(spent[i]) + ".", Fix: fix, ImpactNs: f.perRequest(spent[i])})
	}
}
