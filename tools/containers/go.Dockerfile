# The image of a Go service. All of them share this file, so that they have the same base, the same
# user and nothing inside but the program. Build it with tools/containers/build.sh.
# Licence: AGPL-3.0-only
FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
ARG UNIT
ARG VERSION
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
WORKDIR /repository
COPY libs libs
COPY ${UNIT} ${UNIT}
WORKDIR /repository/${UNIT}
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /unit ./src

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG UNIT
ARG VERSION
LABEL org.opencontainers.image.title=${UNIT} \
      org.opencontainers.image.version=${VERSION} \
      org.opencontainers.image.source=https://github.com/i3-inidin/Mycelvion \
      org.opencontainers.image.licenses=AGPL-3.0-only
COPY --from=build /unit /unit
USER 65532:65532
EXPOSE 8443
HEALTHCHECK --interval=5s --timeout=4s --start-period=2m CMD ["/unit", "-health"]
ENTRYPOINT ["/unit"]
