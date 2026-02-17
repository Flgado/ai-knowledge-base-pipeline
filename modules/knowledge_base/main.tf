# Knowledge Base Module - S3 buckets and storage resources

resource "aws_s3_bucket" "manifest_bucket" {
  bucket = "manifest-bucket-${var.account_id}-${var.region}"

  tags = {
    Name        = "Manifest Bucket"
    Environment = var.environment
  }
}

# Enable EventBridge notifications on S3 bucket
resource "aws_s3_bucket_notification" "manifest_bucket_notifications" {
  bucket      = aws_s3_bucket.manifest_bucket.id
  eventbridge = true
}

# # Bucket for Bedrock batch outputs (for future expansion)
# resource "aws_s3_bucket" "bedrock_output_bucket" {
#   bucket = "bedrock-output-${var.account_id}-${var.region}"

#   tags = {
#     Name        = "Bedrock Output Bucket"
#     Environment = var.environment
#   }
# }

# # Bucket for Textract outputs (for future expansion)
# resource "aws_s3_bucket" "textract_output_bucket" {
#   bucket = "textract-output-${var.account_id}-${var.region}"

#   tags = {
#     Name        = "Textract Output Bucket"
#     Environment = var.environment
#   }
# }
