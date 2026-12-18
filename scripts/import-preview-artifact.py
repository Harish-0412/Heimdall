"""Import a synthetic acceptance ZIP into the local registry using only pinned roots.

No files are extracted. Every manifest, layer and config is addressed by
its SHA-256 and checked before transfer. No GitHub or cloud token is needed.
"""
import argparse
import hashlib
import http.client
import json
import re
import urllib.parse
import zipfile


PREFIX = "registry.heimdall.test:5016/"
ROOT = re.compile(r"heimdall-preview/[a-z][a-z0-9-]{0,62}@sha256:[a-f0-9]{64}")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
MAX_BLOB = 64 * 1024 * 1024
MAX_TOTAL = 256 * 1024 * 1024


def send(method, path, body=None, media="application/octet-stream"):
    # This tool deliberately has no configurable remote or redirect handler.
    conn = http.client.HTTPConnection("127.0.0.1", 5016, timeout=60)
    try:
        conn.request(method, path, body, {"Content-Type": media, "Accept": media})
        response = conn.getresponse()
        if response.status not in (200, 201, 202):
            raise ValueError(f"local registry refused {method} ({response.status})")
        return dict(response.getheaders())
    finally:
        conn.close()


def copy_roots(archive, references):
    entries = archive.infolist()
    if len(entries) > 512 or sum(e.file_size for e in entries) > MAX_TOTAL:
        raise ValueError("oversized rehearsal archive")
    if len({e.filename for e in entries}) != len(entries):
        raise ValueError("ambiguous archive")
    visited = set()

    def copy(repo, digest, manifest, depth):
        if depth > 5 or not isinstance(digest, str) or not DIGEST.fullmatch(digest):
            raise ValueError("invalid OCI graph")
        key = (repo, digest, manifest)
        if key in visited:
            return
        value = digest.split(":")[1]
        entry = archive.getinfo(f"{value[:2]}/{value}/data")
        if entry.file_size > (2 * 1024 * 1024 if manifest else MAX_BLOB):
            raise ValueError("oversized rehearsal blob")
        data = archive.read(entry)
        if hashlib.sha256(data).hexdigest() != value:
            raise ValueError("artifact bytes do not match the signed build reference")
        path = f"/v2/{repo}/"
        if not manifest:
            location = send("POST", path + "blobs/uploads/", b"")["Location"]
            upload = urllib.parse.urlsplit(location)
            if not upload.path.startswith(path + "blobs/uploads/"):
                raise ValueError("unexpected upload location")
            query = urllib.parse.parse_qsl(upload.query) + [("digest", digest)]
            send("PUT", upload.path + "?" + urllib.parse.urlencode(query), data)
        else:
            obj = json.loads(data)
            media = obj["mediaType"]
            if obj["schemaVersion"] != 2:
                raise ValueError("unsupported manifest version")
            if media in ("application/vnd.oci.image.index.v1+json",
                         "application/vnd.docker.distribution.manifest.list.v2+json"):
                for image in obj["manifests"]:
                    copy(repo, image["digest"], True, depth + 1)
            elif media in ("application/vnd.oci.image.manifest.v1+json",
                           "application/vnd.docker.distribution.manifest.v2+json"):
                for layer in [obj["config"], *obj["layers"]]:
                    copy(repo, layer["digest"], False, depth + 1)
            else:
                raise ValueError("unsupported manifest type")
            send("PUT", path + "manifests/" + digest, data, media)
            stored = send("HEAD", path + "manifests/" + digest, media=media)
            if stored.get("Docker-Content-Digest") != digest:
                raise ValueError("registry returned a different digest")
        visited.add(key)

    for reference in references:
        if not reference.startswith(PREFIX) or not ROOT.fullmatch(reference[len(PREFIX):]):
            raise ValueError("only a digest from the isolated acceptance tenant is allowed")
        repo, digest = reference[len(PREFIX):].split("@")
        copy(repo, digest, True, 0)
        print("Verified", reference)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", help="GitHub Actions heimdall-oci ZIP")
    parser.add_argument("references", nargs="+", help="pinned bundle and image references from the accepted build")
    args = parser.parse_args()
    with zipfile.ZipFile(args.archive) as zf:
        copy_roots(zf, args.references)
