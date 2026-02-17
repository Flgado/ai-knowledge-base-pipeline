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

type TextractNotification struct {
	JobID            string                 `json:"JobId"`
	Status           string                 `json:"Status"`
	API              string                 `json:"API,omitempty"`
	DocumentLocation map[string]interface{} `json:"DocumentLocation,omitempty"`
}

type TaskOutput struct {
	JobID            string      `json:"JobId"`
	Status           string      `json:"Status"`
	OriginalFile     string      `json:"OriginalFile"`
	DocumentLocation interface{} `json:"DocumentLocation,omitempty"`
	API              string      `json:"API,omitempty"`
}

var (
	dynamodbClient *dynamodb.Client
	sfnClient      *sfn.Client
	tableName      string
)

func init() {
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatalf("Unable to load AWS SDK config: %v", err)
	}

	dynamodbClient = dynamodb.NewFromConfig(cfg)
	sfnClient = sfn.NewFromConfig(cfg)
	tableName = os.Getenv("DYNAMODB_TABLE")

	if tableName == "" {
		log.Fatal("DYNAMODB_TABLE environment variable is required")
	}
}

func handler(ctx context.Context, event events.SNSEvent) error {
	log.Printf("Received event with %d records", len(event.Records))

	for _, record := range event.Records {
		if err := processRecord(ctx, record); err != nil {
			log.Printf("Error processing record: %v", err)
			return err
		}
	}

	return nil
}

func processRecord(ctx context.Context, record events.SNSEventRecord) error {
	log.Printf("Processing SNS message: %s", record.SNS.Message)

	// Parse Textract notification
	var notification TextractNotification
	if err := json.Unmarshal([]byte(record.SNS.Message), &notification); err != nil {
		return fmt.Errorf("failed to parse SNS message: %w", err)
	}

	log.Printf("Textract Job %s completed with status: %s", notification.JobID, notification.Status)

	if notification.Status == "SUCCEEDED" {
		return handleSuccess(ctx, notification)
	} else if notification.Status == "FAILED" {
		return handleFailure(ctx, notification)
	}

	log.Printf("Unexpected status: %s", notification.Status)
	return nil
}

func handleSuccess(ctx context.Context, notification TextractNotification) error {
	// Get task token from DynamoDB
	result, err := dynamodbClient.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"JobId": &types.AttributeValueMemberS{Value: notification.JobID},
		},
	})

	if err != nil {
		return fmt.Errorf("failed to get item from DynamoDB: %w", err)
	}

	if result.Item == nil {
		log.Printf("No task token found for JobId: %s", notification.JobID)
		return nil
	}

	// Extract values from DynamoDB item
	taskToken := result.Item["TaskToken"].(*types.AttributeValueMemberS).Value
	originalFile := ""
	if of, ok := result.Item["OriginalFile"]; ok {
		originalFile = of.(*types.AttributeValueMemberS).Value
	}

	log.Printf("Found task token for file: %s", originalFile)

	// Prepare output
	output := TaskOutput{
		JobID:            notification.JobID,
		Status:           notification.Status,
		OriginalFile:     originalFile,
		DocumentLocation: notification.DocumentLocation,
		API:              notification.API,
	}

	outputJSON, err := json.Marshal(output)
	if err != nil {
		return fmt.Errorf("failed to marshal output: %w", err)
	}

	// Send task success to Step Functions
	_, err = sfnClient.SendTaskSuccess(ctx, &sfn.SendTaskSuccessInput{
		TaskToken: aws.String(taskToken),
		Output:    aws.String(string(outputJSON)),
	})

	if err != nil {
		return fmt.Errorf("failed to send task success: %w", err)
	}

	log.Printf("Successfully resumed Step Functions for JobId: %s", notification.JobID)

	// Clean up DynamoDB entry
	_, err = dynamodbClient.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"JobId": &types.AttributeValueMemberS{Value: notification.JobID},
		},
	})

	if err != nil {
		log.Printf("Warning: failed to delete DynamoDB entry: %v", err)
	} else {
		log.Printf("Deleted DynamoDB entry for JobId: %s", notification.JobID)
	}

	return nil
}

func handleFailure(ctx context.Context, notification TextractNotification) error {
	// Get task token from DynamoDB
	result, err := dynamodbClient.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"JobId": &types.AttributeValueMemberS{Value: notification.JobID},
		},
	})

	if err != nil {
		return fmt.Errorf("failed to get item from DynamoDB: %w", err)
	}

	if result.Item == nil {
		log.Printf("No task token found for JobId: %s", notification.JobID)
		return nil
	}

	taskToken := result.Item["TaskToken"].(*types.AttributeValueMemberS).Value

	// Send task failure to Step Functions
	_, err = sfnClient.SendTaskFailure(ctx, &sfn.SendTaskFailureInput{
		TaskToken: aws.String(taskToken),
		Error:     aws.String("TextractFailed"),
		Cause:     aws.String(fmt.Sprintf("Textract job failed with status: %s", notification.Status)),
	})

	if err != nil {
		return fmt.Errorf("failed to send task failure: %w", err)
	}

	log.Printf("Sent task failure for JobId: %s", notification.JobID)

	// Clean up DynamoDB entry
	dynamodbClient.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"JobId": &types.AttributeValueMemberS{Value: notification.JobID},
		},
	})

	return nil
}

func main() {
	lambda.Start(handler)
}
