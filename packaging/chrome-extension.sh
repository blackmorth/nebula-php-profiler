#!/bin/sh
# The browser extension as the Chrome Web Store wants it: packaging/chrome-extension.sh DIRECTORY
# Same files as browser/, with a manifest free of the keys only Firefox reads, which Chrome reports as errors or
# warnings on its extensions page.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$1"
cp -R "$root"/browser/*.js "$root"/browser/*.html "$root"/browser/*.css "$root/browser/icons" "$1/"
python3 - "$root/browser/manifest.json" "$1/manifest.json" <<'PY'
import json, sys
with open(sys.argv[1]) as source:
    manifest = json.load(source)
del manifest['browser_specific_settings'], manifest['background']['scripts']
manifest['minimum_chrome_version'] = '120'
with open(sys.argv[2], 'w') as target:
    json.dump(manifest, target, indent=2)
    target.write('\n')
PY
