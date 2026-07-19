# EKS cluster for the kilao cloud graduation (task 18, R18.1/R18.4).
# The Helm charts in deploy/ deploy UNCHANGED onto this cluster (R18.3); only provisioning +
# cloud add-ons (real Karpenter, real cost) live here. Karpenter's *controller* is a day-2 Helm
# add-on (deploy/cloud/karpenter/) — Terraform provisions only its IAM/SQS prerequisites.

data "aws_availability_zones" "available" {
  state = "available"
}

locals {
  azs             = slice(data.aws_availability_zones.available.names, 0, 3)
  private_subnets = [for k in range(3) : cidrsubnet(var.vpc_cidr, 4, k)]
  public_subnets  = [for k in range(3) : cidrsubnet(var.vpc_cidr, 8, k + 48)]
}

module "vpc" {
  source  = "terraform-aws-modules/vpc/aws"
  version = "~> 5.13"

  name = "${var.cluster_name}-vpc"
  cidr = var.vpc_cidr

  azs             = local.azs
  private_subnets = local.private_subnets
  public_subnets  = local.public_subnets

  enable_nat_gateway = true
  single_nat_gateway = true # cost: one NAT for the learning cluster

  # Karpenter discovers subnets by this tag; ELB tags let Services provision LBs.
  private_subnet_tags = {
    "karpenter.sh/discovery"          = var.cluster_name
    "kubernetes.io/role/internal-elb" = "1"
  }
  public_subnet_tags = {
    "kubernetes.io/role/elb" = "1"
  }
}

module "eks" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 20.24"

  cluster_name    = var.cluster_name
  cluster_version = var.cluster_version

  cluster_endpoint_public_access           = true
  enable_cluster_creator_admin_permissions = true

  vpc_id                   = module.vpc.vpc_id
  subnet_ids               = module.vpc.private_subnets
  control_plane_subnet_ids = module.vpc.private_subnets

  # Small, spot-friendly bootstrap group; Karpenter provisions the rest on demand (cost cap).
  eks_managed_node_groups = {
    bootstrap = {
      instance_types = var.node_instance_types
      capacity_type  = "SPOT"
      min_size       = 1
      max_size       = 3
      desired_size   = 2
    }
  }

  # Karpenter discovers the node security group by this tag.
  node_security_group_tags = {
    "karpenter.sh/discovery" = var.cluster_name
  }
}

# Karpenter day-2 prerequisites (IRSA/pod-identity role, node IAM role + instance profile,
# interruption SQS). The controller itself is a Helm add-on — see deploy/cloud/karpenter/.
module "karpenter" {
  source  = "terraform-aws-modules/eks/aws//modules/karpenter"
  version = "~> 20.24"

  cluster_name          = module.eks.cluster_name
  enable_v1_permissions = true
  namespace             = "kube-system"

  # Reuse the cluster's node IAM role naming for the discovered instance profile.
  node_iam_role_use_name_prefix = false
}

# One ECR repository per kilao image (services + functions). Images are pushed here before a
# cloud deploy; the deploy/values-cloud/ overlay points the charts at these repos (R18.3).
resource "aws_ecr_repository" "images" {
  for_each = toset(var.image_repositories)

  name                 = each.value
  image_tag_mutability = "IMMUTABLE" # immutable tags => IfNotPresent is safe for the functions chart
  force_delete         = true        # teardown (R18.6): let `terraform destroy` remove non-empty repos

  image_scanning_configuration {
    scan_on_push = true
  }
}
