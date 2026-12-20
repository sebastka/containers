# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# Dumps a PostgreSQL or MariaDB database, encrypts it to an age or PGP recipient, and uploads it to
# an S3-compatible bucket. Everything a restore needs is in the image, plus the private key.
#
# Debian, where this was Alpine: pg_dump refuses to dump a server newer than itself, and no Alpine
# branch carries a PostgreSQL 19 client -- not 3.24, not edge, and its MariaDB client is two majors
# behind. Both projects publish apt repositories and neither publishes apk ones, so the clients come
# from PostgreSQL and MariaDB themselves rather than from a distribution, each repository's key
# checked by fingerprint before anything is installed from it.
#
# The clients are staged rather than installed into the final image. Debian's /usr/bin/pg_dump is a
# symlink to pg_wrapper, a Perl script, so postgresql-client drags a Perl interpreter in, and
# mariadb-client brings one too for tools this image never runs. Taking the three binaries and the
# libraries they link leaves that behind.
FROM docker.io/library/debian:trixie-slim@sha256:353279db7fe205451ab3aaf24621c31ce51c344b72fc8a1e9e8003dc03833747 AS build

# Checked against the keys as downloaded, so a substituted key fails the build rather than signing
# packages nobody meant to trust
ARG PGDG_KEY_FINGERPRINT=B97B0AFCAA1A47F044F244A07FCC7D46ACCC4CF8
ARG MARIADB_KEY_FINGERPRINT=177F4010FE56CA3336300305F1656F24C74CD1D8

# Upstream's build, not Debian's: trixie's age is compiled with go1.24.4, whose standard library
# carries 67 advisories, and a package rebuild is the only thing that would move it. Version and
# checksums are updated together by scripts/update-downloads.py.
ARG AGE_VERSION=v1.4.0
ARG AGE_SHA256_AMD64=63d2f666efd5456eff86c956449ecb322f2b6eb6c5a5af4714ebb318650867cd
ARG AGE_SHA256_ARM64=2d6f8a8c3eb30f365103993601a71fce71e57eeccf6a4c43c42192f899eab436
ARG TARGETARCH

# <major>.rolling, not a fixed series: MariaDB ships a new 13.x every quarter and a pinned one
# stops moving entirely -- 13.0 sat on 13.0.2 while 13.1 and 13.2 came and went, and no datasource
# covers deb.mariadb.org to say so. This follows the major, which is where the client version
# matters: mariadb-dump should be no older than the servers it dumps. A major is a deliberate edit.
ARG MARIADB_SERIES=13.rolling

