# =============================================================================
# API Gateway (HTTP API) + ask-gym Lambda
# Exposes POST /ask — gym_id via X-Gym-Id header, question via JSON body
# =============================================================================

# CloudWatch Log Group for ask-gym Lambda
resource "aws_cloudwatch_log_group" "ask_gym_logs" {
  name              = "/aws/lambda/${var.project_name}-ask-gym"
  retention_in_days = 7

  tags = {
    Name = "${var.project_name} Ask Gym Lambda Logs"
  }
}

# Lambda Function: Ask Gym
resource "aws_lambda_function" "ask_gym" {
  filename         = "${path.module}/../../lambdas/ask-gym/lambda.zip"
  function_name    = "${var.project_name}-ask-gym"
  role             = aws_iam_role.lambda_role.arn
  handler          = "bootstrap"
  source_code_hash = filebase64sha256("${path.module}/../../lambdas/ask-gym/lambda.zip")
  runtime          = "provided.al2023"
  timeout          = 30
  memory_size      = 256

  environment {
    variables = {
      KNOWLEDGE_BASE_ID = var.knowledge_base_id
      BEDROCK_MODEL_ARN = var.bedrock_query_model_arn
    }
  }

  depends_on = [aws_cloudwatch_log_group.ask_gym_logs]

  tags = {
    Name = "${var.project_name} Ask Gym Lambda"
  }
}

# Policy for Lambda to call Bedrock retrieve-and-generate
resource "aws_iam_role_policy" "lambda_bedrock_rag" {
  name = "lambda-bedrock-rag-policy"
  role = aws_iam_role.lambda_role.id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "bedrock:RetrieveAndGenerate",
          "bedrock:Retrieve"
        ]
        Resource = "arn:aws:bedrock:*:*:knowledge-base/${var.knowledge_base_id}"
      },
      {
        Effect = "Allow"
        Action = [
          "bedrock:InvokeModel",
          "bedrock:GetInferenceProfile",
          "bedrock:ListInferenceProfiles"
        ]
        Resource = "*"
      }
    ]
  })
}

# HTTP API Gateway
resource "aws_apigatewayv2_api" "ask_gym" {
  name          = "${var.project_name}-ask-gym-api"
  protocol_type = "HTTP"
  description   = "FitBot — gym knowledge base query API"

  cors_configuration {
    allow_origins = ["*"]
    allow_methods = ["POST", "OPTIONS"]
    allow_headers = ["Content-Type", "X-Gym-Id", "X-Session-Id"]
    max_age       = 300
  }

  tags = {
    Name = "${var.project_name} Ask Gym API"
  }
}

# Lambda integration
resource "aws_apigatewayv2_integration" "ask_gym" {
  api_id             = aws_apigatewayv2_api.ask_gym.id
  integration_type   = "AWS_PROXY"
  integration_uri    = aws_lambda_function.ask_gym.invoke_arn
  payload_format_version = "2.0"
}

# Route: POST /ask
resource "aws_apigatewayv2_route" "ask" {
  api_id    = aws_apigatewayv2_api.ask_gym.id
  route_key = "POST /ask"
  target    = "integrations/${aws_apigatewayv2_integration.ask_gym.id}"
}

# Auto-deploy stage
resource "aws_apigatewayv2_stage" "default" {
  api_id      = aws_apigatewayv2_api.ask_gym.id
  name        = "$default"
  auto_deploy = true
}

# Permission for API Gateway to invoke Lambda
resource "aws_lambda_permission" "allow_apigw_invoke_ask_gym" {
  statement_id  = "AllowExecutionFromAPIGateway"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.ask_gym.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.ask_gym.execution_arn}/*/*"
}

# Output: API endpoint URL
output "ask_gym_api_url" {
  description = "FitBot API endpoint — POST /ask with X-Gym-Id header"
  value       = "${aws_apigatewayv2_stage.default.invoke_url}/ask"
}
