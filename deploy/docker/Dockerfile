# syntax=docker/dockerfile:1
# Bluetooth Test Tool — single Docker container with the Go backend, embedded
# Vue console and the Bluetooth/BLE test toolchain (BlueZ, btmon/tcpdump,
# USB/PCI utilities) plus the Python helper venv (bleak 3.0.2 + python3-dbus).
#
# The container shares the host Linux network namespace and kernel; Bluetooth
# adapters and HCI sockets are accessed via host networking, and host bluetoothd
# is reached through /run/dbus. Only ubuntu:24.04 is pulled as a base image;
# Node.js and Go toolchains are downloaded from official tarballs inside the
# build stages. Override BT_*_MIRROR / BT_NPM_REGISTRY / BT_PIP_INDEX_URL when
# building behind mirrors.

ARG BT_UBUNTU_IMAGE=ubuntu:24.04
ARG BT_GO_VERSION=1.22.12
ARG BT_NODE_VERSION=20.19.0
ARG BT_GO_MIRROR=https://go.dev/dl
ARG BT_NODE_MIRROR=https://nodejs.org/dist
ARG BT_NPM_REGISTRY=https://registry.npmjs.org
ARG BT_PIP_INDEX_URL=https://pypi.org/simple
ARG OCI_VERSION=0.1.0
ARG OCI_REVISION=unknown
ARG OCI_SOURCE=https://github.com/addxemmm/Bluetooth_Test_Tool

# ---------- stage 1: Vue frontend ----------
FROM ${BT_UBUNTU_IMAGE} AS web-builder
ARG BT_NODE_VERSION
ARG BT_NODE_MIRROR
ARG BT_NPM_REGISTRY
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl xz-utils \
 && rm -rf /var/lib/apt/lists/*
RUN set -eux; \
    ARCH="$(dpkg --print-architecture)"; \
    case "$ARCH" in amd64) NARCH=x64 ;; arm64) NARCH=arm64 ;; *) echo "unsupported arch $ARCH" >&2; exit 1 ;; esac; \
    curl -fsSL "${BT_NODE_MIRROR}/v${BT_NODE_VERSION}/node-v${BT_NODE_VERSION}-linux-${NARCH}.tar.xz" -o /tmp/node.tar.xz; \
    mkdir -p /usr/local/lib/nodejs; \
    tar -xJf /tmp/node.tar.xz -C /usr/local/lib/nodejs --strip-components=1; \
    ln -sf /usr/local/lib/nodejs/bin/node /usr/local/bin/node; \
    ln -sf /usr/local/lib/nodejs/bin/npm /usr/local/bin/npm; \
    ln -sf /usr/local/lib/nodejs/bin/npx /usr/local/bin/npx; \
    rm -f /tmp/node.tar.xz; \
    node --version; npm --version
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN set -eux; \
    if [ -f package-lock.json ]; then \
      npm ci --no-audit --no-fund --registry="${BT_NPM_REGISTRY}" --fetch-retries=5 --fetch-timeout=120000; \
    else \
      npm install --no-audit --no-fund --registry="${BT_NPM_REGISTRY}" --fetch-retries=5 --fetch-timeout=120000; \
    fi
COPY web/ ./
RUN npm run build

# ---------- stage 2: Go backend (embeds the built frontend) ----------
FROM ${BT_UBUNTU_IMAGE} AS go-builder
ARG BT_GO_VERSION
ARG BT_GO_MIRROR
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*
RUN set -eux; \
    ARCH="$(dpkg --print-architecture)"; \
    curl -fsSL "${BT_GO_MIRROR}/go${BT_GO_VERSION}.linux-${ARCH}.tar.gz" -o /tmp/go.tar.gz; \
    tar -xzf /tmp/go.tar.gz -C /usr/local; \
    rm -f /tmp/go.tar.gz; \
    /usr/local/go/bin/go version
ENV PATH=/usr/local/go/bin:$PATH CGO_ENABLED=0 GOOS=linux
WORKDIR /src
COPY go.mod version.go ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/web/dist ./internal/webui/dist
RUN go build -trimpath -ldflags "-s -w" -o /out/bluetooth-test-tool ./cmd/server

# ---------- stage 3: runtime ----------
FROM ${BT_UBUNTU_IMAGE}
ARG BT_PIP_INDEX_URL
ENV DEBIAN_FRONTEND=noninteractive
RUN echo "wireshark-common wireshark-common/install-setuid boolean false" | debconf-set-selections \
 && apt-get update && apt-get install -y --no-install-recommends \
      bluez bluez-tools python3 python3-venv python3-dbus python3-gi \
      usbutils iproute2 procps psmisc rfkill ca-certificates curl tcpdump \
      tshark python3-serial pciutils jq \
 && rm -rf /var/lib/apt/lists/*

# Python helper venv: bleak 3.0.2 from PyPI plus system python3-dbus/python3-gi/python3-serial.
COPY deploy/helper/requirements.txt /tmp/bt-helper-requirements.txt
RUN python3 -m venv --system-site-packages /opt/bt-helper/venv \
 && /opt/bt-helper/venv/bin/pip install --no-cache-dir --disable-pip-version-check \
      --index-url "${BT_PIP_INDEX_URL}" -r /tmp/bt-helper-requirements.txt \
 && rm -f /tmp/bt-helper-requirements.txt
COPY deploy/helper/bt_helper.py /opt/bt-helper/bt_helper.py
RUN chmod 755 /opt/bt-helper/bt_helper.py

COPY --from=go-builder /out/bluetooth-test-tool /usr/local/bin/bluetooth-test-tool
COPY deploy/docker/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh \
 && mkdir -p /data/captures /data/evidence /run/bluetooth-test-tool

ENV BT_LISTEN=0.0.0.0:18081 \
    BT_DATA_DIR=/data \
    BT_EVIDENCE_DIR=/data/evidence \
    BT_CAPTURES_DIR=/data/captures \
    BT_RUN_DIR=/run/bluetooth-test-tool \
    BT_HELPER=/opt/bt-helper/bt_helper.py \
    BT_HELPER_PYTHON=/opt/bt-helper/venv/bin/python \
    BT_ENABLE_CAPTURE=true \
    BT_EXTERNAL_ONLY=true \
    TZ=Asia/Shanghai

EXPOSE 18081
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=5 \
  CMD listen="${BT_LISTEN:-0.0.0.0:18081}"; port="${listen##*:}"; curl -fsS -m 3 "http://127.0.0.1:${port}/api/v1/health" >/dev/null || exit 1
ENTRYPOINT ["/entrypoint.sh"]

ARG OCI_VERSION
ARG OCI_REVISION
ARG OCI_SOURCE
LABEL org.opencontainers.image.version="${OCI_VERSION}" \
      org.opencontainers.image.revision="${OCI_REVISION}" \
      org.opencontainers.image.source="${OCI_SOURCE}" \
      org.opencontainers.image.title="Bluetooth Test Tool" \
      org.opencontainers.image.description="Bluetooth and BLE security testing and compliance assessment platform" \
      org.opencontainers.image.licenses="MIT"
