# terraform/gke — GCP GKE cluster skeleton (kilao cloud graduation, task 18)

The parallel-cloud contrast to `terraform/eks/` (R18.1 is "and/or"): provisions a GKE cluster (via
`terraform-google-modules/kubernetes-engine/google`) + an Artifact Registry repo, onto which the same
`deploy/` charts deploy **unchanged** (R18.3).

**Karpenter is NOT used on GKE.** GKE Node Auto-Provisioning (NAP) / cluster autoscaler is the
analogue — so R18.4 (real Karpenter) stays EKS-only by design. Real cost (R18.5) comes from GCP
Billing export wired into the OpenCost cloud overlay.

## Static check (no cloud credentials)

```bash
terraform fmt -check
terraform init -backend=false
terraform validate
tflint
```

## Live run (gated — needs a GCP project; costs money)

Supply a real `project_id` and VPC-native secondary ranges (`ip_range_pods`/`ip_range_services`), then:

```bash
terraform apply -var project_id=<your-project>
$(terraform output -raw configure_kubectl)
```

Teardown (R18.6): delete `LoadBalancer` Services first, then `terraform destroy`. State is gitignored;
use a GCS remote backend (see the eks `backend.tf` pattern). Never commit credentials or the project ID.
