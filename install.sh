#!/bin/sh
# Installs Nebula PHP Profiler: the agent and the PHP extension, from the GitHub release.
#
#   curl -fsSL https://raw.githubusercontent.com/blackmorth/nebula-php-profiler/main/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --php /usr/bin/php8.3 --version v1.1.0
#
# Options:
#   --version vX.Y.Z   release to install (default: the latest)
#   --php PATH         PHP binary whose extension is installed (default: php in PATH); repeat for several
#   --agent-only       install only the agent
#   --probe-only       install only the extension (the agent runs elsewhere on this machine, e.g. Docker)
#   --dry-run          print what would be done
#
# Files are checked against the release's SHA256SUMS before anything is installed.
set -eu

REPO="blackmorth/nebula-php-profiler"
version=""
phps=""
agent=1
probe=1
dry_run=0

# Colours only on a terminal: piped into a log, escape codes are noise.
if [ -t 1 ]; then bold='\033[1m' yellow='\033[33m' red='\033[31m' plain='\033[0m'; else bold='' yellow='' red='' plain=''; fi
say()  { printf "${bold}==>${plain} %s\n" "$*"; }
warn() { printf "${yellow}warning:${plain} %s\n" "$*" >&2; }
die()  { printf "${red}error:${plain} %s\n" "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
    case "$1" in
        --version)    version="$2"; shift 2 ;;
        --php)        phps="$phps $2"; shift 2 ;;
        --agent-only) probe=0; shift ;;
        --probe-only) agent=0; shift ;;
        --dry-run)    dry_run=1; shift ;;
        -h|--help)    sed -n '2,15p' "$0" 2>/dev/null || true; exit 0 ;;
        *)            die "unknown option $1 (see --help)" ;;
    esac
done

# Runs a command as root, through sudo when needed.
as_root() {
    if [ "$dry_run" = 1 ]; then
        echo "    would run: $*"
        return 0
    fi
    if [ "$(id -u)" = 0 ]; then
        "$@"
    elif command -v sudo >/dev/null 2>&1; then
        sudo "$@"
    else
        die "run as root, or install sudo"
    fi
}

fetch() { # url destination
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL --retry 3 -o "$2" "$1"
    elif command -v wget >/dev/null 2>&1; then
        wget -q -O "$2" "$1"
    else
        die "curl or wget is needed"
    fi
}

# --- platform -------------------------------------------------------------------------------------------

[ "$(uname -s)" = Linux ] || die "Nebula runs on Linux only (the probe uses Linux clocks and Unix sockets)"
case "$(uname -m)" in
    x86_64|amd64)  arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die "unsupported architecture $(uname -m): amd64 and arm64 are built" ;;
esac

if [ "$probe" = 1 ]; then
    # The released extensions are built against glibc 2.34; musl (Alpine) needs a build from source.
    if ldd --version 2>&1 | grep -qi musl; then
        die "musl libc (Alpine): build the extension from source, see the README"
    fi
    glibc=$(getconf GNU_LIBC_VERSION 2>/dev/null | awk '{print $2}')
    if [ -n "$glibc" ] && [ "$(printf '%s\n2.34\n' "$glibc" | sort -V | head -1)" != 2.34 ]; then
        die "glibc $glibc is older than 2.34: build the extension from source, see the README"
    fi
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if [ -z "$version" ]; then
    # The latest release redirects to its tag; no API call, so no rate limit.
    if command -v curl >/dev/null 2>&1; then
        url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")
    else
        url=$(wget -q --max-redirect=5 -S -O /dev/null "https://github.com/$REPO/releases/latest" 2>&1 | awk '/Location:/ {print $2}' | tail -1)
    fi
    version=${url##*/}
    case "$version" in v*) ;; *) die "cannot find the latest release (got '$url')" ;; esac
fi
base="https://github.com/$REPO/releases/download/$version"
say "Nebula PHP Profiler $version, linux-$arch"

fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS" || die "release $version not found"

download() { # asset name -> path of the checked file
    fetch "$base/$1" "$tmp/$1" || die "cannot download $1"
    expected=$(awk -v f="$1" '$2 == f {print $1}' "$tmp/SHA256SUMS")
    [ -n "$expected" ] || die "$1 is not listed in SHA256SUMS"
    actual=$(sha256sum "$tmp/$1" | awk '{print $1}')
    [ "$expected" = "$actual" ] || die "checksum mismatch for $1"
    echo "$tmp/$1"
}

# --- agent ----------------------------------------------------------------------------------------------

