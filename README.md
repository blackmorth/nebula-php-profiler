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

## Build

### Probe
```
cd probe
phpize
./configure --enable-nebula
make -j
```

### Agent
```
cd agent
go run main.go
```

### UI
Ouvrir `ui/index.html` dans un navigateur.