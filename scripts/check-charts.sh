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
for chart in almanac almanac-agent; do
    helm_check lint --strict "$chart" -f "$chart/ci.yaml"
    manifest=$(helm_check template "$chart" "$chart" -f "$chart/ci.yaml")
    for expected in 'kind: NetworkPolicy' 'automountServiceAccountToken: false' 'type: Recreate' \
        'readOnlyRootFilesystem: true' 'allowPrivilegeEscalation: false' 'drop: ["ALL"]' 'runAsNonRoot: true'; do
        printf '%s\n' "$manifest" | grep -Fq "$expected"
    done
    # Exercise the rendered init command with a simulated Secret projection.
    image=$(printf '%s\n' "$manifest" | awk '/image: docker.io\/library\/busybox@sha256:/ {print $2}')
    script=$(printf '%s\n' "$manifest" | sed -n '/^              umask 077$/,/^              done$/p')
    test -n "$script"
    docker run --rm --read-only --network none --user 10001:10001 --cap-drop ALL \
        --security-opt no-new-privileges --tmpfs /projection:mode=1777 --tmpfs /private:mode=1777 \
        "$image" /bin/sh -ec '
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
        if printf '%s\n' "$manifest" | grep -Eq '^kind: Service$|^  ingress:'; then exit 1; fi
    fi
done
migration=$(helm_check template upgrade almanac -f almanac/ci.yaml --set mode=migration)
printf '%s\n' "$migration" | grep -q '^kind: Job$'
if printf '%s\n' "$migration" | grep -Eq '^kind: (Deployment|Service)$|tls.key|keyset|initial-admin|^  ingress:'; then
    echo 'Migration exposes server resources' >&2
    exit 1
fi
