variable "project_name" {
  description = "Name of the project (used for resource naming)"
  type        = string
}

variable "environment" {
  description = "Environment name (e.g., dev, staging, prod)"
  type        = string
  default     = "dev"
}

variable "manifest_bucket_name" {
  description = "Name of the S3 bucket containing manifest files"
  type        = string
}

variable "manifest_bucket_arn" {
  description = "ARN of the S3 bucket containing manifest files"
  type        = string
}
