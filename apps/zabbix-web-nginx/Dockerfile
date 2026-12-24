# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# The Zabbix frontend's nginx half. Upstream runs nginx and php-fpm together in one container under
# supervisord; here they are two, and the PHP one is zabbix-web-php.
#
# Both carry the frontend: nginx serves the static assets from its copy and php-fpm executes from
# its own, so neither needs a shared volume. About 60 MB duplicated for one less moving part.
FROM dhi.io/alpine-base:3.24-dev@sha256:997640aa063978bb275e6343b4b1c5bf6bb50a74abdc4cd3f2201c0588bc13db AS build
ARG VERSION

# Updated with VERSION by .github/workflows/app-downloads.yaml
ARG ZABBIX_SHA256=0e4f5255ea8b7a46898e066d4eb0b4b8c32709de6ac4d60584085b748e953d23

RUN apk add --no-cache curl

WORKDIR /src
RUN set -eu; \
    curl -fsSL -o zabbix.tar.gz \
        "https://cdn.zabbix.com/zabbix/sources/stable/${VERSION%.*}/zabbix-${VERSION}.tar.gz"; \
    echo "${ZABBIX_SHA256}  zabbix.tar.gz" | sha256sum -c -; \
    tar -xzf zabbix.tar.gz --strip-components=1

# The frontend, and pre-compressed copies of what nginx will serve itself for gzip_static. The
# .php files are not compressed: nginx never sends their contents, it hands them to php-fpm.
RUN set -eu; \
    mkdir -p /rootfs/usr/share/zabbix; \
    cp -a /src/ui/. /rootfs/usr/share/zabbix/; \
    chown -R 0:0 /rootfs/usr/share/zabbix; \
    chmod -R go-w /rootfs/usr/share/zabbix; \
    find /rootfs/usr/share/zabbix \
        \( -name '*.js' -o -name '*.css' -o -name '*.svg' -o -name '*.json' \) \
        -type f ! -name '*.gz' -exec gzip -9 -k {} +


FROM dhi.io/nginx:1-alpine3.24@sha256:884a6c1c10b79852c3f400855a1271bb33e43061e4007b3bf93f0ede58ebf107

COPY --from=build /rootfs/ /
COPY assets/default.conf /etc/nginx/conf.d/default.conf

# Numeric, so a Kubernetes runAsNonRoot check can verify it without resolving a name. The id the
# Docker Hardened Images nginx already runs as; it only reads the frontend's files.
USER 65532:65532

EXPOSE 8080
