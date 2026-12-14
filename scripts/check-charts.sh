#!/bin/sh
set -eu
helm_check() {
    docker run --rm --network none --cap-drop ALL --security-opt no-new-privileges \
        -v "$PWD/deploy/charts:/charts:ro" -w /charts \
        alpine/helm@sha256:7a67b35df96f2ebc295072d4748a82853224c8ea70eed5aaddc107482d0589ba "$@"
}
reject() {
    if helm_check template "$chart" "$chart" -f "$chart/ci.yaml" --set "$1" >/dev/null 2>&1; then
        echo "Unexpectedly accepted $1" >&2
        exit 1
    fi
}
docker run --rm --network none --cap-drop ALL --security-opt no-new-privileges \
    -v "$PWD/deploy/charts:/apps:ro" -w /apps \
    helmunittest/helm-unittest@sha256:417b0cd795f7448a0489d4434997b032074a8c89268abc35f37a334621dd224e \
    --strict almanac almanac-agent
for chart in almanac almanac-agent; do
    helm_check lint --strict "$chart" -f "$chart/ci.yaml"
    manifest=$(helm_check template "$chart" "$chart" -f "$chart/ci.yaml")
    # Exercise the rendered init command with a simulated Secret projection.
    image=$(printf '%s\n' "$manifest" | awk '/image: cgr[.]dev\/chainguard\/busybox@sha256:/ {print $2}')
    script=$(printf '%s\n' "$manifest" | sed -n '/^              umask 077$/,/^              done$/p')
    test -n "$script"
    docker run --rm --read-only --network none --user 10001:10001 --cap-drop ALL \
        --security-opt no-new-privileges --tmpfs /projection:mode=1777 --tmpfs /private:mode=1777 \
        --entrypoint /bin/sh "$image" -ec '
            mkdir /projection/generation
            printf fixture > /projection/generation/token
            ln -s generation /projection/..data
            /bin/sh -ec "$1"
            test "$(cat /private/token)" = fixture
            test "$(stat -c %a /private/token)" = 600
        ' check "$script"
    reject image.digest=latest
    reject existingSecret=
    reject 'destinations[0].peer.ipBlock.cidr=0.0.0.0/0'
    if [ "$chart" = almanac-agent ]; then
        reject backendURL=http://example.org
    fi
done
