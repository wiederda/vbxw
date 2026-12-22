# syntax=docker/dockerfile:1

# Nur linux/amd64: Der JIT von VBX existiert ausschließlich für amd64.
# Ein Build auf anderen Plattformen wird über Emulation oder buildx erstellt.
FROM --platform=linux/amd64 golang:1.27-alpine AS build

WORKDIR /src
RUN apk add --no-cache git ca-certificates

# Abhängigkeiten zuerst, damit der Modulcache bei Codeänderungen erhalten bleibt.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO_ENABLED=0 deaktiviert den JIT nicht; die VM reserviert ausführbaren
# Speicher direkt über mmap/mprotect.
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath \
    -ldflags "-s -w -X main.Version=${VERSION}" \
    -o /out/vbxw ./cmd/vbxw \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath \
    -ldflags "-s -w -X main.Version=${VERSION}" \
    -o /out/vbxw-fcgi ./cmd/vbxw-fcgi

# ---------- Laufzeit ----------
FROM --platform=linux/amd64 alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 vbxw \
    && adduser -S -D -H -u 10001 -G vbxw -h /var/lib/vbxw vbxw \
    && mkdir -p /var/www/vbxw /var/lib/vbxw /run/vbxw \
    && chown -R vbxw:vbxw /var/www/vbxw /var/lib/vbxw /run/vbxw

COPY --from=build /out/vbxw /out/vbxw-fcgi /usr/local/bin/

# Kennzeichnet den Containerbetrieb. Die Variable gehört zur Laufzeitumgebung
# des Images und wird deshalb nicht in compose.yaml wiederholt.
ENV VBXW_CONTAINER=1

# Unprivilegierter Benutzer; keine zusätzlichen Linux-Capabilities nötig.
USER 10001:10001

# Relativ geschriebene Anwendungsdaten landen im persistenten Volume.
WORKDIR /var/lib/vbxw

# Interne Listener-Ports wie im nativen Betrieb. Die Host-Portfreigaben legt
# compose.yaml fest. Das Binden von Ports unter 1024 erlaubt Compose dem
# unprivilegierten Benutzer über net.ipv4.ip_unprivileged_port_start=0.
EXPOSE 80 443

# Exec-Form: VBXW ist der Hauptprozess und erhält SIGTERM direkt.
ENTRYPOINT ["/usr/local/bin/vbxw"]
