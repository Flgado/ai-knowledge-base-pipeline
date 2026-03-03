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

	knowledgeBaseID := os.Getenv("KNOWLEDGE_BASE_ID")
	if knowledgeBaseID == "" {
		log.Fatal("KNOWLEDGE_BASE_ID env var is required")
	}

	modelARN := os.Getenv("BEDROCK_MODEL_ARN")
	if modelARN == "" {
		modelARN = "eu.amazon.nova-lite-v1:0"
	}

	svc := NewAskGym(cfg, knowledgeBaseID, modelARN)
	lambda.Start(svc.Handler)
}
