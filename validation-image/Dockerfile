FROM ghcr.io/netcracker/qubership-core-base:alpine-2.6.3@sha256:ec33616e334d1880c270985e5912217ee69619bf7444051c746b8b0e3f450b6c
LABEL maintainer="qubership"

ADD ./install /tmp/

USER root
RUN echo "https://dl-cdn.alpinelinux.org/alpine/edge/main" > /etc/apk/repositories \
    && echo "https://dl-cdn.alpinelinux.org/alpine/edge/community" >> /etc/apk/repositories \
    && chmod +x /tmp/install.sh && /tmp/install.sh
USER 1000

ENTRYPOINT ["/validation.sh"]
