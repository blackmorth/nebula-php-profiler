# Nebula — PHP Sampling Profiler

Nebula profile vos applications PHP en production ou en développement **sans modifier votre code**. Il s'active à la requête via un header HTTP ou une variable d'environnement.

---

## Comment ça marche en 30 secondes

```
Votre app PHP
  └─ nebula.so (extension C)
        └─ échantillonne la callstack toutes les 1ms
        └─ envoie les échantillons sur un socket Unix (`/run/nebula/nebula.sock`)

nebula-agent (binaire Go, tourne en fond)
  └─ lit le socket Unix `/run/nebula/nebula.sock`
  └─ agrège les stacks
  └─ expose http://localhost:8082/profile

nebula-ui.html (page HTML, ouvrir dans le navigateur)
  └─ appelle /profile
  └─ affiche le call tree interactif
```

**Aucun daemon permanent côté PHP.** La probe ne fait rien si la requête n'est pas marquée.

---

## Installation rapide (bare-metal / VM)

### 1. Récupérer le package

```bash
# Depuis les releases GitHub
curl -L https://github.com/blackmorth/nebula/releases/latest/download/nebula-linux-amd64.tar.gz \
  | tar -xz -C /tmp/nebula
cd /tmp/nebula
```

Contenu :
```
nebula-php82.so       ← probe pour PHP 8.2
nebula-php83.so       ← probe pour PHP 8.3
nebula-agent          ← daemon collecteur
nebula-ui.html        ← interface web (fichier seul, aucune dépendance)
```

### 2. Installer la probe PHP

```bash
# Repérer le répertoire d'extensions de votre PHP
EXT_DIR=$(php-config --extension-dir)

# Choisir la bonne version (adapter 82 → 83 si besoin)
sudo cp nebula-php82.so "$EXT_DIR/nebula.so"

# Activer l'extension
echo 'extension=nebula.so' | sudo tee /etc/php/8.2/mods-available/nebula.ini
sudo phpenmod nebula          # Debian/Ubuntu avec PHP packagé
# ou manuellement :
# echo 'extension=nebula.so' >> /etc/php/8.2/fpm/php.ini

# Redémarrer PHP
sudo systemctl restart php8.2-fpm   # FPM
# sudo systemctl restart apache2    # mod_php
```

Vérification :
```bash
php -m | grep -i nebula
# → nebula
```

### 3. Installer et démarrer l'agent

```bash
sudo cp nebula-agent /usr/local/bin/nebula-agent
sudo chmod +x /usr/local/bin/nebula-agent

# Lancer manuellement (test rapide)
nebula-agent &
# L'agent écoute sur :8082 et lit /dev/shm/nebula_shm
```

Pour un démarrage automatique avec systemd :

```bash
sudo tee /etc/systemd/system/nebula-agent.service << 'UNIT'
[Unit]
Description=Nebula Profiler Agent
After=network.target

[Service]
ExecStart=/usr/local/bin/nebula-agent
Restart=on-failure
User=www-data

[Install]
WantedBy=multi-user.target
UNIT

sudo systemctl daemon-reload
sudo systemctl enable --now nebula-agent
```

### 4. Ouvrir l'UI

Ouvrir **`nebula-ui.html` directement dans votre navigateur** (double-clic ou `file://`).

L'UI appelle par défaut `http://localhost:8082/profile`. Si l'agent tourne sur une machine distante, modifier l'URL dans l'interface ou utiliser un tunnel SSH (voir plus bas).

---

## Installation via RPM (RHEL / CentOS / Fedora)

```bash
sudo rpm -ivh nebula-1.x.x-1.x86_64.rpm
```

Le RPM installe automatiquement :
- `/usr/local/bin/nebula-agent`
- `/usr/share/nebula/index.html` (UI)
- `/usr/share/nebula/nebula-php82.so` et `nebula-php83.so`
- `/etc/systemd/system/nebula-agent.service`

Puis activer la probe PHP manuellement (étape 2 ci-dessus, les `.so` sont dans `/usr/share/nebula/`).

---

## Déclencher un profil

Nebula ne profile **que les requêtes marquées**. Deux façons :

