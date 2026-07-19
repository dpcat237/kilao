# GKE cluster SKELETON for the kilao cloud graduation (task 18, R18.1 "and/or").
# The same deploy/ Helm charts deploy UNCHANGED here (R18.3). NOTE: Karpenter is NOT used on GKE —
# GKE's Node Auto-Provisioning (NAP) / cluster autoscaler is the analogue (R18.4 stays EKS-only).
# Real cost (R18.5) comes from GCP Billing export wired into the OpenCost cloud overlay.

module "gke" {
  source  = "terraform-google-modules/kubernetes-engine/google"
  version = "~> 33.0"

  project_id = var.project_id
  name       = var.cluster_name
  region     = var.region

  network           = var.network
  subnetwork        = var.subnetwork
  ip_range_pods     = var.ip_range_pods
  ip_range_services = var.ip_range_services

  # Node Auto-Provisioning — GKE's Karpenter analogue (bounded to cap spend).
  cluster_autoscaling = {
    enabled             = true
    autoscaling_profile = "OPTIMIZE_UTILIZATION"
    max_cpu_cores       = 8
    min_cpu_cores       = 1
    max_memory_gb       = 32
    min_memory_gb       = 1
    gpu_resources       = []
    auto_repair         = true
    auto_upgrade        = true
  }
}

# Artifact Registry — the GKE equivalent of ECR; images pushed here before a cloud deploy.
resource "google_artifact_registry_repository" "images" {
  project       = var.project_id
  location      = var.region
  repository_id = "kilao"
  description   = "kilao service + function images (task 18 cloud graduation)"
  format        = "DOCKER"
}
