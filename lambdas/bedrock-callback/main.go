package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	"github.com/aws/aws-sdk-go/aws"
)

var (
	dynamodbClient *dynamodb.Client
	sfnClient      *sfn.Client
	dynamoDBTable  string
)

type BedrockJobOutput struct {
	JobName string `json:"jobName"`
	Status  string `json:"status"`
	JobArn  string `json:"jobArn"`
}

func init() {
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatalf("Unable to load AWS SDK config: %v", err)
	}

	dynamodbClient = dynamodb.NewFromConfig(cfg)
	sfnClient = sfn.NewFromConfig(cfg)
	dynamoDBTable = os.Getenv("DYNAMODB_TABLE")

	if dynamoDBTable == "" {
		log.Fatal("DYNAMODB_TABLE environment variable is required")
	}
}

func handler(ctx context.Context, event events.CloudWatchEvent) error {
	log.Printf("Received Bedrock completion event: %s", string(event.Detail))

	// Parse the EventBridge detail
	var detail map[string]interface{}
	if err := json.Unmarshal(event.Detail, &detail); err != nil {
		return fmt.Errorf("failed to parse event detail: %w", err)
	}

	// Extract job name from the event
	jobName, ok := detail["jobName"].(string)
	if !ok {
		return fmt.Errorf("no jobName found in event detail")
	}

	status, _ := detail["status"].(string)
	log.Printf("Processing Bedrock batch job completion: %s (status: %s)", jobName, status)

	// Retrieve task token from DynamoDB
	result, err := dynamodbClient.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(dynamoDBTable),
		Key: map[string]types.AttributeValue{
			"JobId": &types.AttributeValueMemberS{Value: jobName},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to get item from DynamoDB: %w", err)
	}

	if result.Item == nil {
		return fmt.Errorf("no task token found for Bedrock job: %s", jobName)
	}

	taskTokenAttr, ok := result.Item["TaskToken"]
	if !ok {
		return fmt.Errorf("TaskToken not found in DynamoDB item for job: %s", jobName)
	}

	taskToken := taskTokenAttr.(*types.AttributeValueMemberS).Value
	log.Printf("Found task token for Bedrock job: %s", jobName)

	// Get job ARN if available
	jobArn, _ := detail["jobArn"].(string)

	// Prepare output for Step Functions
	output := BedrockJobOutput{
		JobName: jobName,
		Status:  status,
		JobArn:  jobArn,
	}

	outputJSON, err := json.Marshal(output)
	if err != nil {
		return fmt.Errorf("failed to marshal output: %w", err)
	}

	// Send task success to resume Step Functions execution
	_, err = sfnClient.SendTaskSuccess(ctx, &sfn.SendTaskSuccessInput{
		TaskToken: aws.String(taskToken),
		Output:    aws.String(string(outputJSON)),
	})
	if err != nil {
		return fmt.Errorf("failed to send task success: %w", err)
	}

	log.Printf("Successfully resumed Step Functions for Bedrock job: %s", jobName)

	// Delete the task token from DynamoDB
	_, err = dynamodbClient.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(dynamoDBTable),
		Key: map[string]types.AttributeValue{
			"JobId": &types.AttributeValueMemberS{Value: jobName},
		},
	})
	if err != nil {
		log.Printf("Warning: Failed to delete DynamoDB entry for job %s: %v", jobName, err)
	} else {
		log.Printf("Deleted DynamoDB entry for Bedrock job: %s", jobName)
	}

	return nil
}

func main() {
	lambda.Start(handler)
}
