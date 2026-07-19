# Runbook 04 — Cloud graduation (EKS) + teardown

Deploy the kilao stack to a **managed** EKS cluster and tear it down cleanly. This runbook is the
**gated** record of the live acceptance criteria (R18.1/R18.4/R18.5/R18.6) — it needs a real AWS
account and **costs money**. The charts deploy **unchanged** (R18.3); only provisioning + cloud add-ons
differ. Why Terraform and not AWS SAM: [ADR 0003](../adr/0003-terraform-not-aws-sam-for-cloud.md) (R18.7).

GKE is the parallel path — see [`terraform/gke/README.md`](../../terraform/gke/README.md) (no Karpenter;
NAP is the analogue). eksctl is the imperative quick-path — see [`terraform/eksctl/cluster.yaml`](../../terraform/eksctl/cluster.yaml) (R18.2).

**Prerequisites:** `bash scripts/bootstrap.sh` (installs terraform/aws/eksctl/tflint), AWS creds
(`aws configure`), and Docker for image builds.

## 1. Provision the cluster (R18.1)

Declarative (Terraform, primary):
```bash
cd terraform/eks
# fill backend.tf (remote state) first for a real run
terraform init
terraform apply                       # small + spot; ~15 min for the control plane
eval "$(terraform output -raw configure_kubectl)"   # aws eks update-kubeconfig ...
kubectl get nodes                     # bootstrap managed nodegroup Ready
```
Imperative alternative (eksctl quick-path, R18.2): `eksctl create cluster -f terraform/eksctl/cluster.yaml`.

## 2. Push images to ECR

```bash
REGISTRY=$(terraform -chdir=terraform/eks output -json ecr_registry | jq -r '."kilao/api-gateway"' | sed 's#/kilao/api-gateway##')
aws ecr get-login-password | docker login --username AWS --password-stdin "$REGISTRY"
TAG=$(git rev-parse --short HEAD)     # immutable tag
make images IMAGE_TAG="$TAG"
for img in api-gateway order-svc payment-svc inventory-svc notification-svc echo order-bridge order-receipt; do
  docker tag "kilao/$img:$TAG" "$REGISTRY/kilao/$img:$TAG"
  docker push "$REGISTRY/kilao/$img:$TAG"
done
```
Then set `REGISTRY_PLACEHOLDER` → `$REGISTRY` and `REPLACE_WITH_IMMUTABLE_TAG` → `$TAG` in `deploy/values-cloud/*.yaml`.

## 3. Deploy the charts UNCHANGED (R18.3)

```bash
cd deploy && helmfile deps
helmfile -f deploy/helmfile.yaml apply           # platform (NATS, observability, traefik, data, ...)
helmfile -f deploy/helmfile-cloud.yaml apply     # app + cost releases with cloud images/pricing
```
`deploy/helmfile.yaml` and `deploy/charts/*` are byte-for-byte identical to the local deploy —
confirm any time with `git diff --exit-code deploy/helmfile.yaml deploy/charts/`.

## 4. Real Karpenter provisions a real node (R18.4)

```bash
helm upgrade --install karpenter oci://public.ecr.aws/karpenter/karpenter --version 1.1.1 \
  -n kube-system -f deploy/cloud/karpenter/helm-values.yaml \
  --set settings.clusterName="$(terraform -chdir=terraform/eks output -raw cluster_name)" \
  --set settings.interruptionQueue="$(terraform -chdir=terraform/eks output -raw karpenter_queue_name)" \
  --set "serviceAccount.annotations.eks\.amazonaws\.com/role-arn=$(terraform -chdir=terraform/eks output -raw karpenter_iam_role_arn)"
# set the node role in ec2nodeclass.yaml, then:
sed -i '' "s/REPLACE_WITH_karpenter_node_iam_role_name/$(terraform -chdir=terraform/eks output -raw karpenter_node_iam_role_name)/" deploy/cloud/karpenter/ec2nodeclass.yaml
kubectl apply -f deploy/cloud/karpenter/ec2nodeclass.yaml -f deploy/cloud/karpenter/nodepool.yaml

# provoke provisioning: scale beyond the bootstrap nodegroup
kubectl -n kilao scale deploy/api-gateway --replicas=20
kubectl get nodeclaims -w        # Karpenter launches a real EC2 node
# consolidate: remove the pressure
kubectl -n kilao scale deploy/api-gateway --replicas=1
kubectl get nodeclaims -w        # Karpenter consolidates/terminates the node
```

## 5. Real cost data (R18.5)

Create the OpenCost cloud-integration Secret from your CUR (S3/Athena), then `helmfile -f
deploy/helmfile-cloud.yaml apply` re-applies OpenCost with `customPricing.enabled: false`. Open the
OpenCost UI / `kubectl cost` — allocations now use real rates.
**Caveat (documented, not solved):** OpenCost can't reconcile savings-plans/committed-use discounts, so
figures still diverge from the enterprise bill.

## 6. Teardown — leave nothing billable (R18.6)

Order matters — delete k8s `LoadBalancer` Services (real ELBs) and Karpenter nodes **before**
`terraform destroy`, or the VPC destroy hangs on orphaned ENIs.
```bash
helmfile -f deploy/helmfile-cloud.yaml destroy
helmfile -f deploy/helmfile.yaml destroy         # removes traefik LB Services
kubectl delete nodepool --all; kubectl delete nodeclaim --all   # drain Karpenter nodes
helm uninstall karpenter -n kube-system
cd terraform/eks && terraform destroy            # or: eksctl delete cluster -f terraform/eksctl/cluster.yaml
```
Verify nothing remains: `aws ec2 describe-instances`, `aws elbv2 describe-load-balancers`, `aws ecr describe-repositories` return no kilao resources.

**Done when:** the stack ran on EKS from unchanged charts, Karpenter provisioned + consolidated a real
node, OpenCost showed real rates, and `terraform destroy` left no billable resources.
