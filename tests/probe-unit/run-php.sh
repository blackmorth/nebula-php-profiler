#!/bin/sh
# Builds and runs the probe's unit tests that need PHP's headers (the watch table, frames and samples), in a PHP
# container.
# The engine symbols watches.c refers to are stubs (engine_stubs.c): the tests do not reach them.
# Usage: tests/probe-unit/run-php.sh [PHP version] (from the repository); needs Docker.
set -eu
docker run --rm -v "$(pwd):/src:ro" "php:${1:-8.5}-cli" sh -c '
  cc -std=gnu11 -Wall -Wextra -Werror -Wno-unused-parameter -g -fsanitize=address,undefined -fno-omit-frame-pointer \
    $(php-config --includes) -c /src/tests/probe-unit/watches_test.c -o /tmp/watches_test.o
  cc -std=gnu11 -Wall -Wextra -Werror -g -fsanitize=address,undefined $(php-config --includes) \
    -c /src/probe/watches.c -o /tmp/watches.o
  cc -std=gnu11 -Wall -Wextra -Werror -c /src/tests/probe-unit/engine_stubs.c -o /tmp/engine_stubs.o
  cc -fsanitize=address,undefined -o /tmp/watches_test /tmp/watches_test.o /tmp/watches.o /tmp/engine_stubs.o
  /tmp/watches_test
  # stack.c with the real protocol.c; the test defines the sampler and engine functions they call.
  for unit in stack protocol; do
    cc -std=gnu11 -Wall -Wextra -Werror -g -fsanitize=address,undefined $(php-config --includes) \
      -c /src/probe/$unit.c -o /tmp/$unit.o
  done
  cc -std=gnu11 -Wall -Wextra -Werror -Wno-unused-parameter -g -fsanitize=address,undefined -fno-omit-frame-pointer \
    $(php-config --includes) -c /src/tests/probe-unit/stack_test.c -o /tmp/stack_test.o
  cc -fsanitize=address,undefined -o /tmp/stack_test /tmp/stack_test.o /tmp/stack.o /tmp/protocol.o
  /tmp/stack_test
'
