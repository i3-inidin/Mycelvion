# The image of K01: its program, and the web application that it gives out (K01 LLD part 4, 3.1).
# Everything but the application is as in tools/containers/go.Dockerfile, and tools/containers/build.sh
# checks that both have the same bases.
# Licence: AGPL-3.0-only

# The files of the web application, made by the build of its own unit. CI checks this unit with the same
# Node.js and the same package manager.
FROM node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS application
ENV CI=true
ADD --checksum=sha256:d944b01e5fd762fef32b70e8ffcfbf52ff59d3c4d68f3c0b0122a4d24ca07c6a \
    https://github.com/pnpm/pnpm/releases/download/v12.31.0/pnpm-linux-x64.tar.gz /pnpm.tar.gz
RUN mkdir /pnpm && tar -xzf /pnpm.tar.gz -C /pnpm
WORKDIR /repository
COPY libs/ts-problem libs/ts-problem
COPY libs/ts-contract libs/ts-contract
COPY services/k01-web services/k01-web
# The package manager only makes links to our own libraries; what they need themselves has to be there too.
RUN for each in libs/ts-problem libs/ts-contract services/k01-web; do \
      /pnpm/pnpm --dir "$each" install --frozen-lockfile || exit 1; \
    done
ARG VERSION
RUN --network=none node services/k01-web/build/build.ts /application "${VERSION}" /packages

FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
ARG UNIT
ARG VERSION
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly
WORKDIR /repository
COPY libs libs
COPY ${UNIT} ${UNIT}
COPY --from=application /application /application
WORKDIR /repository/${UNIT}
# The program knows the digest of the application, so it does not start with any other: see
# src/adapters/application.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    digest=$(cd /application && find . -type f -printf '%P\n' | LC_ALL=C sort | xargs sha256sum | sha256sum) && \
    go build -trimpath -o /unit \
      -ldflags "-s -w -X main.version=${VERSION} -X main.applicationDigest=${digest%% *}" ./src

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG UNIT
ARG VERSION
LABEL org.opencontainers.image.title=${UNIT} \
      org.opencontainers.image.version=${VERSION} \
      org.opencontainers.image.source=https://github.com/i3-inidin/Mycelvion \
      org.opencontainers.image.licenses=AGPL-3.0-only
COPY --from=build /unit /unit
COPY --from=application /application /application
# What the script of the application is made of, for whoever looks at the image.
COPY --from=application /packages /packages
USER 65532:65532
# The program refuses files that it would not start with, so no such image is ever made.
RUN --network=none ["/unit", "-check-application"]
EXPOSE 8443
HEALTHCHECK --interval=5s --timeout=4s --start-period=2m CMD ["/unit", "-health"]
ENTRYPOINT ["/unit"]
