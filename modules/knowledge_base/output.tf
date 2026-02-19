output "manifest_bucket_name" {
  description = "Name of the manifest S3 bucket"
  value       = aws_s3_bucket.manifest_bucket.id
}

output "manifest_bucket_arn" {
  description = "ARN of the manifest S3 bucket"
  value       = aws_s3_bucket.manifest_bucket.arn
}

output "textract_output_bucket_name" {
  description = "Name of the Textract output S3 bucket"
  value       = aws_s3_bucket.textract_output_bucket.id
}

output "textract_output_bucket_arn" {
  description = "ARN of the Textract output S3 bucket"
  value       = aws_s3_bucket.textract_output_bucket.arn
}

output "bedrock_batch_bucket_name" {
  description = "Name of the Bedrock batch S3 bucket"
  value       = aws_s3_bucket.bedrock_batch_bucket.id
}

output "bedrock_batch_bucket_arn" {
  description = "ARN of the Bedrock batch S3 bucket"
  value       = aws_s3_bucket.bedrock_batch_bucket.arn
}

output "knowledge_base_id" {
  description = "ID of the Bedrock Knowledge Base"
  value       = aws_bedrockagent_knowledge_base.main.id
}

output "knowledge_base_arn" {
  description = "ARN of the Bedrock Knowledge Base"
  value       = aws_bedrockagent_knowledge_base.main.arn
}

output "data_source_id" {
  description = "ID of the Bedrock Knowledge Base data source"
  value       = aws_bedrockagent_data_source.manifest.data_source_id
}

output "vector_bucket_arn" {
  description = "ARN of the S3 Vectors vector bucket"
  value       = aws_s3vectors_vector_bucket.kb_vectors.vector_bucket_arn
}
