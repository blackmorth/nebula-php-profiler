Name:           nebula-profiler
Version:        __VERSION__
Release:        1%{?dist}
Summary:        PHP sampling profiler — agent + probe + UI
License:        MIT
URL:            https://github.com/yourorg/nebula
Source0:        nebula-__VERSION__.tar.gz
BuildArch:      %{_target_cpu}

# Pas de dépendances binaires — l'extension PHP est installée manuellement
# car le nom du paquet php-devel varie selon la distro et la version PHP.
Requires(pre):  shadow-utils
Requires(post): systemd
Requires(preun): systemd
Requires(postun): systemd

%description
Nebula profiles PHP applications with near-zero overhead using wall-time
sampling at configurable intervals (default 1ms) and call counting via
the Zend Observer API (PHP 8.0+).

Components:
  nebula-agent     Go daemon — reads from Unix socket, exposes /profile API
  nebula-phpXY.so  PHP extension (probe) for PHP 8.1 / 8.2 / 8.3 / 8.4
  index.html       Standalone web UI (flamegraph + call tree)

%prep
%setup -q -n nebula-__VERSION__

%install
rm -rf %{buildroot}

install -Dm755 nebula-agent \
    %{buildroot}/usr/local/bin/nebula-agent

install -Dm644 nebula-ui.html \
    %{buildroot}/usr/share/nebula/index.html

for so in nebula-php*.so; do
    install -Dm644 "$so" %{buildroot}/usr/share/nebula/"$so"
done

install -Dm644 nebula.ini \
    %{buildroot}/usr/share/nebula/nebula.ini.example

install -Dm644 nebula-agent.service \
    %{buildroot}/usr/lib/systemd/system/nebula-agent.service

install -dm755 %{buildroot}/run/nebula

%pre
getent group  nebula > /dev/null || groupadd -r nebula
getent passwd nebula > /dev/null || \
    useradd -r -g nebula -s /sbin/nologin \
        -d /var/lib/nebula \
        -c "Nebula profiler agent" nebula

%post
%systemd_post nebula-agent.service
install -d -m 755 -o nebula -g nebula /run/nebula 2>/dev/null || true

if [ $1 -eq 1 ]; then
    systemctl enable --now nebula-agent 2>/dev/null || true
    echo ""
    echo "╔══════════════════════════════════════════════════════╗"
    echo "║  Nebula Agent installé et démarré sur :8082          ║"
    echo "║                                                      ║"
    echo "║  Prochaine étape : activer la probe PHP              ║"
    echo "║  sudo cp /usr/share/nebula/nebula-phpXY.so \\         ║"
    echo "║      \$(php-config --extension-dir)/nebula.so         ║"
    echo "╚══════════════════════════════════════════════════════╝"
    echo ""
fi

%preun
%systemd_preun nebula-agent.service

%postun
%systemd_postun_with_restart nebula-agent.service

%files
/usr/local/bin/nebula-agent
/usr/share/nebula/index.html
/usr/share/nebula/nebula-php*.so
/usr/share/nebula/nebula.ini.example
/usr/lib/systemd/system/nebula-agent.service
%ghost /run/nebula

%changelog
* __DATE__ Nebula Build System <build@nebula> - __VERSION__-1
- Release __VERSION__
