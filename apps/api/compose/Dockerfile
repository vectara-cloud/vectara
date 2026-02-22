FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY app/go.mod ./
COPY app/ ./
RUN GOFLAGS=-mod=mod go mod tidy \
    && CGO_ENABLED=0 GOOS=linux GOFLAGS=-mod=mod go build -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.20
RUN addgroup -S app && adduser -S app -G app \
    && apk add --no-cache ca-certificates tzdata wget
WORKDIR /app
COPY --from=builder /out/server /app/server
USER app
EXPOSE 8080
ENTRYPOINT ["/app/server"]
