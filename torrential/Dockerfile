# Images are pinned by tag and multi-arch index digest; Renovate updates both
# (and `version` in config.yaml with the torrential tag). Any change here
# needs a version bump and a CHANGELOG.md entry: see RELEASING.md.

FROM docker.io/tailscale/tailscale:v1.106.6@sha256:b6f00ab1c0a8423591e587847c58ac21f64c043fc644a161a7f85791dbd94f45 AS tailscale
FROM docker.io/cloudflare/cloudflared:2026.12.2@sha256:1984c699f48667554b8249e4f4953bf3d217ec20a9f6974a3770fb79712087e4 AS cloudflared
FROM docker.io/mikefarah/yq:4.55.1@sha256:fa87b3ad7c976c0bed64906caf15d7038da29b47d70259a613aa7694de6dc71b AS yq

# This repository's own programs, compiled on the build machine for the target
# architecture: the mDNS responder behind the `mdns_hostname` option, and the
# app's page in Home Assistant (Ingress).
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS go
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH
COPY mdns-alias/ /src/mdns-alias/
RUN cd /src/mdns-alias && go build -trimpath -ldflags='-s -w' -o /out/mdns-alias .
COPY panel/ /src/panel/
RUN cd /src/panel && go build -trimpath -ldflags='-s -w' -o /out/torrential-panel .

# Official torrential image (multi-arch: amd64, arm64), on Debian slim.
FROM ghcr.io/nexxeln/torrential:0.7.1@sha256:b3031e376549c24b7a58e042353e0fce08389b478776f9c9f3c9f5d58fe6898a

# Upstream runs as user 1000. Home Assistant apps run as root, which is also
# what lets torrential write to network storage mounted under /media or /share.
USER root

COPY --from=tailscale /usr/local/bin/tailscale /usr/local/bin/tailscaled /usr/local/bin/
COPY --from=cloudflared /usr/local/bin/cloudflared /usr/local/bin/
COPY --from=yq /usr/bin/yq /usr/local/bin/yq
COPY --from=go /out/mdns-alias /out/torrential-panel /usr/local/bin/
COPY rootfs/ /
RUN chmod 0755 /ha/*.sh

# Wraps the upstream `torrential engine run --server`: writes the app options
# into torrential's config.yaml, starts the optional tunnels, then hands over.
ENTRYPOINT ["/ha/run.sh"]
