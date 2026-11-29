# 배포 (Kubernetes)

## 이미지

GitHub Container Registry(`ghcr.io/gihwanjang/kube-dynamic-dns`)에 올립니다. `write:packages` 권한이 필요합니다.

```bash
gh auth token | docker login ghcr.io -u gihwanJang --password-stdin
docker buildx build --platform linux/amd64,linux/arm64 \
  -t ghcr.io/gihwanjang/kube-dynamic-dns:latest --push .
```

패키지가 비공개면 클러스터가 이미지를 받을 수 없으니, GitHub의 패키지 설정에서 공개로 바꾸거나 imagePullSecret을 추가하세요.

## 비밀 값

저장소에 넣지 않고 클러스터에 직접 만듭니다.

```bash
kubectl apply -f deploy/k8s/namespace.yaml
kubectl -n kube-dynamic-dns create secret generic kube-dynamic-dns \
  --from-literal=CLOUDFLARE_API_TOKEN='<Zone DNS Edit 권한 토큰>' \
  --from-literal=CLOUDFLARE_ZONE_ID='<Zone ID>' \
  --from-literal=ADMIN_PASSWORD='<첫 admin 비밀번호>'
```

- `--from-file`로 비밀번호 파일을 넣을 때는 파일 끝에 줄바꿈이 없어야 합니다 (`printf %s ... > file`). 줄바꿈도 비밀번호에 포함됩니다.
- 다른 DNS 벤더를 쓰려면 `deployment.yaml`의 env에 `DNS_PROVIDER`(`route53`, `google`, `azure`)를 넣고, Secret에는 벤더별 값을 넣습니다 ([설정 문서](../docs/configuration.md) 참고).
  - Route 53: `ROUTE53_HOSTED_ZONE_ID` + `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY` (EKS IRSA를 쓰면 키 대신 서비스 어카운트에 역할을 연결)
  - Google Cloud DNS: `GOOGLE_DNS_MANAGED_ZONE`, `GOOGLE_CLOUD_PROJECT` (GKE Workload Identity 또는 서비스 계정 키 파일 마운트 + `GOOGLE_APPLICATION_CREDENTIALS`)
  - Azure DNS: `AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET`(또는 AKS Workload Identity), `AZURE_SUBSCRIPTION_ID`, `AZURE_RESOURCE_GROUP`, `AZURE_DNS_ZONE`
- Cloudflare 토큰에 클라이언트 IP 필터를 걸었다면, 파드가 도는 노드의 출구 IP를 허용해야 합니다. 아니면 동기화가 `10000 Authentication error`(401)로 실패합니다.

## 배포

```bash
kubectl apply -k deploy/k8s
kubectl -n kube-dynamic-dns rollout status deploy/kube-dynamic-dns
```

- SQLite 데이터는 `instance-20260421-0111` 노드의 `/var/lib/kube-dynamic-dns`에 남습니다 (클러스터에 StorageClass가 없어 hostPath 사용).
- 웹 UI/API는 클러스터 밖에 노출하지 않습니다. 접속은 포트 포워딩으로 합니다.

```bash
kubectl -n kube-dynamic-dns port-forward svc/kube-dynamic-dns 58080:80
# http://localhost:58080 (admin / ADMIN_PASSWORD)
```

## 레코드 등록 예시 (atrium.sarl)

```bash
B=http://localhost:58080/api/v1; H="Authorization: Bearer $TOKEN"
REC=$(curl -s -H "$H" -H 'Content-Type: application/json' \
  -d '{"name":"atrium.sarl","type":"A","ttl":300}' $B/records | jq -r .id)
for ip in 64.110.72.254 130.162.155.235; do
  T=$(curl -s -H "$H" -H 'Content-Type: application/json' \
    -d "{\"ip\":\"$ip\",\"source_kind\":\"k8s_node\",\"health_check\":{\"kind\":\"tcp\",\"port\":80}}" $B/targets | jq -r .id)
  curl -s -X PUT -H "$H" $B/records/$REC/targets/$T
done
```
