"""Check the unsigned BuildKit output before using its index digest in Helm."""
import hashlib
import json
import re
import sys
import tarfile
from io import BytesIO
from pathlib import Path


def verified(digest):
    if not re.fullmatch(r"sha256:[a-f0-9]{64}", digest):
        raise ValueError("invalid OCI digest")
    data = (Path("oci/blobs/sha256") / digest[7:]).read_bytes()
    if hashlib.sha256(data).hexdigest() != digest[7:]:
        raise ValueError(f"corrupt OCI blob {digest}")
    files.add(digest)
    return data


def blob(digest):
    return json.loads(verified(digest))


def pack(name, root, media_type, blobs):
    # Reconstruct the layout from verified blobs only. Never copy builder paths.
    path = Path("/out") / f"{name}.tar"
    with tarfile.open(path, "x") as archive:
        def add(filename, data):
            entry = tarfile.TarInfo(filename)
            entry.size = len(data)
            archive.addfile(entry, BytesIO(data))

        descriptor = {"mediaType": media_type, "digest": root, "size": len(blobs[root]),
                      "annotations": {"org.opencontainers.image.ref.name": version}}
        add("oci-layout", b'{"imageLayoutVersion":"1.0.0"}')
        add("index.json", json.dumps({"schemaVersion": 2, "manifests": [descriptor]}).encode())
        for digest in sorted(blobs):
            add(f"blobs/sha256/{digest[7:]}", blobs[digest])
    with path.open("rb") as stream:
        checksum = hashlib.file_digest(stream, "sha256").hexdigest()
    return {"digest": root, "sha256": checksum}


def chart():
    blobs = {}

    def store(media_type, data):
        digest = "sha256:" + hashlib.sha256(data).hexdigest()
        blobs[digest] = data
        return {"mediaType": media_type, "digest": digest, "size": len(data)}

    config = {"apiVersion": "v2", "name": name, "type": "application",
              "version": version, "appVersion": version}
    layer = store("application/vnd.cncf.helm.chart.content.v1.tar+gzip",
                  Path(f"{name}-{version}.tgz").read_bytes())
    manifest = {"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
                "config": store("application/vnd.cncf.helm.config.v1+json", json.dumps(config).encode()),
                "layers": [layer]}
    root = store(manifest["mediaType"], json.dumps(manifest).encode())
    result = pack(name + "-chart", root["digest"], root["mediaType"], blobs)
    result["package"] = layer["digest"]
    return result


revision, version, name, mode = sys.argv[1:]
if mode == "chart":
    print(json.dumps(chart()))
    sys.exit()
files = set()
platforms = {}
index = json.loads(Path("metadata.json").read_text())["containerimage.digest"]
root = blob(index)
if root["mediaType"] != "application/vnd.oci.image.index.v1+json":
    raise ValueError("expected OCI image index")
manifests = root["manifests"]
if len(manifests) != 4:
    raise ValueError("expected two images and two attestation manifests")
for arch in ("amd64", "arm64"):
    image, = [m for m in manifests if m["platform"]["os"] == "linux" and m["platform"]["architecture"] == arch]
    digest = image["digest"]
    platforms[arch] = digest
    manifest = blob(digest)
    if not manifest["layers"]:
        raise ValueError("empty runtime")
    for layer in manifest["layers"]:
        verified(layer["digest"])
    config = blob(manifest["config"]["digest"])
    labels = config["config"]["Labels"]
    if (labels["org.opencontainers.image.revision"] != revision
            or labels["org.opencontainers.image.version"] != version
            or labels["org.opencontainers.image.title"] != name
            or labels["org.opencontainers.image.source"] != "https://github.com/almanac-slo/almanac"):
        raise ValueError(f"wrong release labels for {arch}")
    if config["architecture"] != arch or config["os"] != "linux" or config["config"]["User"] != "10001:10001":
        raise ValueError(f"unexpected runtime for {arch}")
    evidence, = [m for m in manifests if m.get("annotations", {}).get("vnd.docker.reference.digest") == digest]
    predicates = set()
    attestations = blob(evidence["digest"])
    verified(attestations["config"]["digest"])
    for layer in attestations["layers"]:
        statement = blob(layer["digest"])
        if not any(s["digest"].get("sha256") == digest[7:] for s in statement["subject"]):
            raise ValueError(f"wrong attestation subject for {arch}")
        if not statement["predicate"]:
            raise ValueError(f"empty attestation for {arch}")
        if statement["predicateType"] == "https://spdx.dev/Document":
            sbom = statement["predicate"]
            if not any(ref.get("referenceLocator", "").startswith("pkg:golang/")
                       for package in sbom["packages"] for ref in package.get("externalRefs", [])):
                raise ValueError(f"missing Go inventory for {arch}")
            with Path(f"/sbom/{arch}.json").open("x") as output:
                json.dump(sbom, output)
        predicates.add(statement["predicateType"])
    if "https://spdx.dev/Document" not in predicates or not predicates.intersection({
        "https://slsa.dev/provenance/v0.2", "https://slsa.dev/provenance/v1",
    }):
        raise ValueError(f"missing SBOM or provenance for {arch}")
result = pack(name, index, root["mediaType"], {d: verified(d) for d in files})
result["platforms"] = platforms
print(json.dumps(result))
