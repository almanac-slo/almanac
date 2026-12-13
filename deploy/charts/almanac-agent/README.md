# Almanac agent

Pre-release chart for one registered identity. Use a separate release and
credential per identity. Provide the verified image repository and digest in
`image.repository` and `image.digest`, an HTTPS origin in `backendURL` and
the name of an existing Secret in `existingSecret`. The default repository
is planned. The source tree's ci.yaml is a render-only fixture.

The Secret must contain `token`. Set `privateCA: true` to also mount `ca.pem`.
Keep credentials out of Helm values. The init container stages one Secret
generation in memory. Replace the pod after rotating the Secret.
For the release below, update the existing Secret, then run
`kubectl rollout restart deployment/collector` in the release namespace.
Check for a fresh successful collection before retiring the previous credential
if using an overlap window. Helm rollback restores chart settings only. Keep
the current valid credential available under the restored Secret name.

Use a dedicated namespace enforcing Restricted admission and NetworkPolicy.
Allow the backend and only assigned datasources via `destinations`, each
with a TCP port and a peer (ipBlock host /32 or /128, or namespaceSelector
and podSelector together with matchLabels). Account for Service translation
by the CNI and review other additive policies. DNS assumes kube-system pods
with k8s-app=kube-dns. Adapt the policy before using node-local DNS.

Run `helm install collector ./deploy/charts/almanac-agent -f agent.yaml --wait`.
The agent has no inbound Service. Confirm ownership, heartbeat, configuration
and fresh observations in Almanac. A running pod alone cannot prove collection.
