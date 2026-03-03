output "manifest_bucket_name" {
  description = "Name of the S3 bucket for manifest files"
  value       = module.knowledge_base.manifest_bucket_name
}

# output "bedrock_output_bucket_name" {
#   description = "Name of the S3 bucket for Bedrock outputs (for future use)"
#   value       = module.knowledge_base.bedrock_output_bucket_name
# }

# output "textract_output_bucket_name" {
#   description = "Name of the S3 bucket for Textract outputs (for future use)"
#   value       = module.knowledge_base.textract_output_bucket_name
# }

output "state_machine_arn" {
  description = "ARN of the Step Functions state machine"
  value       = module.pipeline.state_machine_arn
}

output "state_machine_name" {
  description = "Name of the Step Functions state machine"
  value       = module.pipeline.state_machine_name
}

output "test_command" {
  description = "Command to test the workflow by uploading a manifest file"
  value       = "aws s3 cp manifest.json s3://${module.knowledge_base.manifest_bucket_name}/manifest.json"
}

output "knowledge_base_id" {
  description = "ID of the Bedrock Knowledge Base"
  value       = module.knowledge_base.knowledge_base_id
}

output "knowledge_base_arn" {
  description = "ARN of the Bedrock Knowledge Base"
  value       = module.knowledge_base.knowledge_base_arn
}

output "data_source_id" {
  description = "ID of the Bedrock Knowledge Base data source"
  value       = module.knowledge_base.data_source_id
}

output "ask_gym_api_url" {
  description = "FitBot API endpoint — POST /ask with X-Gym-Id header"
  value       = module.pipeline.ask_gym_api_url
}
