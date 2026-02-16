# Pipeline Module - Step Functions workflow with Lambda and EventBridge

# IAM role for Lambda
resource "aws_iam_role" "lambda_role" {
  name = "${var.project_name}-lambda-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRole"
        Effect = "Allow"
        Principal = {
          Service = "lambda.amazonaws.com"
        }
      }
    ]
  })

  tags = {
    Name = "${var.project_name} Lambda Role"
  }
}

# Lambda basic execution policy (gives CloudWatch Logs permissions)
resource "aws_iam_role_policy_attachment" "lambda_basic_execution" {
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
  role       = aws_iam_role.lambda_role.name
}

# CloudWatch Log Group for Lambda
resource "aws_cloudwatch_log_group" "lambda_logs" {
  name              = "/aws/lambda/${var.project_name}-hello-world"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Lambda Logs"
  }
}

# Lambda Function
resource "aws_lambda_function" "hello_world" {
  filename         = "${path.module}/../../lambdas/hello-world/lambda.zip"
  function_name    = "${var.project_name}-hello-world"
  role            = aws_iam_role.lambda_role.arn
  handler         = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/hello-world/lambda.zip")
  runtime         = "provided.al2023"
  timeout         = 30
  memory_size     = 256

  environment {
    variables = {
      ENVIRONMENT = var.environment
    }
  }

  depends_on = [
    aws_cloudwatch_log_group.lambda_logs
  ]

  tags = {
    Name = "${var.project_name} Hello World Lambda"
  }
}


# IAM role for Step Functions
resource "aws_iam_role" "sfn_role" {
  name = "${var.project_name}-sfn-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRole"
        Effect = "Allow"
        Principal = {
          Service = "states.amazonaws.com"
        }
      }
    ]
  })

  tags = {
    Name = "${var.project_name} Step Functions Role"
  }
}

# Policy for Step Functions to invoke Lambda
resource "aws_iam_role_policy" "sfn_lambda_invoke" {
  name = "sfn-lambda-invoke-policy"
  role = aws_iam_role.sfn_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "lambda:InvokeFunction"
        ]
        Resource = aws_lambda_function.hello_world.arn
      }
    ]
  })
}

# Policy for Step Functions to write logs
resource "aws_iam_role_policy" "sfn_logs" {
  name = "sfn-logs-policy"
  role = aws_iam_role.sfn_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "logs:CreateLogDelivery",
          "logs:GetLogDelivery",
          "logs:UpdateLogDelivery",
          "logs:DeleteLogDelivery",
          "logs:ListLogDeliveries",
          "logs:PutLogEvents",
          "logs:PutResourcePolicy",
          "logs:DescribeResourcePolicies",
          "logs:DescribeLogGroups"
        ]
        Resource = "*"
      }
    ]
  })
}

# CloudWatch Log Group for Step Functions
resource "aws_cloudwatch_log_group" "sfn_logs" {
  name              = "/aws/vendedlogs/states/${var.project_name}-state-machine"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} State Machine Logs"
  }
}

# Step Functions State Machine
resource "aws_sfn_state_machine" "simple_state_machine" {
  name     = "${var.project_name}-StateMachine"
  role_arn = aws_iam_role.sfn_role.arn

  definition = jsonencode({
    Comment = "Simple Hello World State Machine"
    StartAt = "HelloWorld"
    States = {
      HelloWorld = {
        Type     = "Task"
        Resource = "arn:aws:states:::lambda:invoke"
        Parameters = {
          FunctionName = aws_lambda_function.hello_world.arn
          Payload = {
            "bucket.$"       = "$.bucket"
            "manifestFile.$" = "$.manifestFile"
          }
        }
        OutputPath = "$.Payload"
        End        = true
      }
    }
  })

  logging_configuration {
    log_destination        = "${aws_cloudwatch_log_group.sfn_logs.arn}:*"
    include_execution_data = true
    level                  = "ALL"
  }

  depends_on = [
    aws_cloudwatch_log_group.sfn_logs
  ]

  tags = {
    Name = "${var.project_name} State Machine"
  }
}

# IAM role for EventBridge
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

# Policy for EventBridge to start Step Functions
resource "aws_iam_role_policy" "eventbridge_sfn_start" {
  name = "eventbridge-sfn-start-policy"
  role = aws_iam_role.eventbridge_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "states:StartExecution"
        ]
        Resource = aws_sfn_state_machine.simple_state_machine.arn
      }
    ]
  })
}

# EventBridge rule to trigger Step Functions on manifest upload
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
        key = [
          {
            suffix = ".json"
          }
        ]
      }
    }
  })

  tags = {
    Name = "${var.project_name} Manifest Upload Rule"
  }
}

# EventBridge target - Step Functions
resource "aws_cloudwatch_event_target" "sfn_target" {
  rule     = aws_cloudwatch_event_rule.manifest_upload.name
  arn      = aws_sfn_state_machine.simple_state_machine.arn
  role_arn = aws_iam_role.eventbridge_role.arn

  input_transformer {
    input_paths = {
      bucket       = "$.detail.bucket.name"
      manifestFile = "$.detail.object.key"
    }
    input_template = <<-EOT
      {
        "bucket": <bucket>,
        "manifestFile": <manifestFile>
      }
    EOT
  }
}
