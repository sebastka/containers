package main

import (
	"testing"

	helpers "github.com/home-operations/containers/tests"
)

func Test(t *testing.T) {
	image := helpers.GetTestImage("ghcr.io/sebastka/deluge:rolling")

	helpers.RequireHTTPEndpoint(t, image, helpers.HTTPTestConfig{
		Port: "8112",
	}, &helpers.ContainerConfig{
		Env: map[string]string{
			"DELUGE_BIN": "deluge-web",
		},
	})

	// What this image adds over a plain pip install: plugins found, our libtorrent 2.0 build
	// loads, country lookups work, and the Extractor plugin's tools are there (see README.md)
	helpers.RequireCommandSucceeds(t, image, nil, "/opt/deluge/bin/python", "-c", `
import shutil, subprocess, sys

import libtorrent
import deluge.pluginmanagerbase as pmb
from GeoIP import GeoIP

class Scanner(pmb.PluginManagerBase):
    def __init__(self):
        pass

scanner = Scanner()
scanner.scan_for_plugins()
missing = {"AutoAdd", "Extractor", "Label", "Stats"} - set(scanner.available_plugins)
if missing:
    sys.exit(f"plugins not found: {sorted(missing)}")

if not libtorrent.__version__.startswith("2.0."):
    sys.exit(f"libtorrent {libtorrent.__version__}, expected 2.0.x (built in the Dockerfile)")

country = GeoIP("/usr/share/GeoIP/dbip-country-lite.mmdb", 0).country_code_by_addr("8.8.8.8")
if len(country) != 2:
    sys.exit(f"GeoIP lookup failed: {country!r}")

for command in (["unrar", "-iver"], ["7zr", "i"], ["deluged", "--version"]):
    if not shutil.which(command[0]):
        sys.exit(f"{command[0]} not on PATH")
    subprocess.run(command, check=True, stdout=subprocess.DEVNULL)

# The Extractor plugin's tar and unzip invocations (deluge_extractor/core.py), on archives made here
import bz2, gzip, io, lzma, os, tarfile, tempfile, zipfile

work = tempfile.mkdtemp()
data = io.BytesIO()
with tarfile.open(fileobj=data, mode="w") as tar:
    info = tarfile.TarInfo("hello.txt")
    info.size = 6
    tar.addfile(info, io.BytesIO(b"hello\n"))
archives = {
    "a.tar": (data.getvalue(), ["tar", "-xf"]),
    "a.tar.gz": (gzip.compress(data.getvalue()), ["tar", "-xzf"]),
    "a.tar.bz2": (bz2.compress(data.getvalue()), ["tar", "-xjf"]),
    "a.tar.xz": (lzma.compress(data.getvalue()), ["tar", "--xz", "-xf"]),
    "a.tar.lzma": (lzma.compress(data.getvalue(), format=lzma.FORMAT_ALONE), ["tar", "--lzma", "-xf"]),
}
zipped = io.BytesIO()
with zipfile.ZipFile(zipped, "w") as z:
    z.writestr("hello.txt", "hello\n")
archives["a.zip"] = (zipped.getvalue(), ["unzip"])

for name, (content, command) in archives.items():
    dest = os.path.join(work, name + ".d")
    os.mkdir(dest)
    with open(os.path.join(work, name), "wb") as f:
        f.write(content)
    subprocess.run(command + [os.path.join(work, name)], cwd=dest, check=True, stdout=subprocess.DEVNULL)
    if open(os.path.join(dest, "hello.txt")).read() != "hello\n":
        sys.exit(f"{name}: wrong content")

print("libtorrent", libtorrent.__version__, "| plugins", sorted(scanner.available_plugins), "| 8.8.8.8:", country)
`)

	// patches/pyopenssl-26.patch rewrites generate_ssl_keys() against cryptography, because
	// pyOpenSSL 26.4 removed OpenSSL.crypto.X509Req. The daemon calls this on its first start, so
	// a patch that applied but produced nothing usable would not show up until a fresh deployment
	// failed to come up. Nothing else here starts the daemon, so it is called directly.
	helpers.RequireCommandSucceeds(t, image, nil, "/opt/deluge/bin/python", "-c", `
import os, stat, sys, tempfile

import deluge.configmanager
deluge.configmanager.set_config_dir(tempfile.mkdtemp())
ssl_dir = deluge.configmanager.get_config_dir("ssl")
os.makedirs(ssl_dir, exist_ok=True)

from deluge.crypto_utils import generate_ssl_keys
generate_ssl_keys()

from cryptography import x509
from cryptography.hazmat.primitives import serialization

cert_path, key_path = os.path.join(ssl_dir, "daemon.cert"), os.path.join(ssl_dir, "daemon.pkey")
cert = x509.load_pem_x509_certificate(open(cert_path, "rb").read())
key = serialization.load_pem_private_key(open(key_path, "rb").read(), password=None)

if cert.subject.rfc4514_string() != "CN=Deluge Daemon":
    sys.exit(f"unexpected certificate subject: {cert.subject.rfc4514_string()}")
if cert.public_key().public_numbers() != key.public_key().public_numbers():
    sys.exit("the certificate does not match the private key")
if key.key_size < 2048:
    sys.exit(f"key is only {key.key_size} bits")
# The daemon's key is its credential: readable by nobody else, as the unpatched code also ensured
mode = stat.S_IMODE(os.stat(key_path).st_mode)
if mode & (stat.S_IRWXG | stat.S_IRWXO):
    sys.exit(f"daemon.pkey is mode {oct(mode)}, readable beyond its owner")

print("ssl keys", key.key_size, "bits |", cert.subject.rfc4514_string(), "| valid",
      (cert.not_valid_after_utc - cert.not_valid_before_utc).days, "days")
`)
}
