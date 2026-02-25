package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/sfn"

	"github.com/Flgado/ai-knowledge-base-pipeline/shared"
)

// TextractCallback resumes Step Functions executions that are waiting
// for a Textract job to complete (waitForTaskToken callback pattern).
type TextractCallback struct {
	store *shared.TokenStore
	sfn   shared.StepFunctionsAPI
}

// NewTextractCallback wires up the service with real AWS clients.
func NewTextractCallback(cfg aws.Config, tableName string) *TextractCallback {
	return &TextractCallback{
		store: shared.NewTokenStore(dynamodb.NewFromConfig(cfg), tableName),
		sfn:   sfn.NewFromConfig(cfg),
	}
}

// TextractNotification is the payload Textract publishes to SNS.
type TextractNotification struct {
	JobID  string `json:"JobId"`
	Status string `json:"Status"`
}

// callbackOutput is the payload forwarded to Step Functions as the result of
// StoreTaskTokenAndWait — the FetchTextractResults state uses all three fields.
type callbackOutput struct {
	JobID        string `json:"JobId"`
	Status       string `json:"Status"`
	OriginalFile string `json:"OriginalFile"`
}

func (s *TextractCallback) Handler(ctx context.Context, event events.SNSEvent) error {
	for _, record := range event.Records {
		if err := s.processRecord(ctx, record); err != nil {
			return err
		}
	}
	return nil
}

func (s *TextractCallback) processRecord(ctx context.Context, record events.SNSEventRecord) error {
	var n TextractNotification
	if err := json.Unmarshal([]byte(record.SNS.Message), &n); err != nil {
		return fmt.Errorf("unmarshal sns: %w", err)
	}

	switch n.Status {
	case "SUCCEEDED":
		return s.handleSuccess(ctx, n)
	case "FAILED":
		return s.handleFailure(ctx, n)
	default:
		return nil
	}
}

func (s *TextractCallback) handleSuccess(ctx context.Context, n TextractNotification) error {
	entry, err := s.store.GetEntry(ctx, n.JobID)
	if err != nil {
		return err
	}
	if entry == nil {
		return nil
	}

	out := callbackOutput{
		JobID:        n.JobID,
		Status:       n.Status,
		OriginalFile: entry.OriginalFile,
	}
	outJSON, _ := json.Marshal(out)

	_, err = s.sfn.SendTaskSuccess(ctx, &sfn.SendTaskSuccessInput{
		TaskToken: aws.String(entry.TaskToken),
		Output:    aws.String(string(outJSON)),
	})
	if err != nil {
		if shared.IsTaskAlreadyCompleted(err) {
			return nil
		}
		return fmt.Errorf("send success: %w", err)
	}

	return s.store.DeleteEntry(ctx, n.JobID)
}

func (s *TextractCallback) handleFailure(ctx context.Context, n TextractNotification) error {
	entry, err := s.store.GetEntry(ctx, n.JobID)
	if err != nil {
		return err
	}
	if entry == nil {
		return nil
	}

	_, err = s.sfn.SendTaskFailure(ctx, &sfn.SendTaskFailureInput{
		TaskToken: aws.String(entry.TaskToken),
		Error:     aws.String("TextractFailed"),
	})
	if err != nil {
		if shared.IsTaskAlreadyCompleted(err) {
			return nil
		}
		return fmt.Errorf("send failure: %w", err)
	}

	return s.store.DeleteEntry(ctx, n.JobID)
}
