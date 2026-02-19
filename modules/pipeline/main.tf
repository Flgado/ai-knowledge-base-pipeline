# Pipeline Module - Step Functions workflow with Lambda and EventBridge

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

# =============================================================================
# Lambda Functions
# =============================================================================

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

# -----------------------------------------------------------------------------
# Lambda: Store Token
# -----------------------------------------------------------------------------

# CloudWatch Log Group for Store Token Lambda
resource "aws_cloudwatch_log_group" "store_token_logs" {
  name              = "/aws/lambda/${var.project_name}-store-token"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Store Token Lambda Logs"
  }
}

# Lambda Function: Store Token
resource "aws_lambda_function" "store_token" {
  filename         = "${path.module}/../../lambdas/store-token/lambda.zip"
  function_name    = "${var.project_name}-store-token"
  role            = aws_iam_role.lambda_role.arn
  handler         = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/store-token/lambda.zip")
  runtime         = "provided.al2023"
  timeout         = 30
  memory_size     = 256

  environment {
    variables = {
      DYNAMODB_TABLE = aws_dynamodb_table.task_tokens.name
    }
  }

  depends_on = [
    aws_cloudwatch_log_group.store_token_logs
  ]

  tags = {
    Name = "${var.project_name} Store Token Lambda"
  }
}

# -----------------------------------------------------------------------------
# Lambda: Textract Callback Handler
# -----------------------------------------------------------------------------

# CloudWatch Log Group for Textract Callback Lambda
resource "aws_cloudwatch_log_group" "textract_callback_logs" {
  name              = "/aws/lambda/${var.project_name}-textract-callback"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Textract Callback Lambda Logs"
  }
}

# Lambda Function: Textract Callback
resource "aws_lambda_function" "textract_callback" {
  filename         = "${path.module}/../../lambdas/textract-callback/lambda.zip"
  function_name    = "${var.project_name}-textract-callback"
  role            = aws_iam_role.lambda_role.arn
  handler         = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/textract-callback/lambda.zip")
  runtime         = "provided.al2023"
  timeout         = 30
  memory_size     = 256

  environment {
    variables = {
      DYNAMODB_TABLE = aws_dynamodb_table.task_tokens.name
    }
  }

  depends_on = [
    aws_cloudwatch_log_group.textract_callback_logs
  ]

  tags = {
    Name = "${var.project_name} Textract Callback Lambda"
  }
}

# SNS subscription for Textract callback Lambda
resource "aws_sns_topic_subscription" "textract_callback_subscription" {
  topic_arn = aws_sns_topic.textract_completion.arn
  protocol  = "lambda"
  endpoint  = aws_lambda_function.textract_callback.arn
}

# Permission for SNS to invoke Lambda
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

# CloudWatch Log Group for Textract Results Lambda
resource "aws_cloudwatch_log_group" "textract_results_logs" {
  name              = "/aws/lambda/${var.project_name}-textract-results"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Textract Results Lambda Logs"
  }
}

# Lambda Function: Textract Results
resource "aws_lambda_function" "textract_results" {
  filename         = "${path.module}/../../lambdas/textract-results/lambda.zip"
  function_name    = "${var.project_name}-textract-results"
  role            = aws_iam_role.lambda_role.arn
  handler         = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/textract-results/lambda.zip")
  runtime         = "provided.al2023"
  timeout         = 60
  memory_size     = 512

  environment {
    variables = {
      OUTPUT_BUCKET = var.textract_output_bucket_name
    }
  }

  depends_on = [
    aws_cloudwatch_log_group.textract_results_logs
  ]

  tags = {
    Name = "${var.project_name} Textract Results Lambda"
  }
}

# -----------------------------------------------------------------------------
# Lambda: Prepare Bedrock Batch
# -----------------------------------------------------------------------------

# CloudWatch Log Group for Enrich Documents Lambda
resource "aws_cloudwatch_log_group" "enrich_documents_logs" {
  name              = "/aws/lambda/${var.project_name}-enrich-documents"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Enrich Documents Lambda Logs"
  }
}

# Lambda Function: Enrich Documents (inline Nova Pro calls)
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

  depends_on = [
    aws_cloudwatch_log_group.enrich_documents_logs
  ]

  tags = {
    Name = "${var.project_name} Enrich Documents Lambda"
  }
}

# CloudWatch Log Group for Prepare Bedrock Batch Lambda
resource "aws_cloudwatch_log_group" "prepare_bedrock_batch_logs" {
  name              = "/aws/lambda/${var.project_name}-prepare-bedrock-batch"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Prepare Bedrock Batch Lambda Logs"
  }
}

