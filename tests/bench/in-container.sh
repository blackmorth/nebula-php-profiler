#!/bin/sh
# Median of 7 runs of workload.php under several configurations, in microseconds.
set -eu
cp -r /src/probe /tmp/probe && cd /tmp/probe && phpize >/dev/null && ./configure --enable-nebula >/dev/null && make >/dev/null 2>&1
/agent -socket /tmp/nebula.sock >/dev/null 2>&1 &
sleep 0.5
ext="-d extension=/tmp/probe/modules/nebula.so -d nebula.socket_path=/tmp/nebula.sock"
median() { sort -n | sed -n 4p; }
run() { label=$1; shift; for i in 1 2 3 4 5 6 7; do "$@" /src/tests/bench/workload.php; done | median | xargs printf "%-58s %8s us\n" "$label"; }
run "without the extension" php
run "loaded, request not profiled, io_events=0" php $ext -d nebula.call_stats=0 -d nebula.io_events=0
run "loaded, request not profiled, call_stats=0" php $ext -d nebula.call_stats=0
run "loaded, request not profiled, call_stats=1" php $ext -d nebula.call_stats=1
run "profiled, call_stats=0, 1 ms interval" env NEBULA_PROFILE=1 php $ext -d nebula.call_stats=0
run "profiled, call_stats=1, 1 ms interval" env NEBULA_PROFILE=1 php $ext -d nebula.call_stats=1
run "profiled, call_stats=0, 10 ms interval" env NEBULA_PROFILE=1 php $ext -d nebula.call_stats=0 -d nebula.sample_interval_us=10000
