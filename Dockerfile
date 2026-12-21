# Stage 1: Build static Go binary (matching Auth App, Payment Gateway & Notification Service)
FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY . .
RUN go mod tidy && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/file-service ./cmd/server

# Stage 2: Minimal stateless runtime image (< 512MB RAM friendly)
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/file-service /app/file-service
COPY AI_GUIDE.md /app/AI_GUIDE.md
COPY MCP_GUIDE.md /app/MCP_GUIDE.md
COPY migrations /app/migrations

ENV PORT=8082
EXPOSE 8082
ENTRYPOINT ["/app/file-service"]
