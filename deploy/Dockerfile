# Shelf's production image: tailscaled and Shelf under deploy/init.sh (AD-2).
# docs/install.md says how to build and run it. The development stack
# (deploy/dev/compose.yaml) uses the same image, with /shelf as its entrypoint.
#
# The context is the repo root; .dockerignore hides deploy/dev/ there. Every
# base image and download is pinned by SHA-256. No BuildKit-only syntax (RUN
# --mount, COPY --chmod, ADD --checksum), so that Unraid's Docker can build it.
FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
# The version the architecture pins. A new one means comparing Serve's header
# code again (stand-in ADR) and rerunning the side-door check (threat S1).
RUN curl -fsSL -o /tmp/tailscale.tgz https://pkgs.tailscale.com/stable/tailscale_1.106.6_amd64.tgz \
	&& echo "c5913f5e0ffe507759df6bdc318c6668b808dd798dd48ccdb085403c3b702eb7  /tmp/tailscale.tgz" | sha256sum -c - \
	&& mkdir -p /out/bin \
	&& tar -xzf /tmp/tailscale.tgz -C /out/bin --strip-components=1 --no-same-owner \
		tailscale_1.106.6_amd64/tailscale tailscale_1.106.6_amd64/tailscaled
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN deploy/ci/build-release.sh /out/shelf
# Fixed modes, because a checkout may have any umask.
RUN cp deploy/init.sh /out/init.sh \
	&& chmod 0755 /out/init.sh /out/shelf /out/bin/tailscale /out/bin/tailscaled

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
COPY --from=build /out/bin/ /usr/local/bin/
COPY --from=build /out/shelf /shelf
COPY --from=build /out/init.sh /init.sh
# 99:100 is Unraid's nobody:users. /config itself stays root's: whoever owns it
# could move shelf.toml away and put another file there (E2). /run/tailscale
# holds tailscaled's socket, where the tailscale command looks for it.
RUN mkdir -m 0755 /config \
	&& mkdir -m 0700 /config/state /config/tailscale /run/tailscale \
	&& chown 99:100 /config/state /config/tailscale /run/tailscale
USER 99:100
ENTRYPOINT ["/init.sh"]
