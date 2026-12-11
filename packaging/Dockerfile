# ghcr.io/zebracatai/zebracat: the released Linux binary on Alpine (CA certificates
# included, so HTTPS to the API works). Built by .github/workflows/release.yml from
# the release's own zebracat_linux_<arch>.tar.gz, unpacked as linux_<arch>/zebracat
# next to this file; no compiler runs here, so one build serves amd64 and arm64.
#
#   docker run --rm ghcr.io/zebracatai/zebracat --version
#   docker run --rm -e ZEBRACAT_API_KEY ghcr.io/zebracatai/zebracat video list
FROM alpine:3.22
ARG TARGETARCH
ARG VERSION=dev
LABEL org.opencontainers.image.title="zebracat" \
      org.opencontainers.image.description="Zebracat CLI: make AI videos from your terminal" \
      org.opencontainers.image.source="https://github.com/zebracatai/zebracat-cli" \
      org.opencontainers.image.url="https://zebracat.ai" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}"
COPY linux_${TARGETARCH}/zebracat /usr/local/bin/zebracat
ENTRYPOINT ["/usr/local/bin/zebracat"]
