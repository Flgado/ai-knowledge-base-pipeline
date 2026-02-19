terraform {
  required_version = ">= 1.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

provider "aws" {
  region = var.aws_region
}

# Get current AWS account and region
data "aws_caller_identity" "current" {}
data "aws_region" "current" {}

# Module 1: Knowledge Base - S3 buckets and storage
module "knowledge_base" {
  source = "./modules/knowledge_base"

  account_id   = data.aws_caller_identity.current.account_id
  region       = data.aws_region.current.id
  environment  = var.environment
  project_name = var.project_name
}

# Module 2: Pipeline - Step Functions workflow with Lambda and EventBridge
module "pipeline" {
  source = "./modules/pipeline"

  project_name                 = var.project_name
  environment                  = var.environment
  manifest_bucket_name         = module.knowledge_base.manifest_bucket_name
  manifest_bucket_arn          = module.knowledge_base.manifest_bucket_arn
  textract_output_bucket_name  = module.knowledge_base.textract_output_bucket_name
  textract_output_bucket_arn   = module.knowledge_base.textract_output_bucket_arn
  bedrock_batch_bucket_name    = module.knowledge_base.bedrock_batch_bucket_name
  bedrock_batch_bucket_arn     = module.knowledge_base.bedrock_batch_bucket_arn
  knowledge_base_id            = module.knowledge_base.knowledge_base_id
  data_source_id               = module.knowledge_base.data_source_id

  # Module depends on knowledge_base to ensure buckets are created first
  depends_on = [module.knowledge_base]
}
