variable "region" {
  description = "AWS region for the EKS cluster."
  type        = string
  default     = "eu-west-1"
}

variable "cluster_name" {
  description = "EKS cluster name (also the Karpenter/subnet discovery key)."
  type        = string
  default     = "kilao"
}

variable "cluster_version" {
  description = "EKS control-plane Kubernetes version."
  type        = string
  default     = "1.31"
}

variable "vpc_cidr" {
  description = "CIDR block for the cluster VPC."
  type        = string
  default     = "10.0.0.0/16"
}

variable "node_instance_types" {
  description = "Instance types for the small bootstrap managed node group (Karpenter provisions the rest)."
  type        = list(string)
  default     = ["t3.large"]
}

variable "image_repositories" {
  description = "ECR repositories to create — the kilao service + function images pushed before a cloud deploy."
  type        = list(string)
  default = [
    "kilao/api-gateway",
    "kilao/order-svc",
    "kilao/payment-svc",
    "kilao/inventory-svc",
    "kilao/notification-svc",
    "kilao/echo",
    "kilao/order-bridge",
    "kilao/order-receipt",
  ]
}

variable "tags" {
  description = "Tags applied to all resources."
  type        = map(string)
  default = {
    "app.kubernetes.io/part-of" = "kilao"
    "kilao.dev/managed-by"      = "terraform"
    "kilao.dev/task"            = "18"
  }
}
