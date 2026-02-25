# =============================================================================
# SNS Topic for Textract Completion Notifications
# =============================================================================
resource "aws_sns_topic" "textract_completion" {
  name         = "${var.project_name}-textract-completion"
  display_name = "Textract Analysis Completion Notifications"

  tags = {
    Name = "${var.project_name} Textract Completion Topic"
  }
}

# IAM role for Textract to publish to SNS
resource "aws_iam_role" "textract_service_role" {
  name = "${var.project_name}-textract-service-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRole"
        Effect = "Allow"
        Principal = {
          Service = "textract.amazonaws.com"
        }
      }
    ]
  })

  tags = {
    Name = "${var.project_name} Textract Service Role"
  }
}

# Policy for Textract to publish to SNS
resource "aws_iam_role_policy" "textract_sns_publish" {
  name = "textract-sns-publish-policy"
  role = aws_iam_role.textract_service_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "sns:Publish"
        ]
        Resource = aws_sns_topic.textract_completion.arn
      }
    ]
  })
}
