# Agent image, multi-architecture without emulation: Go cross-compiles on the build platform.
#   docker build -f docker/agent.Dockerfile -t nebula-agent .
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY agent/ ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/nebula-agent ./cmd/nebula-agent && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/nebula ./cmd/nebula

FROM gcr.io/distroless/static-debian12
COPY --from=build /out/nebula-agent /out/nebula /usr/bin/
# Inside a container the interface must listen on every interface; publish it on 127.0.0.1 only.
# Profiles are saved in /var/lib/nebula: mount a volume there to keep them when the container is replaced.
ENV NEBULA_DATA_DIR=/var/lib/nebula
ENTRYPOINT ["/usr/bin/nebula-agent", "-socket", "/run/nebula/nebula.sock", "-listen", "0.0.0.0:8082"]
