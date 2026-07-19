# ADR 0003: Terraform (not AWS SAM) for cloud graduation

## Status

Accepted (2026-07-19). Scoped for task 18 (cloud graduation); `terraform/{eks,gke}/` reserved.

## Context

The stack graduates from local `kind` to managed Kubernetes (EKS/GKE). The Helm charts and
manifests in `deploy/` port unchanged; only **cluster provisioning** and cloud-specific add-ons
(real Karpenter, real cost data) differ. The IaC-tool choice contrasts declarative IaC with an
imperative CLI, and rules out a Lambda-only tool. (Source: `tasks/2/research.md §F`.)

## Decision

Use **Terraform + community modules** as the primary path (`terraform-aws-modules/eks/aws`,
`terraform-google-modules/kubernetes-engine/google`), with **eksctl** as a fast imperative
alternative for throwaway EKS clusters. **AWS SAM is explicitly rejected for the cluster** — SAM is
Lambda/API-Gateway-only and cannot provision EKS (it stays relevant only for a Lambda-style
serverless-function side, which this stack does not use).

## Consequences

- Cluster provisioning is separated from workload deployment; the same `deploy/` charts run on
  local and cloud.
- Terraform covers multi-cloud provisioning and state/drift management; eksctl teaches the
  imperative contrast.
- Real VM actuation, spot pricing, and real cost data become available only after this cloud
  graduation — local remains simulation (see ADR 0004).
