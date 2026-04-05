# Nebula — PHP Sampling Profiler

Nebula est un profiler PHP par **sampling** composé de 3 briques :

1. **Probe PHP (C)** : capture périodiquement la stack Zend.
2. **Agent Go** : lit les événements depuis la mémoire partagée et expose une API JSON (`/profile`).
3. **UI Web (HTML + D3)** : affiche l’arbre d’appels/flamegraph à partir de l’API.

---

## 1) Vue d’ensemble de l’architecture

```text
[Projet PHP]
   └─ extension nebula.so (probe)
         └─ écrit dans /dev/shm/nebula_shm

[nebula-agent]
   └─ lit /dev/shm/nebula_shm
   └─ agrège
   └─ expose http://<host>:8082/profile

[UI statique]
   └─ fetch http://<host>:8082/profile
   └─ affiche le call tree
```

Le profiling est activé à la requête via :
- header HTTP `X-Nebula-Profile` (interne: `HTTP_X_NEBULA_PROFILE`),
- ou variable d’environnement `NEBULA_PROFILE` non vide.

---

## 2) Structure du repo

```text
probe/   extension PHP (C)
agent/   service d’ingestion + API (Go)
ui/      interface web statique
app/     mini app de test PHP
```

---

## 3) Démarrage rapide (Docker)

### Prérequis
- Docker
- Docker Compose

### Lancer l’agent

```bash
docker compose build agent
docker compose up agent
```

L’API est disponible sur `http://localhost:8082/profile`.

### Builder les probes PHP

```bash
# PHP 8.2
docker compose --profile php82 run --rm probe-php82

# PHP 8.3
docker compose --profile php83 run --rm probe-php83
```

Artifacts générés dans `dist/` :
- `dist/nebula-php82.so`
- `dist/nebula-php83.so`

### Ouvrir l’UI

Ouvrir `ui/index.html` dans un navigateur.

> L’UI appelle par défaut `http://localhost:8082/profile`.

---

## 4) Packaging (artifacts distribuables)

Un `Makefile` est fourni pour produire un package prêt à distribuer (probes + agent binaire).

### Commandes utiles

```bash
make help
make probe-all
make agent-binary
make package VERSION=0.1.0
```

Le package produit :
- `packages/nebula-0.1.0.tar.gz`

Contenu :
- `nebula-php82.so`
- `nebula-php83.so`
- `nebula-agent-linux-amd64`

---

## 5) Installation sur une VM existante (projet PHP déjà en place)

Cette section répond au cas : *« j’ai une VM avec PHP et un projet déjà déployé »*.

## 5.1. Installer la probe (`nebula.so`)

### Option A — compiler sur la VM

Prérequis (Ubuntu/Debian, à adapter selon distro) :

```bash
sudo apt update
sudo apt install -y php-dev php-pear build-essential autoconf
```

Compilation :

```bash
cd /path/to/nebula/probe
phpize
./configure --enable-nebula
make -j"$(nproc)"
```

Le module compilé est généralement dans :
- `probe/modules/nebula.so`

Copie dans le répertoire d’extensions PHP :

```bash
sudo cp modules/nebula.so "$(php-config --extension-dir)/nebula.so"
```

Activer l’extension :

```bash
echo 'extension=nebula.so' | sudo tee /etc/php/8.2/mods-available/nebula.ini
sudo phpenmod nebula
```

> Ajuster `8.2` selon votre version PHP.

### Option B — utiliser un artifact précompilé

Si vous avez déjà `nebula-php82.so`/`nebula-php83.so` depuis le package :

```bash
sudo cp nebula-php82.so "$(php-config --extension-dir)/nebula.so"
```

Puis créer/activer `nebula.ini` comme ci-dessus.

## 5.2. Redémarrer PHP-FPM / Apache

Selon votre stack :

```bash
# PHP-FPM
sudo systemctl restart php8.2-fpm

# ou Apache
sudo systemctl restart apache2
```

Vérification :

```bash
php -m | grep -i nebula
```

---

## 5.3. Installer et lancer l’agent

### Avec le binaire packagé

```bash
chmod +x nebula-agent-linux-amd64
sudo mv nebula-agent-linux-amd64 /usr/local/bin/nebula-agent
```

Lancer manuellement :

```bash
nebula-agent
```

L’agent écoute sur `:8082` et lit `/dev/shm/nebula_shm`.

### Service systemd (recommandé en VM)

Créer `/etc/systemd/system/nebula-agent.service` :

```ini
[Unit]
Description=Nebula Agent
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/nebula-agent
Restart=always
RestartSec=2
User=www-data
Group=www-data

[Install]
WantedBy=multi-user.target
```

Activer :

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now nebula-agent
sudo systemctl status nebula-agent
```

---

## 5.4. Installer l’UI pour y accéder depuis ton poste

L’UI est un simple fichier statique (`ui/index.html`).

### Option simple
- Copier `ui/index.html` dans votre serveur web (Nginx/Apache/Caddy).
- Exposer le port de l’agent (`8082`) ou proxifier `/profile` vers `127.0.0.1:8082`.

Exemple Nginx (proxy API) :

```nginx
location /profile {
  proxy_pass http://127.0.0.1:8082/profile;
}
```

Puis adapter l’UI pour appeler votre URL d’API (au lieu de `localhost:8082` si nécessaire).

### Option tunnel SSH (sans exposer 8082 publiquement)

Depuis votre machine locale :

```bash
ssh -L 8082:127.0.0.1:8082 user@vm
```

Ensuite ouvrir l’UI localement ; elle pourra appeler `http://localhost:8082/profile`.

---

## 5.5. Déclencher un profil sur ton projet

Nebula profile uniquement les requêtes « marquées ».

### Via header HTTP

```bash
curl -H 'X-Nebula-Profile: 1' http://votre-app.local/
```

### Via variable d’environnement (CLI)

```bash
NEBULA_PROFILE=1 php /path/to/script.php
```

Puis ouvrir l’UI et cliquer sur **Load Profile**.

---

## 6) Vérifications / dépannage

- L’extension est chargée ?
  ```bash
  php -m | grep -i nebula
  ```
- L’agent tourne ?
  ```bash
  curl http://127.0.0.1:8082/profile
  ```
- La mémoire partagée existe ?
  ```bash
  ls -lh /dev/shm | grep nebula
  ```

Si l’UI reste vide :
1. vérifier que des requêtes sont bien déclenchées avec `X-Nebula-Profile: 1`,
2. vérifier que l’URL API appelée par l’UI pointe vers la bonne machine,
3. vérifier les logs de `nebula-agent`.

---

## 7) Développement local sans Docker

### Probe

```bash
cd probe
phpize
./configure --enable-nebula
make -j
```

### Agent

```bash
cd agent
go run .
```

### Smoke test

```bash
php -d extension=/workspace/nebula/probe/modules/nebula.so -r '
function hot() { for ($i = 0; $i < 5000000; $i++) { sqrt($i); } }
hot();
'
```