# gnupg, not just gpg: Debian splits the suite, and the agent it pulls in is what holds a secret
# key -- without it a PGP recipient can be encrypted to but never generated or restored from.
#
# The apt packages are deliberately not version-pinned (DL3008 is off repo-wide): a suite carries
# one version of each package and replaces it the moment a patched one lands, so a pinned version
# would turn a security update into a failed build. The base image digest is the pin.
RUN set -eu; \
    apt-get update; \
    apt-get install --yes --quiet --no-install-recommends ca-certificates curl gpg; \
    \
    curl -fsSL -o /tmp/pgdg.asc https://www.postgresql.org/media/keys/ACCC4CF8.asc; \
    test "$(gpg --show-keys --with-colons /tmp/pgdg.asc | awk -F: '$1 == "fpr" { print $10; exit }')" \
        = "${PGDG_KEY_FINGERPRINT}"; \
    gpg --dearmor -o /usr/share/keyrings/pgdg.gpg /tmp/pgdg.asc; \
    echo "deb [signed-by=/usr/share/keyrings/pgdg.gpg] https://apt.postgresql.org/pub/repos/apt trixie-pgdg main" \
        > /etc/apt/sources.list.d/pgdg.list; \
    \
    curl -fsSL -o /tmp/mariadb.asc https://supplychain.mariadb.com/MariaDB-Server-GPG-KEY; \
    test "$(gpg --show-keys --with-colons /tmp/mariadb.asc | awk -F: '$1 == "fpr" { print $10; exit }')" \
        = "${MARIADB_KEY_FINGERPRINT}"; \
    gpg --dearmor -o /usr/share/keyrings/mariadb.gpg /tmp/mariadb.asc; \
    echo "deb [signed-by=/usr/share/keyrings/mariadb.gpg] https://deb.mariadb.org/${MARIADB_SERIES}/debian trixie main" \
        > /etc/apt/sources.list.d/mariadb.list; \
    \
    apt-get update; \
    find /usr/lib /lib/ -name '*.so*' -type f -print0 2>/dev/null \
        | xargs -0 -r readlink -f | sort -u >/tmp/base-libs.txt; \
    apt-get install --yes --quiet --no-install-recommends mariadb-client postgresql-client; \
    \
    pg_version="$(dpkg-query -W -f '${Version}' postgresql-client)"; \
    dpkg --compare-versions "${pg_version}" ge 19 \
        || { echo "postgresql-client is ${pg_version}: the pgdg repository did not apply, and Debian's 17 cannot dump a 19 server" >&2; exit 1; }; \
    \
    mariadb_version="$(dpkg-query -W -f '${Version}' mariadb-client)"; \
    case "${mariadb_version}" in \
        *+maria*) ;; \
        *) echo "mariadb-client is ${mariadb_version}: that is Debian's, not MariaDB's own repository" >&2; exit 1 ;; \
    esac; \
    \
    rm -rf /var/lib/apt/lists/* /tmp/pgdg.asc /tmp/mariadb.asc

# The real pg_dump and pg_restore, not the /usr/bin symlinks to pg_wrapper. The major is globbed so
# the newest one the metapackage installed is taken without naming it here; more than one match
# would mean two majors are installed and the glob no longer says which this image would run.
RUN set -eu; \
    bindir="$(echo /usr/lib/postgresql/*/bin)"; \
    case "${bindir}" in \
        *" "*) echo "several PostgreSQL majors are installed (${bindir}): pick one" >&2; exit 1 ;; \
    esac; \
    [ -x "${bindir}/pg_dump" ] \
        || { echo "no pg_dump under ${bindir}: postgresql-client's layout has changed" >&2; exit 1; }; \
    \
    install -D "${bindir}/pg_dump" /rootfs/usr/bin/pg_dump; \
    install -D "${bindir}/pg_restore" /rootfs/usr/bin/pg_restore; \
    install -D /usr/bin/mariadb-dump /rootfs/usr/bin/mariadb-dump; \
    printf '%s\n' "${bindir}/pg_dump" "${bindir}/pg_restore" /usr/bin/mariadb-dump >/tmp/staged.txt; \
    \
    for binary in /rootfs/usr/bin/pg_dump /rootfs/usr/bin/pg_restore /rootfs/usr/bin/mariadb-dump; do \
        ldd "${binary}"; \
    done | awk '$3 ~ /^\// { print $3 }' | sort -u >/tmp/libs.txt; \
    test -s /tmp/libs.txt; \
    \
    # Staged under the name the loader asks for -- the SONAME ldd reported, not the real file it
    # resolves to -- or pg_dump looks for libpq.so.5 and finds only libpq.so.5.19. Only what the
    # base does not already carry, so this stage cannot replace a runtime library with its own
    # copy, and under /usr because /lib is a symlink there and a directory cannot be copied over it.
    while read -r lib; do \
        real="$(readlink -f "${lib}")"; \
        grep -qxF "${real}" /tmp/base-libs.txt && continue; \
        case "${lib}" in /lib/*) install -D "${real}" "/rootfs/usr${lib}" ;; \
                      *) install -D "${real}" "/rootfs${lib}" ;; \
        esac; \
        printf '%s\n' "${real}" >>/tmp/staged.txt; \
    done </tmp/libs.txt; \
    \
    # A dpkg entry for every package something was taken from. Staged files are otherwise just
    # files: dpkg never installed them in the runtime image, so a vulnerability scanner reading
    # dpkg's database would not know libpq or the clients are in here, and would report the image
    # clean however old they are. status.d is the layout scanners read beside /var/lib/dpkg/status.
    install -d /rootfs/var/lib/dpkg/status.d; \
    xargs -r dpkg -S </tmp/staged.txt | cut -d: -f1 | tr ',' '\n' | tr -d ' ' | sort -u >/tmp/owners.txt; \
    test -s /tmp/owners.txt; \
    while read -r package; do \
        dpkg-query -s "${package}" >"/rootfs/var/lib/dpkg/status.d/${package}"; \
    done </tmp/owners.txt; \
    \
    echo 'staged packages:'; cat /tmp/owners.txt; \
    find /rootfs -type f | sort

# Staged after the dpkg bookkeeping above on purpose: these are not dpkg's, so they must not reach
# the status.d entries, which describe only what was taken from a package.
RUN set -eu; \
    case "${TARGETARCH}" in \
        amd64) sha="${AGE_SHA256_AMD64}" ;; \
        arm64) sha="${AGE_SHA256_ARM64}" ;; \
        *) echo "Unsupported architecture: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/age.tar.gz \
        "https://github.com/FiloSottile/age/releases/download/${AGE_VERSION}/age-${AGE_VERSION}-linux-${TARGETARCH}.tar.gz"; \
    echo "${sha}  /tmp/age.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/age.tar.gz -C /tmp age/age age/age-keygen age/LICENSE; \
    install -D -m 755 /tmp/age/age /rootfs/usr/bin/age; \
    install -D -m 755 /tmp/age/age-keygen /rootfs/usr/bin/age-keygen; \
    install -D -m 644 /tmp/age/LICENSE /rootfs/usr/share/doc/age/LICENSE; \
    rm -rf /tmp/age /tmp/age.tar.gz; \
    /rootfs/usr/bin/age --version


# The AWS CLI, gnupg, xz and curl come from Debian and need no Perl, so they are installed
# here rather than staged, and the check below holds them to it. perl-base stays: it is Essential,
# the base image ships it and dpkg depends on it. What the staging avoids is the interpreter proper
# -- perl, libperl and perl-modules, some 57 MB of it. gnupg, not just gpg: Debian splits the suite, and the agent it pulls in
# is what holds a secret key -- without it a PGP recipient can be encrypted to but never generated
# or restored from.
FROM docker.io/library/debian:trixie-slim@sha256:353279db7fe205451ab3aaf24621c31ce51c344b72fc8a1e9e8003dc03833747
ARG VERSION

RUN set -eu; \
    apt-get update; \
    apt-get install --yes --quiet --no-install-recommends \
        awscli \
        ca-certificates \
        curl \
        gnupg \
        xz-utils; \
    rm -rf /var/lib/apt/lists/*; \
    \
    \
    perl="$(dpkg-query -W -f '${Package} ${Status}\n' perl 'libperl*' 'perl-modules*' 2>/dev/null \
        | awk '$2 == "install" && $4 == "installed" { print $1 }')"; \
    [ -z "${perl}" ] \
        || { echo "a Perl interpreter reached the runtime image: ${perl}" >&2; exit 1; }

COPY --from=build /rootfs/ /
COPY --chmod=755 assets/dbdump2s3 /usr/local/bin/dbdump2s3

# Numeric, so a Kubernetes runAsNonRoot check can verify it without resolving a name
USER 65532:65532

ENTRYPOINT ["/usr/local/bin/dbdump2s3"]
