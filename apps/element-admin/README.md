# Element Admin

Element Admin on [Docker Hardened Images](https://hub.docker.com/hardened-images): built with `dhi.io/node:26-alpine3.24-dev`, served by `dhi.io/nginx:1-alpine3.24`, where upstream uses `docker.io/library/node:24-alpine` and `ghcr.io/nginx/nginx-unprivileged`.

- Official repo: https://github.com/element-hq/element-admin
- Official Dockerfile: https://github.com/element-hq/element-admin/blob/main/Dockerfile

The source is a named build context in `docker-bake.hcl`, a git checkout of the commit Renovate pins there, so this image builds upstream's tree with our own Dockerfile rather than theirs.

## This image does not serve Element Admin on its own

It ships the built assets and a **placeholder** server block that answers every path, `/health` included, with `503` and a message saying so. That is deliberate: an image with no site configuration must not look healthy to a probe. **The deployment supplies the real server block.**

Upstream's image instead carries three start-up scripts. None of them is here:

| upstream script | what it did | why not here |
| --- | --- | --- |
| `configure-listen.sh` | probed `/proc/net` for IPv4/IPv6 and generated the `listen` directives | your server block states its own, and it knows the cluster's address families |
| `configure-csp.sh` | wrote `/tmp/csp.conf`, the `img-src` and `connect-src` the CSP in `security_headers.conf` reads from two `map` variables | run once at build time instead, to `/etc/nginx/csp.conf` — see below |
| `replace-config.sh` | injected `SERVER_NAME` into `index.html` | not nginx configuration at all — see below |

### What your server block has to do

```nginx
server {
    listen 8080;                                  # the image exposes 8080
    root /dist;
    index index.html;

    gzip on;
    gzip_static on;                               # every asset has a .gz companion

    include /etc/nginx/security_headers.conf;     # shipped, upstream's

    location /assets {
        expires 1y;
        add_header Cache-Control "public, max-age=31536000, immutable";
        include /etc/nginx/security_headers.conf;
    }
    location / {
        add_header Cache-Control "no-cache";
        try_files $uri $uri/ /;
        include /etc/nginx/security_headers.conf;

        # The runtime configuration, see below
        sub_filter 'APP_CONFIG_PLACEHOLDER' 'ewogICJzZXJ2ZXJOYW1lIjogImV4YW1wbGUuY29tIgp9Cg==';
        sub_filter_once on;
        gzip_static off;
    }
    location = /health {
        default_type application/json;
        return 200 '{"status": "ok"}';
    }
}
```

Mount it over `/etc/nginx/conf.d/default.conf`. Mounting the whole `conf.d` directory instead replaces `http_customisations.conf` too, which carries `set_real_ip_from` and `real_ip_header`.

Also shipped, for that block to include:

| path | contents |
| --- | --- |
| `/etc/nginx/security_headers.conf` | upstream's CSP, `X-Frame-Options`, `X-Content-Type-Options`, `X-Robots-Tag` |
| `/etc/nginx/conf.d/http_customisations.conf` | upstream's `set_real_ip_from` and `real_ip_header`, minus their `server_tokens`, which the hardened `nginx.conf` already sets and nginx refuses to see twice. Their `include /tmp/csp.conf` points at `/etc/nginx/csp.conf` here |
| `/etc/nginx/csp.conf` | the `$csp_img_src` and `$csp_connect_src` maps the CSP reads, generated at build time by upstream's own `configure-csp.sh` |

### The content security policy

`security_headers.conf` does not spell out its `img-src` and `connect-src`: it reads them from two `map` variables that upstream's `configure-csp.sh` writes on start-up, so that `LOCKED_DOWN=true` can narrow them to the deployment's own servers. With no start-up scripts here, the build runs that script once and ships the result, so the policy is the one the script writes when `LOCKED_DOWN` is unset — `img-src 'self' blob: data: https:` and `connect-src *`, exactly what upstream hardcoded before they made it configurable.

To lock it down, mount your own file over `/etc/nginx/csp.conf`:

```nginx
map "" $csp_img_src     { default "'self' blob: data:"; }
map "" $csp_connect_src { default "'self' https://synapse.example.com https://mas.example.com https://api.github.com https://docs.element.io"; }
```

Both maps have to be defined whatever you do: nginx refuses to start with `unknown "csp_img_src" variable` if a server block includes `security_headers.conf` and nothing defines them.

### The runtime configuration

The built `index.html` contains `window.APP_CONFIG_BASE64 = "APP_CONFIG_PLACEHOLDER"`. Serve it unmodified and the app has no homeserver. Upstream's image replaced that from a start-up script; this one has no scripts, so the server block does it with `sub_filter`, as above. The value is base64 of the app's configuration:

```sh
printf '{\n  "serverName": "%s"\n}\n' example.com | base64 -w 0
```

There is deliberately no `sub_filter_types`: nginx applies `sub_filter` to `text/html` already, and the directive adds types *in addition* to it, so naming `text/html` there earns a `duplicate MIME type "text/html"` warning on every start and changes nothing.

**`gzip_static off` in that location is not optional.** Every file in `/dist` has a `.gz` companion, and `sub_filter` cannot rewrite a response nginx sends precompressed: with `gzip_static on`, `index.html.gz` goes out untouched and the placeholder reaches any client that accepts gzip, which is every browser. Turning it off for the HTML only costs the precompression of one 4 KB file — responses are still gzipped, just compressed per request, and `/assets` keeps its `.gz` files.

A deployment that would rather pre-render the page can still do so: `/dist/index.runtime.html` is a symlink to `/tmp/index.runtime.html`, so an init container writing that path is picked up by `index index.runtime.html index.html;`, and `/tmp` can stay the `emptyDir` a read-only root filesystem needs. Do not pre-render it into a ConfigMap, though: `index.html` names the hashed asset bundles, so a copy stops matching the image on its next build and serves 404s for its own JavaScript with nothing failing a probe.

### What nginx needs writable

This nginx is compiled with `--pid-path=/run/nginx/nginx.pid` and its temp paths under `/var/lib/nginx/tmp`, not under `/tmp` as `nginx-unprivileged` was. On a read-only root filesystem both have to be writable or it will not start. Logs need nothing: `access.log` and `error.log` are already symlinks to `/dev/stdout` and `/dev/stderr`.

Run it as **65532**, the image's own user. `/var/lib/nginx` is mode `0750` and owned by it, so another uid cannot even traverse in.

## Other differences from upstream's image

**Pre-compression.** Upstream writes `gzip -k /app/dist/**/*`, which needs bash; under `/bin/sh` that glob reaches one level deep and leaves nested assets uncompressed. This uses `find`, so every file gets a `.gz` companion for `gzip_static`.

**A favicon.** Upstream has none: it draws its logo inline in `src/components/logo.tsx` and ships no icon file anywhere, so nothing in `dist/` answers the `/favicon.ico` every browser asks for unprompted, and the request falls through `try_files` to `index.html` — HTML, where an image was expected. The `favicon` build stage lifts the square mark out of that component with `scripts/extract-logo.py` and rasterises it to `/dist/favicon.ico` at 16, 32 and 48 px. No `<link rel="icon">` is added: browsers fetch that path on their own.

It is recoloured on the way out, because Element's mark is a green disc and a tab of this beside a tab of Element itself would otherwise be the same icon twice. The disc takes Element's dark background and the arcs take the green — the same mark at 16 px, not mistakable for it. `FAVICON_DISC` and `FAVICON_ARCS` are build arguments, so a deployment that would rather have the original can pass `--build-arg FAVICON_DISC='#0DBD8B' --build-arg FAVICON_ARCS=white`.

The extraction stops the build rather than guess. JSX is not SVG — attributes are camelCase and `{...props}` is not one — so the script converts what it knows and fails on anything it does not: a renamed component, an unfamiliar attribute, an interpolated value, fewer paths than the mark has, or a fill that is no longer Element's green. A favicon that quietly became a blank square would otherwise ship unnoticed.

The rasteriser and the ICO tool come from upstream Alpine's community repository, since the hardened apk mirror carries neither. That happens in a stage of its own, built on the same pinned `dhi.io/python` image the other apps use, and only the finished `.ico` is copied out of it.
