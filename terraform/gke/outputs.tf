output "cluster_name" {
  description = "GKE cluster name."
  value       = module.gke.name
}

output "cluster_endpoint" {
  description = "GKE API server endpoint."
  value       = module.gke.endpoint
  sensitive   = true
}

output "configure_kubectl" {
  description = "Command to point kubectl at the cluster (then helmfile deploys unchanged — R18.3)."
  value       = "gcloud container clusters get-credentials ${var.cluster_name} --region ${var.region} --project ${var.project_id}"
}

output "artifact_registry" {
  description = "Artifact Registry repo for pushing the kilao images before a cloud deploy."
  value       = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
}
