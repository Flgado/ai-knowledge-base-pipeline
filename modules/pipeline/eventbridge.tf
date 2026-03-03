# =============================================================================
# EventBridge — triggers Step Functions on manifest.json upload
# =============================================================================

resource "aws_iam_role" "eventbridge_role" {
  name = "${var.project_name}-eventbridge-sfn-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRole"
        Effect = "Allow"
        Principal = {
          Service = "events.amazonaws.com"
        }
      }
    ]
  })

  tags = {
    Name = "${var.project_name} EventBridge Role"
  }
}

resource "aws_iam_role_policy" "eventbridge_sfn_start" {
  name = "eventbridge-sfn-start-policy"
  role = aws_iam_role.eventbridge_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["states:StartExecution"]
        Resource = aws_sfn_state_machine.simple_state_machine.arn
      }
    ]
  })
}

resource "aws_cloudwatch_event_rule" "manifest_upload" {
  name        = "${var.project_name}-manifest-upload-rule"
  description = "Trigger Step Functions when manifest.json is uploaded to S3"

  event_pattern = jsonencode({
    source      = ["aws.s3"]
    detail-type = ["Object Created"]
    detail = {
      bucket = {
        name = [var.manifest_bucket_name]
      }
      object = {
        key = ["manifest.json"]
      }
    }
  })

  tags = {
    Name = "${var.project_name} Manifest Upload Rule"
  }
}

resource "aws_cloudwatch_event_target" "sfn_target" {
  rule     = aws_cloudwatch_event_rule.manifest_upload.name
  arn      = aws_sfn_state_machine.simple_state_machine.arn
  role_arn = aws_iam_role.eventbridge_role.arn
}
