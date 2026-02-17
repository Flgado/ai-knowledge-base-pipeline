output "state_machine_arn" {
  description = "ARN of the Step Functions state machine"
  value       = aws_sfn_state_machine.simple_state_machine.arn
}

output "state_machine_name" {
  description = "Name of the Step Functions state machine"
  value       = aws_sfn_state_machine.simple_state_machine.name
}

output "eventbridge_rule_name" {
  description = "Name of the EventBridge rule"
  value       = aws_cloudwatch_event_rule.manifest_upload.name
}

output "dynamodb_table_name" {
  description = "Name of the DynamoDB table for task tokens"
  value       = aws_dynamodb_table.task_tokens.name
}

output "dynamodb_table_arn" {
  description = "ARN of the DynamoDB table for task tokens"
  value       = aws_dynamodb_table.task_tokens.arn
}

output "sns_topic_arn" {
  description = "ARN of the SNS topic for Textract completion notifications"
  value       = aws_sns_topic.textract_completion.arn
}

output "textract_callback_lambda_name" {
  description = "Name of the Textract callback Lambda function"
  value       = aws_lambda_function.textract_callback.function_name
}

output "textract_results_lambda_name" {
  description = "Name of the Textract results Lambda function"
  value       = aws_lambda_function.textract_results.function_name
}
