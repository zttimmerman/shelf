# Shelf for the development stack, built with the release build command. Story
# 1.7's production Dockerfile replaces this file.
#
# The context is the repo root. .dockerignore hides deploy/dev/ there, so the
# dev config and sample folders come from a second context named "dev".
FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN deploy/ci/build-release.sh /out/shelf
# A fixed mode: Shelf refuses a config its group can write, and a checkout may
# have any umask. Set here, because COPY --chmod=0644 would also give the
# /config directory 0644, which Shelf's user cannot enter.
COPY --from=dev shelf.toml /out/config/shelf.toml
RUN chmod 0755 /out/config && chmod 0644 /out/config/shelf.toml
RUN mkdir /out/state

FROM scratch
COPY --from=build /out/shelf /shelf
# Owned by root, so Shelf cannot rewrite them.
COPY --from=build /out/config/ /config/
COPY --from=dev --chmod=0755 sample/ /data/
# Shelf's own files. Docker gives a new volume mounted here this owner.
COPY --from=build --chown=65532:65532 /out/state/ /config/state/
USER 65532:65532
ENTRYPOINT ["/shelf"]