### Header HTTP (une requête à la fois)

```bash
curl -H 'X-Nebula-Profile: 1' http://votre-app.local/ma-page
```

Compatible avec tous les reverse proxies. Peut être ajouté dans les DevTools navigateur, Postman, ou un middleware de dev.

### Variable d'environnement (profiler tout le process)

```bash
NEBULA_PROFILE=1 php artisan queue:work
# ou dans /etc/php/8.2/fpm/pool.d/www.conf :
# env[NEBULA_PROFILE] = 1
```

Utile pour les jobs CLI, les workers, ou pour profiler toutes les requêtes d'un pool FPM dédié.

---

## Lire les résultats

1. Déclencher quelques requêtes marquées.
2. Ouvrir `nebula-ui.html` dans le navigateur.
3. Cliquer **Load Profile**.

L'UI affiche le call tree avec le temps wall-time cumulé par frame. Les nœuds sont triés par temps décroissant. Le tooltip de chaque nœud affiche le temps total (inclusif) et le temps propre (self).

Vous pouvez aussi interroger l'API directement :

```bash
curl http://localhost:8082/profile | jq '.tree'
```

---

## Machine distante : accès sans exposer le port 8082

L'agent écoute en local. Pour y accéder depuis votre poste :

```bash
ssh -L 8082:127.0.0.1:8082 user@votre-vm
```

Puis ouvrir `nebula-ui.html` localement — elle appellera `localhost:8082` qui est tunnelé vers la VM.

---

## Développement local avec Docker

Pour travailler sur Nebula lui-même (pas pour profiler votre app) :

```bash
# Démarrer la stack complète (PHP + Caddy + Agent)
make dev-up

# URLs disponibles :
#   App PHP de test → http://localhost:8080
#   UI              → http://localhost:8081
#   API agent       → http://localhost:8082/profile

# Arrêter
make dev-down
```

La stack Docker est réservée au développement de Nebula. Pour profiler votre propre application, utiliser l'installation bare-metal ci-dessus.

---

## Builder depuis les sources

### Prérequis

- Docker (pour compiler la probe C dans un environnement reproductible)
- Go 1.22+ (pour compiler l'agent localement si souhaité)
- `rpmbuild` pour la cible RPM : `sudo dnf install rpm-build`

### Commandes

```bash
make probe-all          # Compiler nebula.so pour PHP 8.2 et 8.3 → dist/
make agent-binary       # Compiler nebula-agent → dist/
make package-tar        # Tout builder + .tar.gz → packages/
make package-rpm        # Tout builder + .rpm   → packages/
make package            # Les deux
VERSION=1.2.3 make package   # Avec version explicite
```

### Structure du repo

```
probe/          Extension PHP en C (la sonde)
agent/          Agent Go (collecteur + API)
ui/             Interface web (index.html standalone)
app/            Mini app PHP de test
packaging/      nebula.spec.tpl (template RPM)
dist/           Artefacts compilés (gitignored)
packages/       Packages finaux .tar.gz / .rpm (gitignored)
```

---

## Dépannage

| Symptôme | Vérification |
|---|---|
| `php -m` ne liste pas nebula | `php --ini` pour trouver le bon php.ini ; vérifier que `extension_dir` pointe vers le bon dossier |
| L'UI reste vide | `curl localhost:8082/profile` — si erreur de connexion, l'agent n'est pas démarré |
| Pas de données dans le profil | Les requêtes ont-elles le header `X-Nebula-Profile: 1` ? Vérifier avec `curl -v` |
| `/run/nebula/nebula.sock` absent | L'agent n'a pas créé le socket — vérifier ses logs puis la conf `nebula.socket_path` |
| Agent refuse de démarrer | `journalctl -u nebula-agent -n 50` |

---

## Limitations connues

- La probe est **Linux uniquement** (utilise les sockets Unix pour transporter les échantillons).
- Le profiling est par **wall time**, pas CPU time — les attentes I/O apparaissent dans le profil.
- Les stacks PHP dépassant ~60 frames sont tronquées (marquées `[truncated]` dans l'UI).
- Un seul agent par instance de socket (par défaut `/run/nebula/nebula.sock`).
