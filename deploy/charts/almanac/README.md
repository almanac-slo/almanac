# Almanac server

Pre-release chart for an external PostgreSQL installation. Use a dedicated
namespace with Restricted pod admission and an enforcing NetworkPolicy plugin.
Review all additive policies. DNS assumes CoreDNS in kube-system with the
k8s-app=kube-dns label. Adapt policy before using node-local DNS. The HTTPS
Service is internal. Configure the gateway separately and preserve TLS through
to the server.

Set `image.repository` and the verified multi-platform `image.digest`. The
default repository is reserved for the planned release. The example digest in
the source tree's ci.yaml is a rendering fixture. Provide a nonempty list of
`destinations` for the database, each with a TCP port and a peer (an ipBlock
host /32 or /128, or both namespaceSelector and podSelector with matchLabels).
Use the destination port seen by the CNI. Never put secret contents into values.

1. Back up PostgreSQL. Run schema upgrades separately using a fresh release
   name, `mode: migration` and `existingSecret` naming a database-only Secret
   with key `database-url`. Use a verified TLS connection. Install using
   `helm install upgrade-001 ./deploy/charts/almanac -f migration.yaml --wait --wait-for-jobs`.
   Inspect the Job before uninstalling that release. Never change a serving
   release into a migration or assume Helm rollback restores database state.
2. For `mode: server`, specify the HTTPS `publicOrigin`, the provisioned
   `keysetID` and a nonempty `clients` list of allowed peers for HTTPS. Create
   a separate Secret named by `existingSecret` with keys `database-url`,
   `tls.crt`, `tls.key` and `source-secret-keyset.json`. Protect and back up
   the keyset separately. Use the same keyset on restarts and upgrades.
3. For a new database set `bootstrap: true` and include `initial-admin-password`
   without a trailing newline. Install using
   `helm install almanac ./deploy/charts/almanac -f server.yaml --wait`.
   Complete onboarding as admin, upgrade with bootstrap disabled and remove
   the initial password from the Secret.

The init container copies one Secret generation into memory. Replace the pod
after rotating files. Recreate upgrades interrupt service. Validate connectivity,
backup recovery and database grants in isolation before production use.
