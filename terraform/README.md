# terraform/ — cloud graduation (task 18)

Optional, **opt-in** cloud deployment of the kilao stack to managed Kubernetes. The local `kind` flow
(`make up`/`platform`/`deploy`) is unchanged and never depends on anything here — clear local/cloud
separation. The existing `deploy/` Helm charts deploy onto the managed cluster **unchanged** (R18.3);
only cluster provisioning + cloud-only add-ons (real Karpenter, real cost) live here.

## Layout

| Path | What | Criteria |
|------|------|----------|
| [`eks/`](eks/) | AWS EKS via `terraform-aws-modules/eks/aws` + Karpenter sub-module + ECR (**primary**) | R18.1, R18.4 |
| [`gke/`](gke/) | GCP GKE skeleton via `terraform-google-modules/kubernetes-engine/google` + Artifact Registry | R18.1 |
| [`eksctl/cluster.yaml`](eksctl/cluster.yaml) | eksctl imperative quick-path (throwaway EKS) | R18.2 |
| `../deploy/values-cloud/` + `../deploy/helmfile-cloud.yaml` | cloud image/cost overlay (charts unchanged) | R18.3, R18.5 |
| `../deploy/cloud/karpenter/` | real Karpenter controller values + EC2NodeClass + NodePool | R18.4 |
| [`../docs/runbooks/04-cloud-graduation.md`](../docs/runbooks/04-cloud-graduation.md) | the gated live sequence + teardown | R18.1–R18.6 |

## Why Terraform, not AWS SAM (R18.7)

**AWS SAM cannot provision a Kubernetes cluster.** SAM is a Lambda / API-Gateway serverless-application
framework; it has no notion of an EKS control plane, node groups, or a VPC. Cluster provisioning is
Terraform's job (declarative IaC, multi-cloud, state/drift management), with `eksctl` as the imperative
contrast. SAM would only ever be relevant to a Lambda-style function side, which this stack does not use.
This decision is recorded — with its consequences — in
[`../docs/adr/0003-terraform-not-aws-sam-for-cloud.md`](../docs/adr/0003-terraform-not-aws-sam-for-cloud.md);
don't relitigate it here.

## State, secrets & spend

- **State:** never commit `*.tfstate` (it holds secrets) — gitignored per module. Use the documented
  remote backend (`eks/backend.tf` S3+DynamoDB; GCS for GKE). Fill the bucket/table yourself.
- **Secrets/credentials:** never commit account IDs, project IDs, or keys — variables + placeholders only.
- **Spend:** node defaults are small + spot. **Teardown is mandatory** — `terraform destroy` /
  `eksctl delete`, ordered to leave nothing billable (R18.6). See runbook 04.

## Static check (credential-free — needs provider-registry network, not cloud creds)

```bash
for d in terraform/eks terraform/gke; do
  terraform -chdir=$d fmt -check && terraform -chdir=$d init -backend=false && \
  terraform -chdir=$d validate && tflint --chdir=$d
done
```
This is what `.github/workflows/terraform-validate.yml` runs in CI. The live apply/Karpenter/cost/
teardown criteria (R18.1/R18.4/R18.5/R18.6) require a real account and are exercised via runbook 04.
