FROM gcr.io/distroless/cc-debian12:nonroot@sha256:9dac0a79194e45a7da0158a9c6da57b217585af0786db3845d1f0ec1a0dd182f
ARG TARGETARCH
ARG ZH_IMAGE_REVISION
ENV ZH_IMAGE_REVISION=${ZH_IMAGE_REVISION}
COPY --chown=65532:65532 bin/empty/ /projects/
COPY --chown=65532:65532 bin/linux_${TARGETARCH}/platform /platform
USER 65532:65532
ENTRYPOINT ["/platform"]
