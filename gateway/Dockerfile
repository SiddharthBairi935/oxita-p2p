FROM golang:1.23-alpine AS build
WORKDIR /src
COPY signaling-server ./signaling-server
COPY gateway ./gateway
WORKDIR /src/gateway
RUN go mod download && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/oxita-gateway ./cmd/oxita-gateway

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/oxita-gateway /usr/local/bin/oxita-gateway
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/oxita-gateway"]
