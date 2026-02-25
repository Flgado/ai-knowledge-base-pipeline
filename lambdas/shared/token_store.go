package shared

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbTypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
)

// DynamoDBAPI is the subset of the DynamoDB client needed for task-token operations.
type DynamoDBAPI interface {
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	DeleteItem(ctx context.Context, params *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
}

// StepFunctionsAPI is the subset of the SFN client used by callback Lambdas.
type StepFunctionsAPI interface {
	SendTaskSuccess(ctx context.Context, params *sfn.SendTaskSuccessInput, optFns ...func(*sfn.Options)) (*sfn.SendTaskSuccessOutput, error)
	SendTaskFailure(ctx context.Context, params *sfn.SendTaskFailureInput, optFns ...func(*sfn.Options)) (*sfn.SendTaskFailureOutput, error)
}

// TokenEntry holds all DynamoDB fields written by the StoreTaskTokenAndWait step.
type TokenEntry struct {
	TaskToken    string
	OriginalFile string
}

// TokenStore handles DynamoDB task-token lookup and cleanup for the
// waitForTaskToken callback pattern.
type TokenStore struct {
	ddb       DynamoDBAPI
	tableName string
}

// NewTokenStore creates a TokenStore backed by the given DynamoDB client.
func NewTokenStore(ddb DynamoDBAPI, tableName string) *TokenStore {
	return &TokenStore{ddb: ddb, tableName: tableName}
}

// GetEntry reads the token and original file for the given jobID.
// Returns (nil, nil) when the entry does not exist (already cleaned up or never written).
func (t *TokenStore) GetEntry(ctx context.Context, jobID string) (*TokenEntry, error) {
	out, err := t.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(t.tableName),
		Key: map[string]ddbTypes.AttributeValue{
			"JobId": &ddbTypes.AttributeValueMemberS{Value: jobID},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("ddb get: %w", err)
	}
	if out.Item == nil {
		return nil, nil
	}

	tokenAttr, ok := out.Item["TaskToken"].(*ddbTypes.AttributeValueMemberS)
	if !ok {
		return nil, errors.New("TaskToken missing or wrong type")
	}

	entry := &TokenEntry{TaskToken: tokenAttr.Value}
	if of, ok := out.Item["OriginalFile"].(*ddbTypes.AttributeValueMemberS); ok {
		entry.OriginalFile = of.Value
	}

	return entry, nil
}

// DeleteEntry removes the DynamoDB row for the given jobID.
func (t *TokenStore) DeleteEntry(ctx context.Context, jobID string) error {
	_, err := t.ddb.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(t.tableName),
		Key: map[string]ddbTypes.AttributeValue{
			"JobId": &ddbTypes.AttributeValueMemberS{Value: jobID},
		},
	})
	return err
}

// IsTaskAlreadyCompleted reports whether err means the task token has already
// been resolved — used as an idempotency guard in callback Lambdas.
func IsTaskAlreadyCompleted(err error) bool {
	return err != nil && strings.Contains(err.Error(), "Task does not exist")
}
