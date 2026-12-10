# syntax=docker/dockerfile:1.7
# Go services of the mobile panel. One builder, one small image per command:
#   docker build --target panel .     docker build --target gateway .
ARG GO_VERSION=1.25

FROM golang:${GO_VERSION} AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go vet ./... && \
    for c in panel gateway fsagent; do \
      go build -ldflags "-s -w" -o /out/$c ./cmd/$c || exit 1; \
    done

FROM gcr.io/distroless/static-debian12:nonroot AS panel
COPY --from=build /out/panel /panel
EXPOSE 8080
ENTRYPOINT ["/panel"]

FROM gcr.io/distroless/static-debian12:nonroot AS gateway
COPY --from=build /out/gateway /gateway
EXPOSE 8080
ENTRYPOINT ["/gateway"]

# fsagent runs on the host as root (it must switch to each customer's uid);
# this stage only exists to export the binary: see deploy/install-fsagent.sh.
FROM scratch AS fsagent
COPY --from=build /out/fsagent /fsagent
