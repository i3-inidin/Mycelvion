# The image of a Rust service. All of them share this file, so that they have the same base, the same
# user and nothing inside but the program, whose name is that of the service's directory. Build it
# with tools/containers/build.sh.
# Licence: AGPL-3.0-only
FROM rust:1.101.0-trixie@sha256:5acc77a1b13f4770295cabb9bec92ad15fea1f773af2e468a26af954b2fb31be AS build
# It writes the names of all crates into the program, so that a scan of the image finds their faults.
ARG AUDITABLE=https://github.com/rust-secure-code/cargo-auditable/releases/download/v0.7.8
ADD --checksum=sha256:6de0005fc0d414551da45d679bca258565d521ff8ee51c9da10ceed6b957a033 \
    ${AUDITABLE}/cargo-auditable-x86_64-unknown-linux-musl.tar.xz /tmp/auditable.tar.xz
RUN tar -xJf /tmp/auditable.tar.xz -C /usr/local/cargo/bin --strip-components=1 --wildcards "*/cargo-auditable"

ARG UNIT
ARG VERSION
# The cryptographic library comes from its pinned source, never from the system (guideline 7).
ENV AWS_LC_SYS_USE_SYSTEM=0 CARGO_TARGET_DIR=/target MYCELVION_VERSION=${VERSION}
WORKDIR /repository
COPY libs libs
COPY ${UNIT} ${UNIT}
WORKDIR /repository/${UNIT}
RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,target=/target \
    cargo auditable build --release --locked && cp "/target/release/$(basename "${UNIT}")" /unit

FROM gcr.io/distroless/cc-debian13:nonroot@sha256:147226966a55b5d45e282d5c504872f2b0abcc2ef2a3a7eba44f8e175f872bdd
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
