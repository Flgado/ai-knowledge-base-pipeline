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

	outputBucket := os.Getenv("OUTPUT_BUCKET")
	if outputBucket == "" {
		log.Fatal("OUTPUT_BUCKET environment variable is required")
	}

	svc := NewTextractResults(cfg, outputBucket)

	lambda.Start(svc.Handler)
}
