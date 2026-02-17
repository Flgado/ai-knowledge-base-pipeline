package main

import (
	"context"
	"log"

	"github.com/aws/aws-lambda-go/lambda"
)

type Input struct {
	Action    string `json:"action"`
	JobID     string `json:"JobId"`
	TaskToken string `json:"TaskToken"`
}

// This Lambda is invoked with .waitForTaskToken pattern
// It doesn't need to do anything - Step Functions handles DynamoDB write
// This just exists as a placeholder for the .waitForTaskToken integration
// The execution will pause here until textract-callback calls SendTaskSuccess
func handler(ctx context.Context, input Input) error {
	log.Printf("WaitForCallback state entered for JobId: %s", input.JobID)
	log.Printf("Task token stored in DynamoDB by Step Functions")
	log.Printf("Execution will pause here until SendTaskSuccess is called")

	// Note: This function returns immediately, but Step Functions will NOT
	// proceed to the next state because of .waitForTaskToken
	// The execution remains paused until the textract-callback Lambda
	// calls SendTaskSuccess with this task token

	return nil
}

func main() {
	lambda.Start(handler)
}
