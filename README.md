# Nebula — PHP Sampling Profiler

Nebula est un profiler PHP moderne basé sur le sampling, inspiré de Blackfire, Tideways et Pyroscope.

## Architecture

- Probe PHP (extension C)
- Shared memory ring buffer
- Agent Go (ingestion + agrégation)
- UI Web (Speedscope)

## Objectif

Avoir un profiler utilisable en 1 semaine, avec :
- sampling SIGPROF
- stack Zend
- flamegraph
- UI simple mais fonctionnelle

## Structure

```
probe/   → extension PHP
agent/   → agent Go
ui/      → interface web
```

## Build local (sans Docker)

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
go run main.go
```

### Smoke test PHP (local)

Le sampler utilise `ITIMER_PROF` (temps **CPU**). Un script basé uniquement sur `usleep()` peut produire peu ou pas d'événements.

1) Build de l'extension (exemple local) :
```bash
cd probe
phpize
./configure --enable-nebula
make -j
```

2) Dans un terminal, lancer l'agent :
```bash
cd agent
go run .
```

3) Dans un autre terminal, lancer un script PHP avec l'extension chargée :
```bash
php -d extension=/workspace/nebula/probe/modules/nebula.so -r '
function hot() { for ($i = 0; $i < 5000000; $i++) { sqrt($i); } }
hot();
'
```

Tu dois voir l'agent imprimer des lignes `ts=... hash=0x...` puis un compteur `Read N events last second`.

### UI
Ouvrir `ui/index.html` dans un navigateur.

## Docker

Le projet inclut une stack Docker pour :
- builder la probe avec une version PHP au choix (8.2 et 8.3 prêtes à l'emploi),
- builder + exécuter l'agent en Go 1.22.

### 1) Build et run de l'agent Go 1.22

```bash
docker compose build agent
docker compose up agent
```

### 2) Build de la probe PHP

Les builds déposent l'extension compilée dans `./dist`.

#### PHP 8.2
```bash
docker compose --profile php82 run --rm probe-php82
```

#### PHP 8.3
```bash
docker compose --profile php83 run --rm probe-php83
```

Fichiers générés :
- `dist/nebula-php82.so`
- `dist/nebula-php83.so`

> Tu peux aussi n'utiliser qu'un seul profil selon ton besoin.
