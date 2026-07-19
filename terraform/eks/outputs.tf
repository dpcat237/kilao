output "cluster_name" {
  description = "EKS cluster name."
  value       = module.eks.cluster_name
}

output "cluster_endpoint" {
  description = "EKS API server endpoint."
  value       = module.eks.cluster_endpoint
}

output "configure_kubectl" {
  description = "Command to point kubectl at the cluster (then helmfile deploys unchanged — R18.3)."
  value       = "aws eks update-kubeconfig --region ${var.region} --name ${module.eks.cluster_name}"
}

output "ecr_registry" {
  description = "Base ECR registry URL for pushing the kilao images before a cloud deploy."
  value       = { for k, r in aws_ecr_repository.images : k => r.repository_url }
}

output "karpenter_iam_role_arn" {
  description = "IRSA/pod-identity role ARN for the Karpenter controller (wired into deploy/cloud/karpenter/)."
  value       = module.karpenter.iam_role_arn
}

output "karpenter_node_iam_role_name" {
  description = "Node IAM role name Karpenter assigns to provisioned nodes (referenced by the EC2NodeClass)."
  value       = module.karpenter.node_iam_role_name
}

output "karpenter_queue_name" {
  description = "Interruption SQS queue name for Karpenter."
  value       = module.karpenter.queue_name
}
