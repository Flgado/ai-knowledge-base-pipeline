# =============================================================================
# DynamoDB Table for Task Tokens
# =============================================================================
resource "aws_dynamodb_table" "task_tokens" {
  name           = "${var.project_name}-task-tokens"
  billing_mode   = "PAY_PER_REQUEST"
  hash_key       = "JobId"

  attribute {
    name = "JobId"
    type = "S"
  }

  ttl {
    attribute_name = "TTL"
    enabled        = true
  }

  tags = {
    Name = "${var.project_name} Task Tokens Table"
  }
}
