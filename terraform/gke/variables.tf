variable "project_id" {
  description = "GCP project ID (required for a live run; no default so it can't silently target the wrong project)."
  type        = string
  default     = "REPLACE_ME" # placeholder — override for a real apply; keeps `validate` credential-free
}

variable "region" {
  description = "GCP region for the GKE cluster."
  type        = string
  default     = "europe-west1"
}

variable "cluster_name" {
  description = "GKE cluster name."
  type        = string
  default     = "kilao"
}

variable "network" {
  description = "VPC network name the cluster attaches to."
  type        = string
  default     = "default"
}

variable "subnetwork" {
  description = "Subnetwork name for the cluster nodes."
  type        = string
  default     = "default"
}

variable "ip_range_pods" {
  description = "Secondary range name for pod IPs (VPC-native). Supply a real range for a live run."
  type        = string
  default     = "pods"
}

variable "ip_range_services" {
  description = "Secondary range name for service IPs (VPC-native). Supply a real range for a live run."
  type        = string
  default     = "services"
}
