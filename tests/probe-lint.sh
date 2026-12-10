#!/bin/sh
# Static analysis of the probe with cppcheck, in a PHP container for the engine's headers. Any finding fails.
# A finding that is wrong is silenced on its line with "// cppcheck-suppress <id>" and a comment saying why.
# Usage: tests/probe-lint.sh (from the repository); needs Docker.
set -eu
docker run --rm -v "$(pwd)/probe:/src:ro" php:8.5-zts sh -c '
  apt-get update -qq >/dev/null && apt-get install -y -qq cppcheck >/dev/null
  cppcheck --version
  cd /src && cppcheck --enable=warning,style,performance,portability --check-level=exhaustive --inline-suppr \
    --error-exitcode=1 --quiet -D__GNUC__ -DZTS $(php-config --includes) \
    --suppress=missingIncludeSystem "--suppress=*:/usr/local/include/*" -j"$(nproc)" *.c
'
