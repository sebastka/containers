#!/usr/bin/env python3
"""Updates apps/dbdump2s3's pinned downloads: age, from its upstream release.

Run by .github/workflows/app-downloads.yaml, which turns the changes into a pull request; also
runnable by hand from the repository root. No third-party Python packages.

Renovate cannot do this on its own: it would move AGE_VERSION without the two checksums beside it,
leaving a Dockerfile whose sha256sum check fails. Version and digests move together here.

Prints a Markdown summary of what changed to stdout (the pull request body).
"""

import json
import os
import re
import sys
import urllib.request

APP = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..')
DOCKERFILE = os.path.join(APP, 'Dockerfile')
USER_AGENT = 'sebastka/containers app-downloads'


def fetch(url, headers=None):
    request = urllib.request.Request(url, headers={'User-Agent': USER_AGENT, **(headers or {})})
    with urllib.request.urlopen(request, timeout=60) as response:
        return response.read()


def get_arg(dockerfile, name):
    match = re.search(rf'^ARG {name}=(\S+)$', dockerfile, re.M)
    if not match:
        sys.exit(f'ARG {name} not found in the Dockerfile')
    return match.group(1)


def set_arg(dockerfile, name, value):
    return re.sub(rf'^(ARG {name}=)\S+$', lambda m: m.group(1) + value, dockerfile, flags=re.M)


def github(path):
    headers = {'Accept': 'application/vnd.github+json'}
    if os.environ.get('GH_TOKEN'):
        headers['Authorization'] = f'Bearer {os.environ["GH_TOKEN"]}'
    return json.loads(fetch(f'https://api.github.com/{path}', headers))


def asset_digest(release, name):
    asset = next((a for a in release['assets'] if a['name'] == name), None)
    if not asset or not (asset.get('digest') or '').startswith('sha256:'):
        raise RuntimeError(f'{name}: no such asset, or no sha256 digest, in {release["tag_name"]}')
    return asset['digest'].removeprefix('sha256:')


def check_age(dockerfile):
    current = get_arg(dockerfile, 'AGE_VERSION')
    release = github('repos/FiloSottile/age/releases/latest')
    version = release['tag_name']
    digests = {
        arch: asset_digest(release, f'age-{version}-linux-{arch.lower()}.tar.gz')
        for arch in ('AMD64', 'ARM64')
    }

    changed = version != current or any(
        get_arg(dockerfile, f'AGE_SHA256_{arch}') != digest for arch, digest in digests.items()
    )
    if not changed:
        return dockerfile, None

    dockerfile = set_arg(dockerfile, 'AGE_VERSION', version)
    for arch, digest in digests.items():
        dockerfile = set_arg(dockerfile, f'AGE_SHA256_{arch}', digest)
    return dockerfile, f'age {current} → {version} ({release["html_url"]})'


def main():
    with open(DOCKERFILE) as f:
        original = dockerfile = f.read()

    changes, failures = [], []
    for check in (check_age,):
        try:
            dockerfile, change = check(dockerfile)
        except Exception as error:  # One source failing must not hold back the others
            failures.append(f'{check.__name__}: {error}')
            continue
        if change:
            changes.append(change)

    if dockerfile != original:
        with open(DOCKERFILE, 'w') as f:
            f.write(dockerfile)

    for change in changes:
        print(f'- {change}')
    for failure in failures:
        print(f'- **failed**: {failure}')
    if failures:
        sys.exit(1)


if __name__ == '__main__':
    main()
