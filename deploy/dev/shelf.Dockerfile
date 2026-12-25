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

FROM scratch
COPY --from=build /out/shelf /shelf
# Fixed modes: Shelf refuses a config its group can write, and a checkout may
# have any umask. Both stay owned by root.
COPY --from=dev --chmod=0644 shelf.toml /config/shelf.toml
COPY --from=dev --chmod=0755 sample/ /data/
USER 65532:65532
ENTRYPOINT ["/shelf"]
