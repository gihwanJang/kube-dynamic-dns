# Deployment (Kubernetes)

The manifests in [`k8s/`](k8s) deploy a single replica with a PersistentVolumeClaim for the SQLite database.

## Image

Pre-built multi-arch images are published to the GitHub Container Registry as `ghcr.io/gihwanjang/kube-dynamic-dns` for every release (`latest`, and version tags such as `1.2.3` and `1.2`; see [Releasing](../docs/releasing.md)). Pin a version tag in production instead of `latest`. To build and push your own multi-arch image:

```bash
docker buildx build --platform linux/amd64,linux/arm64 \
  -t <registry>/kube-dynamic-dns:<tag> --push .
```

If you use your own image, update `image:` in [`k8s/deployment.yaml`](k8s/deployment.yaml). If the registry is private, add an `imagePullSecret`.

## Secrets

Credentials are never stored in the repository. Create the Secret `kube-dynamic-dns` before applying the manifests. Example for Cloudflare:

```bash
kubectl apply -f deploy/k8s/namespace.yaml
kubectl -n kube-dynamic-dns create secret generic kube-dynamic-dns \
  --from-literal=CLOUDFLARE_API_TOKEN='<token with Zone DNS Edit permission>' \
  --from-literal=CLOUDFLARE_ZONE_ID='<zone id>' \
  --from-literal=ADMIN_PASSWORD='<initial admin password>'
```

- When you load a password with `--from-file`, make sure the file has no trailing newline (`printf %s ... > file`); the newline becomes part of the password.
- For another DNS provider, set `DNS_PROVIDER` (`route53`, `google`, `azure`) in the Deployment's `env` and put the provider settings in the Secret. See [Configuration](../docs/configuration.md) and [DNS providers](../docs/dns-providers.md).
  - Route 53: `ROUTE53_HOSTED_ZONE_ID` plus `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`. On EKS, prefer IRSA or Pod Identity and bind a role to the service account instead of using keys.
  - Google Cloud DNS: `GOOGLE_DNS_MANAGED_ZONE`, `GOOGLE_CLOUD_PROJECT`. Use GKE Workload Identity, or mount a service account key file and set `GOOGLE_APPLICATION_CREDENTIALS`.
  - Azure DNS: `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET` (or AKS Workload Identity), `AZURE_SUBSCRIPTION_ID`, `AZURE_RESOURCE_GROUP`, `AZURE_DNS_ZONE`.
- If your Cloudflare token has a client IP filter, allow the egress IPs of your nodes. Otherwise sync fails with `10000 Authentication error` (401).

## Deploy

```bash
kubectl apply -k deploy/k8s
kubectl -n kube-dynamic-dns rollout status deploy/kube-dynamic-dns
```

- The SQLite database lives on the PVC `kube-dynamic-dns-data` (1Gi, `ReadWriteOnce`, default StorageClass). Run only one replica.
- The web UI and API are not exposed outside the cluster. Use port forwarding, or add your own Ingress/Gateway with TLS.

```bash
kubectl -n kube-dynamic-dns port-forward svc/kube-dynamic-dns 58080:80
# http://localhost:58080 (admin / ADMIN_PASSWORD)
```

### Clusters without a StorageClass

If the cluster has no dynamic provisioning, you can keep the data on a node with `hostPath` and pin the pod to that node. Create a local overlay (outside this directory) such as:

```yaml
# kustomization.yaml
resources:
  - <path-to>/deploy/k8s
patches:
  - target: {kind: PersistentVolumeClaim, name: kube-dynamic-dns-data}
    patch: |
      $patch: delete
      apiVersion: v1
      kind: PersistentVolumeClaim
      metadata: {name: kube-dynamic-dns-data, namespace: kube-dynamic-dns}
  - target: {kind: Deployment, name: kube-dynamic-dns}
    patch: |
      - op: add
        path: /spec/template/spec/nodeSelector
        value: {kubernetes.io/hostname: <node-name>}
      - op: replace
        path: /spec/template/spec/volumes/0
        value:
          name: data
          hostPath: {path: /var/lib/kube-dynamic-dns, type: DirectoryOrCreate}
```

## Example: register a record

Create an A record and link two gateway IPs with TCP health checks:

```bash
B=http://localhost:58080/api/v1; H="Authorization: Bearer $TOKEN"
REC=$(curl -s -H "$H" -H 'Content-Type: application/json' \
  -d '{"name":"app.example.com","type":"A","ttl":300}' $B/records | jq -r .id)
for ip in 203.0.113.10 203.0.113.20; do
  T=$(curl -s -H "$H" -H 'Content-Type: application/json' \
    -d "{\"ip\":\"$ip\",\"source_kind\":\"k8s_node\",\"health_check\":{\"kind\":\"tcp\",\"port\":80}}" $B/targets | jq -r .id)
  curl -s -X PUT -H "$H" $B/records/$REC/targets/$T
done
```
