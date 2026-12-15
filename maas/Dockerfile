# Path-filtered CI: maas/** changes run the full Go build workflow on pull requests.
FROM golang:1.27.5@sha256:6fe2543c0b54c17b8b2f76b53fa15c6b4136bcf5bbb2f3f142546d688ca39ae8 AS build

WORKDIR /app

COPY maas-service .

RUN go mod download
RUN go build -o maas-service .

# do not rewrite this as "COPY --chmod=..." it uses BuildKit and not supported by Testcontainers
RUN chmod 555 maas-service && \
    chmod 444 application.yaml docs/swagger.json docs/swagger.yaml

FROM ghcr.io/netcracker/qubership-core-base:alpine-2.6.2@sha256:e8f95ea40d06ac086ab2e378d610ffd1e8df1c79bbd475af299800551de7a766 AS run

COPY --chown=10001:0 --from=build app/maas-service /app/maas
COPY --chown=10001:0 --from=build app/application.yaml /app/
COPY --chown=10001:0 --from=build app/docs/swagger.json /app/
COPY --chown=10001:0 --from=build app/docs/swagger.yaml /app/

USER root

RUN echo "https://dl-cdn.alpinelinux.org/alpine/edge/main" > /etc/apk/repositories  \
    && echo "https://dl-cdn.alpinelinux.org/alpine/edge/community" >> /etc/apk/repositories \
    && apk add --update --upgrade --no-cache \
        pcre2 curl gnutls libcurl jq openssl libcrypto3 libssl3 zlib musl musl-utils libxml2

WORKDIR /app

USER 10001:10001

CMD ["/app/maas"]

