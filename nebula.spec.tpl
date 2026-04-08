Name:           nebula
Version:        __VERSION__
Release:        1%{?dist}
Summary:        Nebula — PHP sampling profiler (probe + agent + UI)
License:        MIT
URL:            https://github.com/yourorg/nebula
Source0:        nebula-__VERSION__.tar.gz
BuildArch:      x86_64

%description
Nebula est un profiler PHP par échantillonnage.
Il est composé de :
  - nebula.so     : extension PHP (probe C)
  - nebula-agent  : daemon Go qui lit la mémoire partagée et expose /profile
  - nebula-ui.html: interface web standalone (aucune dépendance)

%prep
%setup -q

%install
rm -rf %{buildroot}

# Binaire agent
install -Dm755 nebula-agent %{buildroot}/usr/local/bin/nebula-agent

# UI standalone
install -Dm644 nebula-ui.html %{buildroot}/usr/share/nebula/index.html

# Probes PHP (les deux versions, l'admin choisit laquelle activer)
install -Dm644 nebula-php82.so %{buildroot}/usr/share/nebula/nebula-php82.so
install -Dm644 nebula-php83.so %{buildroot}/usr/share/nebula/nebula-php83.so

# Unit systemd pour l'agent
mkdir -p %{buildroot}/etc/systemd/system
cat > %{buildroot}/etc/systemd/system/nebula-agent.service << 'EOF'
[Unit]
Description=Nebula Profiler Agent
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/nebula-agent
Restart=on-failure
RestartSec=2
User=nebula
Group=nebula
Environment=NEBULA_CORS_ORIGIN=*

[Install]
WantedBy=multi-user.target
EOF

%pre
# Créer l'utilisateur système dédié si absent
getent group nebula  >/dev/null || groupadd -r nebula
getent passwd nebula >/dev/null || useradd -r -g nebula -s /sbin/nologin \
    -c "Nebula profiler agent" nebula

%post
systemctl daemon-reload ||:

%preun
if [ $1 -eq 0 ]; then
    systemctl stop nebula-agent ||:
    systemctl disable nebula-agent ||:
fi

%postun
systemctl daemon-reload ||:

%files
/usr/local/bin/nebula-agent
/usr/share/nebula/index.html
/usr/share/nebula/nebula-php82.so
/usr/share/nebula/nebula-php83.so
/etc/systemd/system/nebula-agent.service

%changelog
* $(date "+%a %b %d %Y") Nebula Build System <build@nebula> - __VERSION__-1
- Release __VERSION__