if [ "$agent" = 1 ]; then
    v=${version#v}
    if command -v dpkg >/dev/null 2>&1 && command -v apt-get >/dev/null 2>&1; then
        say "Installing the agent (deb package, systemd service nebula-agent)"
        pkg=$(download "nebula-agent_${v}_${arch}.deb")
        as_root apt-get install -y -qq "$pkg" >/dev/null
    elif command -v rpm >/dev/null 2>&1 && { command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1; }; then
        say "Installing the agent (rpm package, systemd service nebula-agent)"
        rpm_arch=x86_64; [ "$arch" = arm64 ] && rpm_arch=aarch64
        pkg=$(download "nebula-agent-${v}-1.${rpm_arch}.rpm")
        if command -v dnf >/dev/null 2>&1; then as_root dnf install -y -q "$pkg"; else as_root yum install -y -q "$pkg"; fi
    else
        say "Installing the agent to /usr/local/bin (no package manager found: start it yourself)"
        bin=$(download "nebula-agent-linux-$arch")
        as_root install -m 0755 "$bin" /usr/local/bin/nebula-agent
        warn "no service installed: run 'nebula-agent' (socket /run/nebula/nebula.sock, interface 127.0.0.1:8082)"
    fi
fi

# --- extension ------------------------------------------------------------------------------------------

# Enables the extension for every SAPI of one PHP: Debian's phpenmod when present, else the scan directory.
enable_extension() { # php binary, php version
    ini_body="; Nebula PHP Profiler, see https://github.com/$REPO#settings
extension=nebula.so
nebula.socket_path=/run/nebula/nebula.sock
; In production, set a key: the X-Nebula-Profile header must then carry it.
nebula.trigger_key=
nebula.sample_rate=0
"
    if command -v phpenmod >/dev/null 2>&1 && [ -d "/etc/php/$2/mods-available" ]; then
        printf '%s' "$ini_body" > "$tmp/nebula.ini"
        as_root install -m 0644 "$tmp/nebula.ini" "/etc/php/$2/mods-available/nebula.ini"
        as_root phpenmod -v "$2" nebula
        return
    fi
    # PHP 8.5 quotes the paths it prints, earlier versions do not.
    scan=$("$1" --ini 2>/dev/null | sed -n 's/^Scan for additional .ini files in: *//p' | tr -d '"')
    if [ -z "$scan" ] || [ "$scan" = "(none)" ]; then
        warn "$1 reads no conf.d directory: add 'extension=nebula.so' to $("$1" --ini | sed -n 's/^Loaded Configuration File: *//p' | tr -d '"')"
        return
    fi
    # Several directories may be listed (PHP_INI_SCAN_DIR): the first one is PHP's own.
    scan=${scan%%:*}
    printf '%s' "$ini_body" > "$tmp/nebula.ini"
    as_root install -m 0644 "$tmp/nebula.ini" "$scan/50-nebula.ini"
}

reload_hints=""
if [ "$probe" = 1 ]; then
    [ -n "$phps" ] || phps=$(command -v php || true)
    [ -n "$phps" ] || die "no php found in PATH: pass --php /path/to/php, or use --agent-only"
    for php in $phps; do
        [ -x "$php" ] || die "$php is not an executable"
        info=$("$php" -n -r 'echo PHP_MAJOR_VERSION, ".", PHP_MINOR_VERSION, " ", PHP_ZTS, " ", ini_get("extension_dir");')
        phpv=${info%% *}; rest=${info#* }; zts=${rest%% *}; extdir=${rest#* }
        case "$phpv" in 8.2|8.3|8.4|8.5) ;; *) die "$php is PHP $phpv: releases are built for PHP 8.2 to 8.5" ;; esac

        # Thread-safe PHP (FrankenPHP, Apache worker MPM) loads only a thread-safe build.
        variant=""; [ "$zts" = 1 ] && variant="-zts"
        say "Installing the extension for PHP $phpv${variant:+ (thread-safe)} ($php)"
        so=$(download "nebula-php$phpv$variant-linux-$arch.so")
        as_root install -m 0644 "$so" "$extdir/nebula.so"
        enable_extension "$php" "$phpv"
        if [ "$dry_run" = 0 ] && ! "$php" -m 2>/dev/null | grep -qx nebula; then
            warn "PHP $phpv does not load nebula: check '$php --ini'"
        fi
        for unit in "php$phpv-fpm" php-fpm; do
            if systemctl list-unit-files "$unit.service" >/dev/null 2>&1 && systemctl list-unit-files "$unit.service" | grep -q "^$unit"; then
                reload_hints="$reload_hints\n    sudo systemctl reload $unit"
                break
            fi
        done
    done
fi

# --- next steps -----------------------------------------------------------------------------------------

say "Done"
if [ -n "$reload_hints" ]; then
    printf 'Reload PHP-FPM so that its workers load the extension:%b\n' "$reload_hints"
fi
if [ "$probe" = 1 ]; then
    echo "Profile a request:   curl -H 'X-Nebula-Profile: 1' https://your-site/slow-page"
    echo "Profile a script:    NEBULA_PROFILE=1 php script.php"
fi
if [ "$agent" = 1 ]; then
    echo "Open the interface:  http://127.0.0.1:8082   (from another machine: ssh -L 8082:127.0.0.1:8082 this-server)"
else
    echo "Open the interface of the agent this extension writes to (in a container: the port it publishes)."
fi
