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

# Bucket for Textract outputs
resource "aws_s3_bucket" "textract_output_bucket" {
  bucket = "textract-output-${var.account_id}-${var.region}"

  tags = {
    Name        = "Textract Output Bucket"
    Environment = var.environment
  }
}

# Bucket for Bedrock batch files and outputs
resource "aws_s3_bucket" "bedrock_batch_bucket" {
  bucket = "bedrock-batch-${var.account_id}-${var.region}"

  tags = {
    Name        = "Bedrock Batch Bucket"
    Environment = var.environment
  }
}
