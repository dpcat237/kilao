# Version pins (task 18) — no floating versions (conventions §Cross-stack). Resolved
# against the Terraform/AWS registries at implementation time.
terraform {
  required_version = ">= 1.5"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.70"
    }
  }
}
