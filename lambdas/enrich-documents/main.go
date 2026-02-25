package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("load aws config: %v", err)
	}

	textractBucket := os.Getenv("TEXTRACT_BUCKET")
	if textractBucket == "" {
		log.Fatal("TEXTRACT_BUCKET environment variable is required")
	}

	manifestBucket := os.Getenv("MANIFEST_BUCKET")
	if manifestBucket == "" {
		log.Fatal("MANIFEST_BUCKET environment variable is required")
	}

	modelID := os.Getenv("BEDROCK_MODEL_ID")
	if modelID == "" {
		modelID = "eu.amazon.nova-pro-v1:0"
	}

	svc := NewEnrichDocuments(cfg, textractBucket, manifestBucket, modelID)

	lambda.Start(svc.Handler)
}
