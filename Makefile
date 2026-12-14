# Nebula PHP Profiler. Every target runs in Docker or with Go; nothing is installed on the host.
VERSION  ?= dev
PHP      ?= 8.4
PHPS     ?= 8.2 8.3 8.4 8.5

.PHONY: help test lint probe-lint probe-test probe-memcheck integration integration-frankenphp http-client-test services-test browser-test bench agent probe probes browser demo demo-down clean

help:
	@echo "make test          Go unit tests"
	@echo "make lint          gofmt, go vet and staticcheck"
	@echo "make probe-lint    cppcheck on the probe (Docker)"
	@echo "make probe-memcheck  a profiled script under Valgrind (Docker)"
	@echo "make probe-test    unit tests of the probe's C, with sanitizers (Docker)"
	@echo "make integration   end-to-end tests against PHP $(PHPS) (Docker)"
	@echo "make integration-frankenphp  end-to-end tests with FrankenPHP, classic and worker mode (Docker)"
	@echo "make http-client-test  profiles of called services through Guzzle and Symfony HttpClient (Docker)"
	@echo "make services-test    Redis, Memcached and AMQP commands, against real servers (Docker)"
	@echo "make browser-test  the browser extension in Chromium against PHP 8.5 (Docker, Node, Playwright)"
	@echo "make bench         overhead of the probe on PHP $(PHP) (Docker)"
	@echo "make agent         agent binaries for linux amd64 and arm64 in dist/agent"
	@echo "make probe         nebula.so for PHP $(PHP) in dist/probe (Docker)"
	@echo "make probes        nebula.so for PHP $(PHPS)"
	@echo "make browser       the browser extension as zips in dist, one for Firefox and one for Chrome"
	@echo "make demo          demo shop with the profiler: http://localhost:8080 and http://localhost:8082"

test:
	cd agent && go test ./...

# Pinned so that CI and every machine run the same checks.
STATICCHECK ?= go run honnef.co/go/tools/cmd/staticcheck@v0.8.2

lint:
	@test -z "$$(gofmt -l agent)" || { gofmt -l agent; echo "run gofmt -w agent"; exit 1; }
	cd agent && go vet ./...
	cd agent && $(STATICCHECK) ./...

# Unit tests of the probe's C under AddressSanitizer and UBSan: the protocol, the trigger, the counters, the errors and the JIT modes natively, the watch table against
# PHP's headers (Docker).
CC ?= cc
probe-test:
	mkdir -p dist/test
	$(CC) -std=c11 -Wall -Wextra -Werror -g -fsanitize=address,undefined -fno-omit-frame-pointer \
		-o dist/test/protocol_test tests/probe-unit/protocol_test.c probe/protocol.c
	dist/test/protocol_test
	$(CC) -std=c11 -Wall -Wextra -Werror -g -fsanitize=address,undefined -fno-omit-frame-pointer \
		-o dist/test/trigger_test tests/probe-unit/trigger_test.c probe/trigger.c
	dist/test/trigger_test
	$(CC) -std=c11 -Wall -Wextra -Werror -g -fsanitize=address,undefined -fno-omit-frame-pointer \
		-o dist/test/metrics_test tests/probe-unit/metrics_test.c probe/metrics.c probe/protocol.c
	dist/test/metrics_test
	$(CC) -std=c11 -Wall -Wextra -Werror -g -fsanitize=address,undefined -fno-omit-frame-pointer \
		-o dist/test/errors_test tests/probe-unit/errors_test.c probe/errors.c probe/protocol.c
	dist/test/errors_test
	$(CC) -std=c11 -Wall -Wextra -Werror -g -fsanitize=address,undefined -fno-omit-frame-pointer \
		-o dist/test/jit_test tests/probe-unit/jit_test.c probe/jit.c
	dist/test/jit_test
	tests/probe-unit/run-php.sh 8.2
	tests/probe-unit/run-php.sh 8.5

# A profiled script under Valgrind, NTS and ZTS, PHP's allocator off: memory errors and leaks fail (Docker).
probe-memcheck:
	tests/probe-unit/memcheck.sh

# cppcheck on the probe's C (Docker). The probe's build itself runs GCC's analyzer, in the integration tests.
probe-lint:
	tests/probe-lint.sh

integration:
	tests/integration/run.sh $(PHPS)

integration-frankenphp:
	tests/integration/frankenphp/run.sh

bench:
	tests/bench/run.sh $(PHP)

agent:
	@mkdir -p dist/agent
	for arch in amd64 arm64; do \
		(cd agent && CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath \
			-ldflags="-s -w -X main.version=$(VERSION)" -o ../dist/agent/nebula-agent-linux-$$arch ./cmd/nebula-agent && \
		 CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath \
			-ldflags="-s -w -X main.version=$(VERSION)" -o ../dist/agent/nebula-linux-$$arch ./cmd/nebula) || exit 1; \
	done

probe:
	docker build -f probe/Dockerfile --build-arg PHP_VERSION=$(PHP) --output type=local,dest=dist/probe/php$(PHP) probe
	mv dist/probe/php$(PHP)/nebula.so dist/probe/nebula-php$(PHP)-$$(uname -m).so
	rmdir dist/probe/php$(PHP)

probes:
	for v in $(PHPS); do $(MAKE) probe PHP=$$v || exit 1; done

http-client-test:
	tests/http-client/run.sh

services-test:
	tests/integration/services/run.sh

browser-test:
	tests/browser/run.sh

browser:
	@mkdir -p dist
	cd browser && python3 -m zipfile -c ../dist/nebula-browser-extension.zip manifest.json *.js *.html *.css icons
	rm -rf dist/chrome && packaging/chrome-extension.sh dist/chrome
	cd dist/chrome && python3 -m zipfile -c ../nebula-chrome-extension.zip manifest.json *.js *.html *.css icons

demo:
	docker compose -f examples/demo/docker-compose.yml up -d --build

demo-down:
	docker compose -f examples/demo/docker-compose.yml down -v

clean:
	rm -r dist
