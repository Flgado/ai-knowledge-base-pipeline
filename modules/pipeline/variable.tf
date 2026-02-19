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

variable "textract_output_bucket_name" {
  description = "Name of the S3 bucket for Textract output files"
  type        = string
}

variable "textract_output_bucket_arn" {
  description = "ARN of the S3 bucket for Textract output files"
  type        = string
}

variable "bedrock_batch_bucket_name" {
  description = "Name of the S3 bucket for Bedrock batch files"
  type        = string
}

variable "bedrock_batch_bucket_arn" {
  description = "ARN of the S3 bucket for Bedrock batch files"
  type        = string
}

variable "bedrock_model_id" {
  description = "Bedrock model ID to use for batch inference"
  type        = string
  default     = "eu.amazon.nova-pro-v1:0"
}

variable "knowledge_base_id" {
  description = "ID of the Bedrock Knowledge Base to sync after processing"
  type        = string
}

variable "data_source_id" {
  description = "ID of the Bedrock Knowledge Base data source"
  type        = string
}


