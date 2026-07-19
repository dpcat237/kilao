# terraform/eks — AWS EKS cluster (kilao cloud graduation, task 18)

Provisions a small, spot-friendly EKS cluster that the existing `deploy/` Helm charts deploy onto
**unchanged** (R18.3). Uses `terraform-aws-modules/eks/aws` (+ `vpc/aws`) and the module's Karpenter
sub-module for the day-2 Karpenter prerequisites (IAM/SQS). The Karpenter **controller** and
`EC2NodeClass`/`NodePool` are a day-2 Helm add-on — see `deploy/cloud/karpenter/`.

See the end-to-end (gated) runbook: [`docs/runbooks/04-cloud-graduation.md`](../../docs/runbooks/04-cloud-graduation.md).
Why Terraform and not AWS SAM: [`docs/adr/0003-terraform-not-aws-sam-for-cloud.md`](../../docs/adr/0003-terraform-not-aws-sam-for-cloud.md).

## Static check (no cloud credentials)

```bash
terraform fmt -check
terraform init -backend=false   # downloads providers/modules from the registry (no creds)
terraform validate
tflint
```

## Live run (gated — needs an AWS account; costs money)

```bash
terraform init                 # after filling backend.tf
terraform apply
$(terraform output -raw configure_kubectl)
```

Teardown (R18.6): delete `LoadBalancer` Services / Helm releases first, then `terraform destroy`
(avoids orphaned ELB/EBS/ENI). Full sequence in the runbook.

State + secrets: `*.tfstate` is gitignored; use the remote S3 backend in `backend.tf`. Never commit
credentials or account IDs.
