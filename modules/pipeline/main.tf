# Pipeline Module - Step Functions workflow with Lambda and EventBridge
#
# Resources are organized into focused files:
#   dynamodb.tf    - Task token table
#   sns.tf         - Textract completion notifications
#   lambdas.tf     - Lambda functions, log groups, and IAM policies
#   sfn.tf         - Step Functions state machine and IAM
#   eventbridge.tf - EventBridge rule and target
