# =============================================================================
# Step Functions State Machine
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
        Action = ["lambda:InvokeFunction"]
        Resource = [
          aws_lambda_function.textract_results.arn,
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
        Action = ["states:StartExecution"]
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

resource "aws_cloudwatch_log_group" "sfn_logs" {
  name              = "/aws/vendedlogs/states/${var.project_name}-state-machine"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} State Machine Logs"
  }
}

resource "aws_sfn_state_machine" "simple_state_machine" {
  name     = "${var.project_name}-StateMachine"
  role_arn = aws_iam_role.sfn_role.arn

  definition = jsonencode({
    Comment = "Textract Batch Processing with DistributedMap"
    StartAt = "DistributedMap"
    States = {
      # DistributedMap reads manifest.json and processes each file in parallel
      DistributedMap = {
        Type = "Map"
        ItemProcessor = {
          ProcessorConfig = {
            Mode          = "DISTRIBUTED"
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
                  "RoleArn"     = aws_iam_role.textract_service_role.arn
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

        # ItemReader reads manifest.json from S3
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
        Next           = "EnrichDocuments"
      }

      # Call Nova Pro inline to extract metadata and write .metadata.json files
      EnrichDocuments = {
        Type     = "Task"
        Resource = "arn:aws:states:::lambda:invoke"
        Parameters = {
          FunctionName = aws_lambda_function.enrich_documents.arn
          Payload = {
            "mapResults.$" = "$.mapResults"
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

  depends_on = [aws_cloudwatch_log_group.sfn_logs]

  tags = {
    Name = "${var.project_name} State Machine"
  }
}
