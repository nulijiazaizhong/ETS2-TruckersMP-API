FROM golang:1.26-alpine AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tmp-api ./cmd/server

FROM alpine:3.23
ARG DEPOT_DOWNLOADER_VERSION=DepotDownloader_3.4.0
RUN apk add --no-cache ca-certificates tzdata wget exiftool unzip gcompat libgcc libstdc++ \
  && wget -q "https://github.com/SteamRE/DepotDownloader/releases/download/${DEPOT_DOWNLOADER_VERSION}/DepotDownloader-linux-x64.zip" -O /tmp/depotdownloader.zip \
  && unzip -q /tmp/depotdownloader.zip -d /opt/depot-downloader \
  && chmod +x /opt/depot-downloader/DepotDownloader \
  && rm /tmp/depotdownloader.zip \
  && addgroup -S -g 1000 app && adduser -S -u 1000 -G app app
WORKDIR /app
RUN mkdir -p /var/lib/tmp-api-steam-version && chown -R app:app /var/lib/tmp-api-steam-version
COPY --from=builder /out/tmp-api /app/tmp-api
COPY config.yaml /app/config.yaml
COPY dlc_categories.yaml /app/dlc_categories.yaml
COPY docs /app/docs
USER app
EXPOSE 9100
ENTRYPOINT ["/app/tmp-api"]
