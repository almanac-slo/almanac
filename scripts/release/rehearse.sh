#!/usr/bin/env bash
set -euo pipefail
dir=$(mktemp -d)
builder=''
cleanup() {
    rm -rf "$dir"
    if [[ -n "$builder" ]]; then docker buildx rm "$builder"; fi
}
trap cleanup EXIT

revision=$(git rev-parse HEAD)
version="0.0.0-rehearsal.g${revision:0:12}"
builder=$(docker buildx create --driver docker-container \
    --driver-opt image=moby/buildkit@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c)
scanner=docker/buildkit-syft-scanner@sha256:a190379321cf51fba8c284a1834555b55e7bf58d577d574db23370461defc430
restricted=(--rm --user "$(id -u):$(id -g)" --cap-drop ALL --security-opt no-new-privileges)
offline=("${restricted[@]}" --network none)
grype=anchore/grype@sha256:661583704a253c0448ed63998b5ea2cd9d5a76ee71eedc4aed439b8ce3e93a1c
db=(--read-only --tmpfs /tmp:mode=1777,noexec,nosuid,nodev
    -e GRYPE_CHECK_FOR_APP_UPDATE=false -e GRYPE_DB_CACHE_DIR=/db -e HOME=/tmp)
mkdir "$dir/db" "$dir/sbom"
# Only the database update gets network access. It cannot see build inputs.
docker run "${restricted[@]}" "${db[@]}" -v "$dir/db:/db" "$grype" db update
helm() {
    docker run "${offline[@]}" -v "$dir:/work" -w /work \
        alpine/helm@sha256:7a67b35df96f2ebc295072d4748a82853224c8ea70eed5aaddc107482d0589ba "$@"
}

for name in almanac almanac-agent; do
    component=app
    if [[ $name == almanac-agent ]]; then component=agent; fi
    repository="ghcr.io/almanac-slo/$name"
    docker buildx build --builder "$builder" --platform linux/amd64,linux/arm64 \
        --target runtime --file "deploy/$component/Dockerfile" --tag "$repository:$version" \
        --label org.opencontainers.image.source=https://github.com/almanac-slo/almanac \
        --label org.opencontainers.image.revision="$revision" --label org.opencontainers.image.version="$version" \
        --label org.opencontainers.image.licenses=Apache-2.0 \
        --provenance=mode=min --attest "type=sbom,generator=$scanner" \
        --metadata-file "$dir/metadata.json" --output "type=oci,tar=false,dest=$dir/oci" .
    digest=$(docker run "${offline[@]}" -i -v "$dir:/work:ro" -v "$dir/sbom:/sbom" -w /work \
        python:3.13-alpine@sha256:b47659d21a60135f52f162f9a9234784dcef99bdbaf6cd57c8486bfd0eddb29d \
        python - "$revision" "$version" < scripts/release/check-oci.py)
    [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]
    for arch in amd64 arm64; do
        echo "Checking $name linux/$arch for known vulnerabilities"
        docker run "${offline[@]}" "${db[@]}" -e GRYPE_DB_AUTO_UPDATE=false \
            -v "$dir/db:/db:ro" -v "$dir/sbom:/sbom:ro" "$grype" "sbom:/sbom/$arch.json" --fail-on high
        rm "$dir/sbom/$arch.json"
    done
    rm -rf "$dir/oci"

    cp -R "deploy/charts/$name" "$dir/"
    sed "s/^  digest: \"\"$/  digest: $digest/" "deploy/charts/$name/values.yaml" > "$dir/$name/values.yaml"
    sed '/^image:$/d; /^  digest:/d' "deploy/charts/$name/ci.yaml" > "$dir/site.yaml"
    helm package "$name" --version "$version" --app-version "$version"
    package="$name-$version.tgz"
    tar -tzf "$dir/$package" > "$dir/files"
    if grep -E '/(ci\.yaml$|tests/)' "$dir/files"; then exit 1; fi
    helm template "$name" "$package" -f site.yaml > "$dir/rendered"
    grep -F "image: \"$repository@$digest\"" "$dir/rendered"
done
