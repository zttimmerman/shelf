# Landlock probe image. Build and run it on the server under test:
#   docker build -t shelf-landlock-probe .
#   docker run --rm --user 99:100 shelf-landlock-probe
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /landlock-probe .

FROM scratch
COPY --from=build /landlock-probe /landlock-probe
ENTRYPOINT ["/landlock-probe"]
