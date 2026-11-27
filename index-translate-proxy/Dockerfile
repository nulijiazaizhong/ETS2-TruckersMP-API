FROM golang:1.26-alpine AS builder
WORKDIR /build
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/index-translate-proxy .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/index-translate-proxy /app/index-translate-proxy
EXPOSE 8080
CMD ["/app/index-translate-proxy"]