# Lambda Function: Prepare Bedrock Batch
resource "aws_lambda_function" "prepare_bedrock_batch" {
  filename         = "${path.module}/../../lambdas/prepare-bedrock-batch/lambda.zip"
  function_name    = "${var.project_name}-prepare-bedrock-batch"
  role            = aws_iam_role.lambda_role.arn
  handler         = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/prepare-bedrock-batch/lambda.zip")
  runtime         = "provided.al2023"
  timeout         = 300
  memory_size     = 1024

  environment {
    variables = {
      TEXTRACT_BUCKET = var.textract_output_bucket_name
      BEDROCK_BUCKET  = var.bedrock_batch_bucket_name
    }
  }

  depends_on = [
    aws_cloudwatch_log_group.prepare_bedrock_batch_logs
  ]

  tags = {
    Name = "${var.project_name} Prepare Bedrock Batch Lambda"
  }
}

# =============================================================================
# IAM Policies for Lambda Functions
# =============================================================================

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

# Policy for Lambda to send task success to Step Functions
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
          "arn:aws:s3:::${var.bedrock_batch_bucket_name}",
          "arn:aws:s3:::${var.bedrock_batch_bucket_name}/*",
          "arn:aws:s3:::${var.manifest_bucket_name}",
          "arn:aws:s3:::${var.manifest_bucket_name}/*"
        ]
      }
    ]
  })
}

# =============================================================================
# Step Functions
# =============================================================================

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
        Resource = [
          aws_lambda_function.store_token.arn,
          aws_lambda_function.textract_results.arn,
          aws_lambda_function.prepare_bedrock_batch.arn,
          aws_lambda_function.enrich_documents.arn
        ]
      }
    ]
  })
}

# Policy for Step Functions to call Textract
resource "aws_iam_role_policy" "sfn_textract" {
  name = "sfn-textract-policy"
  role = aws_iam_role.sfn_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "textract:StartDocumentAnalysis",
          "textract:GetDocumentAnalysis"
        ]
        Resource = "*"
      }
    ]
  })
}

# Policy for Step Functions to access DynamoDB
resource "aws_iam_role_policy" "sfn_dynamodb" {
  name = "sfn-dynamodb-policy"
  role = aws_iam_role.sfn_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "dynamodb:PutItem",
          "dynamodb:GetItem"
        ]
        Resource = aws_dynamodb_table.task_tokens.arn
      }
    ]
  })
}

# Policy for Step Functions to read from S3 (for DistributedMap)
resource "aws_iam_role_policy" "sfn_s3_read" {
  name = "sfn-s3-read-policy"
  role = aws_iam_role.sfn_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "s3:GetObject",
          "s3:ListBucket"
        ]
        Resource = [
          "arn:aws:s3:::${var.manifest_bucket_name}",
          "arn:aws:s3:::${var.manifest_bucket_name}/*"
        ]
      }
    ]
  })
}

# Policy for Step Functions to start child executions (for DistributedMap)
resource "aws_iam_role_policy" "sfn_start_execution" {
  name = "sfn-start-execution-policy"
  role = aws_iam_role.sfn_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "states:StartExecution"
        ]
        Resource = aws_sfn_state_machine.simple_state_machine.arn
      },
      {
        Effect = "Allow"
        Action = [
          "states:DescribeExecution",
          "states:StopExecution"
        ]
        Resource = "*"
      }
    ]
  })
}

# Policy for Lambda to call Bedrock InvokeModel (for inline enrichment)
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

