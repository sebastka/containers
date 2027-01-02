# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# Zabbix server on Docker Hardened Images: compiled in the -dev variant, run on the runtime one,
# which has no package manager. Only the server is built, where upstream builds the agent, agent2,
# proxy, java gateway and web service from the same tree and splits the outputs afterwards.
#
# The image carries no entrypoint: it ships zabbix_server and the schema, and the chart renders
# zabbix_server.conf and loads the schema. See README.md.
FROM dhi.io/alpine-base:3.25-dev@sha256:c56e01c1a7aba67c8a26e32f1327111aa600f9cee58d78002d01c6f2de702bb7 AS build
ARG VERSION

# Updated with VERSION by .github/workflows/app-downloads.yaml
ARG ZABBIX_SHA256=0e4f5255ea8b7a46898e066d4eb0b4b8c32709de6ac4d60584085b748e953d23

RUN apk add --no-cache \
        autoconf \
        automake \
        c-ares-dev \
        curl \
        curl-dev \
        g++ \
        libevent-dev \
        libpq-dev \
        libssh-dev \
        libxml2-dev \
        linux-headers \
        make \
        net-snmp-dev \
        openipmi-dev \
        openldap-dev \
        openssl-dev \
        pcre2-dev \
        pkgconf \
        unixodbc-dev \
        zlib-dev

WORKDIR /src
# Upstream's --with- set less --with-libmodbus, which only the agent reads: HAVE_LIBMODBUS is used
# under src/libs/zbxsysinfo/agent and src/go/plugins, never in src/zabbix_server, so it links
# nothing into a --enable-server build. libssh (SSH checks) and openipmi (IPMI polling) were
# dropped while alpine-base pointed at the hardened mirror, which carries main alone; from 3.25 it
# points at stock Alpine, where their -dev packages live. The hardening flags are upstream's.
RUN set -eu; \
    curl -fsSL -o zabbix.tar.gz \
        "https://cdn.zabbix.com/zabbix/sources/stable/${VERSION%.*}/zabbix-${VERSION}.tar.gz"; \
    echo "${ZABBIX_SHA256}  zabbix.tar.gz" | sha256sum -c -; \
    tar -xzf zabbix.tar.gz --strip-components=1; \
    CFLAGS="-O2 -pipe -fPIE -fstack-protector-strong -fstack-clash-protection -D_FORTIFY_SOURCE=3 -Wformat -Werror=format-security" \
    LDFLAGS="-pie -Wl,-z,relro,-z,now -Wl,--as-needed" \
    ./configure \
        --prefix=/usr \
        --sysconfdir=/etc/zabbix \
        --libdir=/usr/lib/zabbix \
        --datadir=/usr/lib \
        --enable-server \
        --enable-ipv6 \
        --with-postgresql \
        --with-ares \
        --with-ldap \
        --with-libcurl \
        --with-libpcre2 \
        --with-libxml2 \
        --with-net-snmp \
        --with-openipmi \
        --with-openssl \
        --with-ssh \
        --with-unixodbc \
        --silent; \
    make -j"$(nproc)" -s

# Everything the runtime image gets, under /rootfs. fping is what Zabbix shells out to for its
# icmpping items; the pod needs net.ipv4.ping_group_range to cover the group for it to work
# unprivileged. psql comes along so the schema can be loaded by this image alone: it ships the
# three .sql files, and a deployment that needed a second image for them would need credentials
# for a second registry too. net-snmp's MIBs come too: without them net-snmp resolves no textual
# OID, which is how most of Zabbix's own SNMP templates are written.
RUN apk add --no-cache fping postgresql18-client

RUN set -eu; \
    install -D -m 755 src/zabbix_server/zabbix_server /rootfs/usr/sbin/zabbix_server; \
    install -D -m 755 /usr/sbin/fping /rootfs/usr/sbin/fping; \
    install -D -m 755 /usr/bin/psql /rootfs/usr/bin/psql; \
    install -D -m 644 database/postgresql/schema.sql /rootfs/usr/share/zabbix/schema.sql; \
    install -D -m 644 database/postgresql/images.sql /rootfs/usr/share/zabbix/images.sql; \
    install -D -m 644 database/postgresql/data.sql /rootfs/usr/share/zabbix/data.sql; \
    \
    install -d /rootfs/usr/share/snmp; \
    cp -a /usr/share/snmp/mibs /rootfs/usr/share/snmp/mibs; \
    \
    loader="$(echo /lib/ld-musl-*.so.1)"; \
    for binary in /rootfs/usr/sbin/zabbix_server /rootfs/usr/sbin/fping /rootfs/usr/bin/psql; do \
        "${loader}" --list "${binary}"; \
    done > /tmp/libs.txt; \
    awk '$2 == "=>" && $3 ~ /^\// && $3 !~ /ld-musl/ { print $3 }' /tmp/libs.txt | sort -u > /tmp/needed.txt; \
    test -s /tmp/needed.txt; \
    cat /tmp/needed.txt; \
    while read -r lib; do install -D -m 755 "${lib}" "/rootfs${lib}"; done < /tmp/needed.txt

# The account, written out rather than created: this busybox has no getent, and these are the ids
# upstream uses and the homelab Deployment pins with runAsUser 1997 / runAsGroup 1995
COPY --from=dhi.io/alpine-base:3.25@sha256:7088ae76cf22eed5f755fb88d42630d50cb13f2f4c8ff2fe68a74ec7d5152f67 /etc/passwd /etc/group /runtime-etc/
RUN set -eu; \
    install -d /rootfs/etc; \
    cp /runtime-etc/passwd /runtime-etc/group /rootfs/etc/; \
    printf '%s\n' 'zabbix:x:1997:1995:Zabbix:/var/lib/zabbix:/sbin/nologin' >>/rootfs/etc/passwd; \
    printf '%s\n' 'zabbix:x:1995:' >>/rootfs/etc/group; \
    install -d -o 1997 -g 1995 /rootfs/var/lib/zabbix


FROM dhi.io/alpine-base:3.25@sha256:7088ae76cf22eed5f755fb88d42630d50cb13f2f4c8ff2fe68a74ec7d5152f67

COPY --from=build /rootfs/ /

# Numeric, so a Kubernetes runAsNonRoot check can verify it without resolving a name
USER 1997:1995
WORKDIR /var/lib/zabbix

EXPOSE 10051
ENTRYPOINT ["/usr/sbin/zabbix_server", "--foreground"]
CMD ["-c", "/etc/zabbix/zabbix_server.conf"]
