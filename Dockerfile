# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS build

WORKDIR /src

ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN go build \
    -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/shortlink \
    ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/shortlink /shortlink

USER nonroot:nonroot
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/shortlink", "healthcheck"]

ENTRYPOINT ["/shortlink"]
