FROM golang:1.23-alpine AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /cinema-api ./cmd/server

FROM alpine:3.21
RUN adduser -D -u 10001 appuser
USER appuser
COPY --from=builder /cinema-api /cinema-api
EXPOSE 8080
ENTRYPOINT ["/cinema-api"]
