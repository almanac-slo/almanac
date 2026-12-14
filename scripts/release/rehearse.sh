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
phase=${RELEASE_PHASE:-all}
version=${RELEASE_VERSION:-0.0.0-rehearsal.g${revision:0:12}}
[[ $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rehearsal\.g[0-9a-f]{12})?$ ]]
case "$phase" in
    all) input="$dir/input"; out="$dir/output" ;;
    build|audit) input="$PWD/candidate"; out="$PWD/verified" ;;
    *) exit 2 ;;
esac
if [[ $phase != audit ]]; then
    mkdir "$input"
    builder=$(docker buildx create --driver docker-container \
        --driver-opt image=moby/buildkit@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c)
    scanner=docker/buildkit-syft-scanner@sha256:a190379321cf51fba8c284a1834555b55e7bf58d577d574db23370461defc430
    for name in almanac almanac-agent; do
        component=app
        if [[ $name == almanac-agent ]]; then component=agent; fi
        repository="ghcr.io/almanac-slo/$name"
        mkdir "$input/$name"
        docker buildx build --builder "$builder" --platform linux/amd64,linux/arm64 \
            --target runtime --file "deploy/$component/Dockerfile" --tag "$repository:$version" \
            --label org.opencontainers.image.source=https://github.com/almanac-slo/almanac \
            --label org.opencontainers.image.revision="$revision" --label org.opencontainers.image.version="$version" \
            --label org.opencontainers.image.licenses=Apache-2.0 --label org.opencontainers.image.title="$name" \
            --provenance=mode=min --attest "type=sbom,generator=$scanner" \
            --metadata-file "$input/$name/metadata.json" --output "type=oci,tar=false,dest=$input/$name/oci" .
    done
fi
if [[ $phase == build ]]; then exit 0; fi
mkdir "$out"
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

python_image=python:3.13-alpine@sha256:b47659d21a60135f52f162f9a9234784dcef99bdbaf6cd57c8486bfd0eddb29d
pack() {
    docker run "${offline[@]}" -i -v "$1:/work:ro" -v "$dir/sbom:/sbom" -v "$out:/out" -w /work \
        "$python_image" python - "$revision" "$version" "$name" "$2" < scripts/release/check-oci.py
}
for name in almanac almanac-agent; do
    repository="ghcr.io/almanac-slo/$name"
    pack "$input/$name" image > "$dir/$name.json"
    digest=$(docker run "${offline[@]}" -i "$python_image" python -c 'import json,sys; print(json.load(sys.stdin)["digest"])' < "$dir/$name.json")
    [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]
    for arch in amd64 arm64; do
        echo "Checking $name linux/$arch for known vulnerabilities"
        docker run "${offline[@]}" "${db[@]}" -e GRYPE_DB_AUTO_UPDATE=false \
            -v "$dir/db:/db:ro" -v "$dir/sbom:/sbom:ro" "$grype" "sbom:/sbom/$arch.json" --fail-on high
        # A compromised builder could omit packages from its own inventory.
        docker run "${offline[@]}" "${db[@]}" -e GRYPE_DB_AUTO_UPDATE=false \
            -v "$dir/db:/db:ro" -v "$out:/out:ro" "$grype" "oci-archive:/out/$name.tar" \
            --platform "linux/$arch" --fail-on high
        rm "$dir/sbom/$arch.json"
    done

    cp -R "deploy/charts/$name" "$dir/"
    sed "s/^  digest: \"\"$/  digest: $digest/" "deploy/charts/$name/values.yaml" > "$dir/$name/values.yaml"
    sed '/^image:$/d; /^  digest:/d' "deploy/charts/$name/ci.yaml" > "$dir/site.yaml"
    helm package "$name" --version "$version" --app-version "$version"
    package="$name-$version.tgz"
    tar -tzf "$dir/$package" > "$dir/files"
    if grep -E '/(ci\.yaml$|tests/)' "$dir/files"; then exit 1; fi
    helm template "$name" "$package" -f site.yaml > "$dir/rendered"
    grep -F "image: \"$repository@$digest\"" "$dir/rendered"
    pack "$dir" chart > "$dir/$name-chart.json"
done

oras=ghcr.io/oras-project/oras@sha256:5fabb4e523de1781443c227fca62782a51aeacd044413c07f54dc64935d7f013
for asset in almanac almanac-agent almanac-chart almanac-agent-chart; do
    docker run "${offline[@]}" -v "$out:/out:ro" -v "$dir:/check" "$oras" \
        cp --from-oci-layout "/out/$asset.tar:$version" --to-oci-layout "/check/$asset-copy:$version"
done

# Fetch the fixed init image separately from the offline scanner.
init=$(awk '/image: cgr[.]dev\/chainguard\/busybox@/ {print $2}' deploy/charts/almanac/templates/workload.yaml)
[[ $init =~ ^cgr[.]dev/chainguard/busybox@sha256:[a-f0-9]{64}$ ]]
grep -F "image: $init" deploy/charts/almanac-agent/templates/workload.yaml
for arch in amd64 arm64; do
    mkdir "$dir/$arch"
    docker run "${restricted[@]}" -v "$dir/$arch:/layout" "$oras" \
        cp --platform "linux/$arch" "$init" --to-oci-layout /layout:init
    docker run "${offline[@]}" "${db[@]}" -e GRYPE_DB_AUTO_UPDATE=false \
        -v "$dir/db:/db:ro" -v "$dir/$arch:/layout:ro" "$grype" oci-dir:/layout --platform "linux/$arch" --fail-on high
done
docker run "${offline[@]}" -i -v "$dir:/work:ro" -w /work "$python_image" \
    python - "$revision" "$version" "$init" "${GITHUB_RUN_ID:-local}" "${GITHUB_RUN_ATTEMPT:-1}" > "$out/release.json" <<'PY'
import json, sys
from pathlib import Path
commit, version, init, run, attempt = sys.argv[1:]
assets = {name: json.loads(Path(name + ".json").read_text())
          for name in ("almanac", "almanac-agent", "almanac-chart", "almanac-agent-chart")}
print(json.dumps(dict(repository="almanac-slo/almanac", commit=commit, version=version,
                      init=init, run=run, attempt=attempt, assets=assets), sort_keys=True))
PY
cat "$out/release.json"
