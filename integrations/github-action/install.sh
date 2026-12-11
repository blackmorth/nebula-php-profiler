#!/bin/bash
# Puts the nebula command of the wanted version on the runner and gives its path as the "nebula" output.
set -euo pipefail
dir=$RUNNER_TEMP/nebula-action
mkdir -p "$dir"

version=${VERSION#v}
if [ -z "$version" ] && [[ $ACTION_REF =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
	version=${ACTION_REF#v}
fi
if [ -z "$version" ]; then
	(cd "$GITHUB_ACTION_PATH/../../agent" && CGO_ENABLED=0 go build -o "$dir/nebula" ./cmd/nebula)
else
	case $(uname -m) in
	x86_64) arch=amd64 ;;
	aarch64) arch=arm64 ;;
	*) echo "::error::no nebula command for $(uname -m)"; exit 1 ;;
	esac
	base=https://github.com/blackmorth/nebula-php-profiler/releases/download/v$version
	curl -fsSL -o "$dir/nebula-linux-$arch" "$base/nebula-linux-$arch"
	curl -fsSL -o "$dir/SHA256SUMS" "$base/SHA256SUMS"
	(cd "$dir" && grep " nebula-linux-$arch\$" SHA256SUMS | sha256sum -c --quiet)
	mv "$dir/nebula-linux-$arch" "$dir/nebula"
	chmod +x "$dir/nebula"
fi
echo "nebula=$dir/nebula" >>"$GITHUB_OUTPUT"
