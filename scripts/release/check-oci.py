"""Check the unsigned BuildKit output before using its index digest in Helm."""
import hashlib
import json
import re
import sys
from pathlib import Path


def blob(digest):
    if not re.fullmatch(r"sha256:[a-f0-9]{64}", digest):
        raise ValueError("invalid OCI digest")
    data = (Path("oci/blobs/sha256") / digest[7:]).read_bytes()
    if hashlib.sha256(data).hexdigest() != digest[7:]:
        raise ValueError(f"corrupt OCI blob {digest}")
    return json.loads(data)


revision, version = sys.argv[1:]
index = json.loads(Path("metadata.json").read_text())["containerimage.digest"]
manifests = blob(index)["manifests"]
if len(manifests) != 4:
    raise ValueError("expected two images and two attestation manifests")
for arch in ("amd64", "arm64"):
    image, = [m for m in manifests if m["platform"]["os"] == "linux" and m["platform"]["architecture"] == arch]
    digest = image["digest"]
    manifest = blob(digest)
    config = blob(manifest["config"]["digest"])
    labels = config["config"]["Labels"]
    if labels["org.opencontainers.image.revision"] != revision or labels["org.opencontainers.image.version"] != version:
        raise ValueError(f"wrong release labels for {arch}")
    if config["architecture"] != arch or config["os"] != "linux" or config["config"]["User"] != "10001:10001":
        raise ValueError(f"unexpected runtime for {arch}")
    evidence, = [m for m in manifests if m.get("annotations", {}).get("vnd.docker.reference.digest") == digest]
    predicates = set()
    for layer in blob(evidence["digest"])["layers"]:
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
print(index)
