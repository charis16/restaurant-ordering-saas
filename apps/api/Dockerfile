# syntax=docker/dockerfile:1

FROM golang:1.25-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.20 AS api
RUN adduser -D -u 10001 app

# Local menu image storage (ADR-014). Owned by the runtime user so the
# uploads_data volume is writable when it is initialized from this directory.
RUN mkdir -p /data/uploads && chown -R app:app /data

COPY --from=build /out/server /usr/local/bin/server

USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/server"]

# Schema migrations for this exact source revision. Released alongside the API
# image so the applied schema always matches the deployed binary.
FROM migrate/migrate:v4.18.1 AS migrate
COPY db/migrations /migrations
