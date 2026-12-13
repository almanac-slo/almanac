#!/usr/bin/env bash
# A disposable, single-node cluster. Never target an operator's kubeconfig.
set -euo pipefail
umask 077
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted && ${RUNNER_OS:-} == Linux ]] || {
    echo 'Requires a disposable Linux GitHub-hosted runner (privileged K3s)' >&2
    exit 1
}
dir=$(mktemp -d)
node=''
cleanup() {
    if [[ -n "$node" ]]; then
        if (( $1 != 0 )); then
            kubectl get pods -A -o wide || true
            kubectl get events -n almanac --field-selector type=Warning || true
        fi
        docker rm -fv "$node" >/dev/null
    fi
    rm -rf "$dir"
}
trap 'cleanup $?' EXIT
kubectl() { docker exec -i "$node" /bin/kubectl "$@"; }
helm() {
    docker run --rm --network "container:$node" --cap-drop ALL --security-opt no-new-privileges \
        --user "$(id -u):$(id -g)" -e HOME=/tmp \
        -v "$dir/kubeconfig:/config:ro" -v "$PWD/deploy/charts:/charts:ro" -w /charts \
        alpine/helm@sha256:7a67b35df96f2ebc295072d4748a82853224c8ea70eed5aaddc107482d0589ba \
        --kubeconfig /config --namespace almanac "$@"
}
load_image() {
    local ref="localhost/$1:ci" digest
    docker tag "$1:ci" "$ref"
    local ctr=(docker exec -i "$node" /bin/ctr --address /run/k3s/containerd/containerd.sock --namespace k8s.io images)
    # The K3s transfer service has no unpack platform for the native snapshotter.
    docker save "$ref" | "${ctr[@]}" import --local --snapshotter native --base-name "localhost/$1" --digests - >&2
    digest=$("${ctr[@]}" ls | awk -v ref="$ref" '$1==ref {print $3}')
    [[ $digest =~ ^sha256:[a-f0-9]{64}$ ]] || return 1
    printf '%s' "$digest"
}
client() { kubectl exec -i client -- python - "$1" < scripts/helm/journey.py; }

node=$(docker run --privileged -d rancher/k3s:v1.35.10-k3s1@sha256:8262ca99a558dca0c0437443421986480b2359f9118f2371359f88a41514522f \
    server --snapshotter=native --disable=traefik,servicelb,metrics-server,local-storage)
docker exec "$node" /bin/kubectl version --client
for ((i=0; i<60; i++)); do
    if kubectl get nodes -o name 2>/dev/null | grep -q '^node/'; then break; fi
    sleep 2
done
kubectl wait --for=condition=Ready node --all --timeout=90s
docker exec "$node" cat /etc/rancher/k3s/k3s.yaml > "$dir/kubeconfig"
kubectl create namespace almanac
kubectl label namespace almanac pod-security.kubernetes.io/enforce=restricted
for namespace in default almanac; do
    kubectl -n "$namespace" wait --for=create serviceaccount/default --timeout=60s
done

# Use the same pinned fixture images and Go builder as the Compose journey.
postgres=$(awk '/image: postgres:/ {print $2}' compose.yaml)
metrics=$(awk '/image: victoriametrics\/victoria-metrics:/ {print $2}' compose.yaml)
builder=$(awk '/^FROM .*golang:/ {print $(NF-2)}' deploy/app/Dockerfile)
kubectl run metrics --image="$metrics" --port=8428
kubectl expose pod metrics --port=8428
kubectl run client --image=python:3.13-alpine@sha256:b47659d21a60135f52f162f9a9234784dcef99bdbaf6cd57c8486bfd0eddb29d --command -- sleep 1200

server_digest=$(load_image almanac)
agent_digest=$(load_image almanac-agent)
keyset_id=00000000-0000-4000-8000-000000000001
mkdir "$dir/files"
fixture=(--rm --network none --user "$(id -u):$(id -g)" -v "$dir/files:/fixture" -w /fixture)
docker run "${fixture[@]}" "$builder" sh -ec '
    umask 077
    openssl rand -hex 32 | tr -d "\n" > password
    openssl rand -hex 32 | tr -d "\n" > postgres
    printf "postgres://postgres:%s@db.default.svc:5432/postgres?sslmode=disable" "$(cat postgres)" > database-url
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
        -subj /CN=almanac.almanac.svc -addext subjectAltName=DNS:almanac.almanac.svc \
        -keyout tls.key -out tls.crt
