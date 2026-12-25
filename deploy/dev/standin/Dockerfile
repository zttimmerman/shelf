# The development identity stand-in. Never part of a release: only
# deploy/dev/compose.yaml builds this, with this folder as its context.
FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local go build -trimpath -o /out/standin .

FROM scratch
COPY --from=build /out/standin /standin
USER 65532:65532
ENTRYPOINT ["/standin"]
