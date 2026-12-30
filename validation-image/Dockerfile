FROM ghcr.io/netcracker/qubership-core-base:alpine-2.6.4@sha256:95bfcde23bbcb41d4f193bf115a39b85a056eae9754510df21979e3a6ca7ffc8
LABEL maintainer="qubership"

ADD ./install /tmp/

USER root
RUN echo "https://dl-cdn.alpinelinux.org/alpine/edge/main" > /etc/apk/repositories \
    && echo "https://dl-cdn.alpinelinux.org/alpine/edge/community" >> /etc/apk/repositories \
    && chmod +x /tmp/install.sh && /tmp/install.sh
USER 1000

ENTRYPOINT ["/validation.sh"]
