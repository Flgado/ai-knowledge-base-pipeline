package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-lambda-go/lambda"
)

type Event struct {
	ManifestFile string `json:"manifestFile"`
	Bucket       string `json:"bucket"`
}

type Response struct {
	Message      string `json:"message"`
	ManifestFile string `json:"manifestFile"`
	Bucket       string `json:"bucket"`
}

func HandleRequest(ctx context.Context, event Event) (Response, error) {
	fmt.Printf("Received event: %+v\n", event)

	response := Response{
		Message:      "Hello World from Go Lambda!",
		ManifestFile: event.ManifestFile,
		Bucket:       event.Bucket,
	}

	jsonBytes, _ := json.MarshalIndent(response, "", "  ")
	fmt.Println(string(jsonBytes))

	return response, nil
}

func main() {
	lambda.Start(HandleRequest)
}
