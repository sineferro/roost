# SPDX-License-Identifier: BSD-3-Clause
# A release's own binary, for the architecture the image is built for: see README.md, "Container image".
# The base has the git that roost asks whether a raw capture's place is ignored, and certificate authorities. No command runs,
# so either architecture builds on the other.
FROM docker.io/library/buildpack-deps:trixie-scm@sha256:89616a31658cb4824ce7265ae639c9240d91662ac28a88538e644b5ae277e02f
ARG TARGETARCH
ARG VERSION
LABEL org.opencontainers.image.title="roost" \
      org.opencontainers.image.description="Capture, record and sanitize what a server's BMC answers, as data to simulate it from" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.licenses="BSD-3-Clause" \
      org.opencontainers.image.source="https://github.com/sineferro/roost" \
      org.opencontainers.image.url="https://github.com/sineferro/roost/releases"
COPY dist/LICENSES.txt /usr/share/doc/roost/
COPY --chmod=0755 dist/roost-linux-${TARGETARCH} /usr/local/bin/roost
ENTRYPOINT ["roost"]