# Policy for Step Functions to trigger Bedrock KB ingestion
resource "aws_iam_role_policy" "sfn_bedrock_kb" {
  name = "sfn-bedrock-kb-policy"
  role = aws_iam_role.sfn_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["bedrock:StartIngestionJob"]
        Resource = "arn:aws:bedrock:*:*:knowledge-base/${var.knowledge_base_id}"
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
    Comment = "Textract Batch Processing with DistributedMap"
    StartAt = "DistributedMap"
    States = {
      # DistributedMap reads manifest.json and processes each file in parallel
      DistributedMap = {
        Type            = "Map"
        ItemProcessor = {
          ProcessorConfig = {
            Mode = "DISTRIBUTED"
            ExecutionType = "STANDARD"
          }
          StartAt = "StartTextractJob"
          States = {
            # Start Textract document analysis
            StartTextractJob = {
              Type     = "Task"
              Resource = "arn:aws:states:::aws-sdk:textract:startDocumentAnalysis"
              Parameters = {
                "DocumentLocation" = {
                  "S3Object" = {
                    "Bucket" = var.manifest_bucket_name
                    "Name.$" = "$.filename"
                  }
                }
                "FeatureTypes" = ["LAYOUT"]
                "NotificationChannel" = {
                  "RoleArn"    = aws_iam_role.textract_service_role.arn
                  "SnsTopicArn" = aws_sns_topic.textract_completion.arn
                }
              }
              ResultPath = "$.textractOutput"
              Next       = "StoreTaskTokenAndWait"
              Catch = [{
                ErrorEquals = ["States.ALL"]
                Next        = "HandleError"
              }]
            }

            # Store task token in DynamoDB and wait for callback
            StoreTaskTokenAndWait = {
              Type     = "Task"
              Resource = "arn:aws:states:::aws-sdk:dynamodb:putItem.waitForTaskToken"
              Parameters = {
                "TableName" = aws_dynamodb_table.task_tokens.name
                "Item" = {
                  "JobId" = {
                    "S.$" = "$.textractOutput.JobId"
                  }
                  "TaskToken" = {
                    "S.$" = "$$.Task.Token"
                  }
                  "OriginalFile" = {
                    "S.$" = "$.filename"
                  }
                  "CreatedAt" = {
                    "S.$" = "$$.State.EnteredTime"
                  }
                }
              }
              ResultPath = "$.callbackResult"
              Next       = "FetchTextractResults"
              Catch = [{
                ErrorEquals = ["States.ALL"]
                Next        = "HandleError"
              }]
            }

            # Fetch Textract results after callback
            FetchTextractResults = {
              Type     = "Task"
              Resource = aws_lambda_function.textract_results.arn
              Parameters = {
                "JobId.$"        = "$.callbackResult.JobId"
                "Status.$"       = "$.callbackResult.Status"
                "OriginalFile.$" = "$.callbackResult.OriginalFile"
              }
              ResultPath = "$.textractResults"
              End        = true
              Catch = [{
                ErrorEquals = ["States.ALL"]
                Next        = "HandleError"
              }]
            }

            # Error handling state
            HandleError = {
              Type  = "Fail"
              Error = "TextractProcessingFailed"
              Cause = "Failed to process document with Textract"
            }
          }
        }

        # ItemReader configuration for reading manifest.json from S3
        ItemReader = {
          Resource = "arn:aws:states:::s3:getObject"
          ReaderConfig = {
            InputType = "JSON"
          }
          Parameters = {
            "Bucket" = var.manifest_bucket_name
            "Key"    = "manifest.json"
          }
        }

        MaxConcurrency = 10
        Label          = "ProcessFiles"
        ResultPath     = "$.mapResults"
        Next           = "PrepareBedrockBatch"
      }

      # After all files are processed, prepare Bedrock batch file
      PrepareBedrockBatch = {
        Type     = "Task"
        Resource = "arn:aws:states:::lambda:invoke"
        Parameters = {
          FunctionName = aws_lambda_function.prepare_bedrock_batch.arn
          Payload = {
            "mapResults.$" = "$.mapResults"
          }
        }
        OutputPath = "$.Payload"
        Next       = "EnrichDocuments"
        Catch = [{
          ErrorEquals = ["States.ALL"]
          Next        = "HandleBedrockError"
        }]
      }

      # Call Nova Pro inline to extract metadata and write .metadata.json files
      EnrichDocuments = {
        Type     = "Task"
        Resource = "arn:aws:states:::lambda:invoke"
        Parameters = {
          FunctionName = aws_lambda_function.enrich_documents.arn
          Payload = {
            "mapResults.$" = "$"
          }
        }
        ResultPath = "$.enrichmentResult"
        Next       = "StartKBIngestionJob"
        Catch = [{
          ErrorEquals = ["States.ALL"]
          Next        = "HandleBedrockError"
        }]
      }

      # Trigger Bedrock KB to re-embed all documents
      StartKBIngestionJob = {
        Type     = "Task"
        Resource = "arn:aws:states:::aws-sdk:bedrockagent:startIngestionJob"
        Parameters = {
          KnowledgeBaseId = var.knowledge_base_id
          DataSourceId    = var.data_source_id
        }
        ResultPath = "$.ingestionJob"
        End        = true
        Catch = [{
          ErrorEquals = ["States.ALL"]
          Next        = "HandleBedrockError"
        }]
      }

      # Error handling for Bedrock preparation
      HandleBedrockError = {
        Type  = "Fail"
        Error = "BedrockBatchPreparationFailed"
        Cause = "Failed to prepare Bedrock batch file"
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
        key = ["manifest.json"]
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

  # No input transformer needed - DistributedMap reads manifest.json directly
}
