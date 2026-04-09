# ── Builder ───────────────────────────────────────────────────────────────────
FROM golang:1.22 AS build
WORKDIR /src

COPY agent/go.mod agent/go.sum ./
RUN go mod download

# Copier uniquement les fichiers Go de l'agent
# (ring.go et shm.go sont conservés vides pour la compatibilité git)
COPY agent/*.go ./

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/nebula-agent .

# ── Image finale distroless ────────────────────────────────────────────────────
FROM gcr.io/distroless/base-debian12
COPY --from=build /out/nebula-agent /usr/local/bin/nebula-agent

ENTRYPOINT ["/usr/local/bin/nebula-agent"]
CMD ["--socket", "/run/nebula/nebula.sock"]