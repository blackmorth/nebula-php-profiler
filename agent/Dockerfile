FROM golang:1.22 AS build
WORKDIR /src

COPY agent/go.mod agent/go.sum ./
RUN go mod download

COPY agent/ ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/nebula-agent .

FROM gcr.io/distroless/base-debian12
COPY --from=build /out/nebula-agent /usr/local/bin/nebula-agent

ENTRYPOINT ["/usr/local/bin/nebula-agent"]