'
docker run "${fixture[@]}" almanac:ci /usr/local/bin/almanac secrets provision-source-keyset \
    --file=/fixture/keyset --keyset-id="$keyset_id"
for file in database-url postgres tls.key tls.crt keyset password; do
    docker cp "$dir/files/$file" "$node:/tmp/$file"
done
kubectl create secret generic postgres --from-file=password=/tmp/postgres
kubectl apply -f - <<YAML
apiVersion: v1
kind: Pod
metadata:
  name: db
  labels: {run: db}
spec:
  automountServiceAccountToken: false
  volumes:
    - name: password
      secret: {secretName: postgres}
  containers:
    - name: postgres
      image: $postgres
      volumeMounts:
        - {name: password, mountPath: /password, readOnly: true}
      env:
        - {name: POSTGRES_PASSWORD_FILE, value: /password/password}
      readinessProbe:
        exec:
          command: ["pg_isready", "-h", "127.0.0.1", "-U", "postgres"]
        periodSeconds: 2
YAML
kubectl expose pod db --port=5432 --target-port=5432
kubectl wait --for=condition=Ready pod/db pod/metrics pod/client --timeout=120s
kubectl -n almanac create secret generic upgrade --from-file=database-url=/tmp/database-url
database='[{"port":5432,"peer":{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"default"}},"podSelector":{"matchLabels":{"run":"db"}}}}]'
server=(--set image.repository=localhost/almanac,image.digest="$server_digest" --set-json "destinations=$database")
helm install schema almanac "${server[@]}" --set mode=migration,existingSecret=upgrade --wait --wait-for-jobs
kubectl -n almanac wait --for=condition=complete job/schema-migrate --timeout=60s
helm uninstall schema
kubectl -n almanac delete secret upgrade
kubectl -n almanac create secret generic server --from-file=database-url=/tmp/database-url \
    --from-file=tls.crt=/tmp/tls.crt --from-file=tls.key=/tmp/tls.key \
    --from-file=source-secret-keyset.json=/tmp/keyset --from-file=initial-admin-password=/tmp/password
clients='[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"default"}},"podSelector":{"matchLabels":{"run":"client"}}},{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"almanac"}},"podSelector":{"matchLabels":{"app.kubernetes.io/instance":"collector"}}}]'
server+=(--set existingSecret=server,publicOrigin=https://almanac.almanac.svc,keysetID="$keyset_id" --set-json "clients=$clients")
helm install almanac almanac "${server[@]}" --set bootstrap=true --wait
kubectl -n almanac rollout status deployment/almanac --timeout=120s
for file in password tls.crt; do
    kubectl exec -i client -- sh -c "umask 077; cat > /tmp/$file" < "$dir/files/$file"
done
client bootstrap
kubectl label pod client run=unselected --overwrite
client deny
kubectl label pod client run=client --overwrite

# Remove the bootstrap credential and require a fresh pod to serve existing data.
kubectl -n almanac patch secret server --type=json -p='[{"op":"remove","path":"/data/initial-admin-password"}]'
helm upgrade almanac almanac "${server[@]}" --set bootstrap=false --wait
kubectl -n almanac rollout status deployment/almanac --timeout=120s
stage_token() {
    kubectl exec client -- cat /tmp/token | docker exec -i "$node" sh -ec 'umask 077; cat >/tmp/token'
    kubectl -n almanac create secret generic collector --from-file=token=/tmp/token --from-file=ca.pem=/tmp/tls.crt \
        --dry-run=client -o yaml | kubectl -n almanac apply --server-side -f -
}
stage_token
backend='{"port":8080,"peer":{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"almanac"}},"podSelector":{"matchLabels":{"app.kubernetes.io/instance":"almanac"}}}}'
datasource='{"port":8428,"peer":{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"default"}},"podSelector":{"matchLabels":{"run":"metrics"}}}}'
helm install collector almanac-agent --set image.repository=localhost/almanac-agent,image.digest="$agent_digest" \
    --set existingSecret=collector,backendURL=https://almanac.almanac.svc,privateCA=true --set-json "destinations=[$backend,$datasource]" --wait
client collect

# The old token is now retired. Restart to stage its replacement and drop open connections.
stage_token
helm upgrade collector almanac-agent --reuse-values --set-json "destinations=[$backend]" --wait
kubectl -n almanac rollout restart deployment/collector
kubectl -n almanac rollout status deployment/collector --timeout=120s
client blocked
helm rollback collector 1 --wait
client recovered
