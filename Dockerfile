# Runtime image of the gateway. scripts/image.sh builds the static binary
# (web UI embedded) into .cache/image/rsg first; nothing is compiled here.
ARG BASE=gcr.io/distroless/static-debian12:nonroot
# The image scanner (spec 031): its static binary, version pinned in scripts/image.sh.
ARG TRIVY=ghcr.io/aquasecurity/trivy:0.77.0
FROM ${TRIVY} AS trivy
FROM ${BASE}
ARG VERSION=dev
LABEL org.opencontainers.image.title="Repository Secure Gateway" org.opencontainers.image.version="${VERSION}" org.opencontainers.image.licenses="Apache-2.0"
COPY --from=trivy /usr/local/bin/trivy /usr/local/bin/trivy
COPY .cache/image/rsg /rsg
COPY .cache/image/licenses /licenses
# An empty /data owned by the runtime user (no shell in the base image to mkdir).
COPY --chown=65532:65532 .cache/image/data /data
USER 65532:65532
ENV RSG_LISTEN=:8080 RSG_DATA_DIR=/data RSG_LOG_FORMAT=json RSG_TRIVY=/usr/local/bin/trivy
EXPOSE 8080
VOLUME /data
# Bootstrap settings come from RSG_* environment variables (002 §12).
ENTRYPOINT ["/rsg", "-config", ""]
