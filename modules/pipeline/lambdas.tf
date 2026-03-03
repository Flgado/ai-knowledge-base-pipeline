# =============================================================================
# Lambda Functions
# =============================================================================

# IAM role for all Lambda functions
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

# Policy for Lambda to access DynamoDB
resource "aws_iam_role_policy" "lambda_dynamodb" {
  name = "lambda-dynamodb-policy"
  role = aws_iam_role.lambda_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "dynamodb:GetItem",
          "dynamodb:PutItem",
          "dynamodb:DeleteItem"
        ]
        Resource = aws_dynamodb_table.task_tokens.arn
      }
    ]
  })
}

# Policy for Lambda to send task success/failure to Step Functions
resource "aws_iam_role_policy" "lambda_sfn_task_success" {
  name = "lambda-sfn-task-success-policy"
  role = aws_iam_role.lambda_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "states:SendTaskSuccess",
          "states:SendTaskFailure"
        ]
        Resource = "*"
      }
    ]
  })
}

# Policy for Lambda to call Textract
resource "aws_iam_role_policy" "lambda_textract" {
  name = "lambda-textract-policy"
  role = aws_iam_role.lambda_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "textract:GetDocumentAnalysis",
          "textract:StartDocumentAnalysis"
        ]
        Resource = "*"
      }
    ]
  })
}

# Policy for Lambda to access S3 buckets
resource "aws_iam_role_policy" "lambda_s3_access" {
  name = "lambda-s3-access-policy"
  role = aws_iam_role.lambda_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "s3:GetObject",
          "s3:PutObject",
          "s3:ListBucket"
        ]
        Resource = [
          "arn:aws:s3:::${var.textract_output_bucket_name}",
          "arn:aws:s3:::${var.textract_output_bucket_name}/*",
          "arn:aws:s3:::${var.manifest_bucket_name}",
          "arn:aws:s3:::${var.manifest_bucket_name}/*"
        ]
      }
    ]
  })
}

# Policy for Lambda to call Bedrock InvokeModel (inline Nova Pro enrichment)
resource "aws_iam_role_policy" "lambda_bedrock_invoke" {
  name = "lambda-bedrock-invoke-policy"
  role = aws_iam_role.lambda_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["bedrock:InvokeModel"]
        Resource = "*"
      }
    ]
  })
}

# -----------------------------------------------------------------------------
# Lambda: Textract Callback Handler
# -----------------------------------------------------------------------------

resource "aws_cloudwatch_log_group" "textract_callback_logs" {
  name              = "/aws/lambda/${var.project_name}-textract-callback"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Textract Callback Lambda Logs"
  }
}

resource "aws_lambda_function" "textract_callback" {
  filename         = "${path.module}/../../lambdas/textract-callback/lambda.zip"
  function_name    = "${var.project_name}-textract-callback"
  role             = aws_iam_role.lambda_role.arn
  handler          = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/textract-callback/lambda.zip")
  runtime          = "provided.al2023"
  timeout          = 30
  memory_size      = 256

  environment {
    variables = {
      DYNAMODB_TABLE = aws_dynamodb_table.task_tokens.name
    }
  }

  depends_on = [aws_cloudwatch_log_group.textract_callback_logs]

  tags = {
    Name = "${var.project_name} Textract Callback Lambda"
  }
}

# SNS subscription — Textract notifies this Lambda when a job completes
resource "aws_sns_topic_subscription" "textract_callback_subscription" {
  topic_arn = aws_sns_topic.textract_completion.arn
  protocol  = "lambda"
  endpoint  = aws_lambda_function.textract_callback.arn
}

resource "aws_lambda_permission" "allow_sns_invoke_textract_callback" {
  statement_id  = "AllowExecutionFromSNS"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.textract_callback.function_name
  principal     = "sns.amazonaws.com"
  source_arn    = aws_sns_topic.textract_completion.arn
}

# -----------------------------------------------------------------------------
# Lambda: Textract Results Reader
# -----------------------------------------------------------------------------

resource "aws_cloudwatch_log_group" "textract_results_logs" {
  name              = "/aws/lambda/${var.project_name}-textract-results"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Textract Results Lambda Logs"
  }
}

resource "aws_lambda_function" "textract_results" {
  filename         = "${path.module}/../../lambdas/textract-results/lambda.zip"
  function_name    = "${var.project_name}-textract-results"
  role             = aws_iam_role.lambda_role.arn
  handler          = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/textract-results/lambda.zip")
  runtime          = "provided.al2023"
  timeout          = 60
  memory_size      = 512

  environment {
    variables = {
      OUTPUT_BUCKET = var.textract_output_bucket_name
    }
  }

  depends_on = [aws_cloudwatch_log_group.textract_results_logs]

  tags = {
    Name = "${var.project_name} Textract Results Lambda"
  }
}

# -----------------------------------------------------------------------------
# Lambda: Enrich Documents (inline Nova Pro calls via Bedrock Converse API)
# -----------------------------------------------------------------------------

resource "aws_cloudwatch_log_group" "enrich_documents_logs" {
  name              = "/aws/lambda/${var.project_name}-enrich-documents"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Enrich Documents Lambda Logs"
  }
}

resource "aws_lambda_function" "enrich_documents" {
  filename         = "${path.module}/../../lambdas/enrich-documents/lambda.zip"
  function_name    = "${var.project_name}-enrich-documents"
  role             = aws_iam_role.lambda_role.arn
  handler          = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/enrich-documents/lambda.zip")
  runtime          = "provided.al2023"
  timeout          = 300
  memory_size      = 512

  environment {
    variables = {
      TEXTRACT_BUCKET  = var.textract_output_bucket_name
      MANIFEST_BUCKET  = var.manifest_bucket_name
      BEDROCK_MODEL_ID = var.bedrock_model_id
    }
  }

  depends_on = [aws_cloudwatch_log_group.enrich_documents_logs]

  tags = {
    Name = "${var.project_name} Enrich Documents Lambda"
  }
}
