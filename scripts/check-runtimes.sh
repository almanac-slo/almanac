#!/bin/sh
set -eu

tag=${1:?image tag required}
listing=$(mktemp)
container=''
cleanup() {
    if [ -n "$container" ]; then docker rm -v "$container" >/dev/null; fi
    rm -f "$listing"
}
trap cleanup EXIT
for image in "almanac:$tag" "almanac-agent:$tag"; do
    test "$(docker image inspect --format '{{.Config.User}}' "$image")" = 10001:10001
    container=$(docker create --network none "$image")
    docker export "$container" | tar -tf - > "$listing"
    docker rm -v "$container" >/dev/null
    container=''
    grep -qx 'etc/ssl/certs/ca-certificates.crt' "$listing"
    if grep -E '(^|/)(sh|bash|busybox|apk|apt|apt-get|curl|init(-test)?[.]sh)$' "$listing"; then
        echo "Unexpected local tooling in $image" >&2
        exit 1
    fi
done
set -- --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges
docker run "$@" "almanac:$tag"
# An unconfigured agent must reach its own error handler and refuse to start.
status=0
message=$(docker run "$@" "almanac-agent:$tag" 2>&1) || status=$?
if [ "$status" -ne 1 ] || [ "$message" != 'almanac-agent: operation failed' ]; then
    echo 'Expected a clean refusal from the unconfigured agent' >&2
    exit 1
fi
