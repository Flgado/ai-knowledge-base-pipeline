package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/textract"
	"github.com/aws/aws-sdk-go-v2/service/textract/types"
	"github.com/aws/aws-sdk-go/aws"
)

type InputEvent struct {
	JobID        string `json:"JobId"`
	Status       string `json:"Status"`
	OriginalFile string `json:"OriginalFile"`
}

type OutputResponse struct {
	StatusCode         int    `json:"statusCode"`
	JobID              string `json:"JobId"`
	OriginalFile       string `json:"OriginalFile"`
	PagesProcessed     int    `json:"PagesProcessed"`
	TotalBlocks        int    `json:"TotalBlocks"`
	TextLinesExtracted int    `json:"TextLinesExtracted"`
	S3OutputKey        string `json:"S3OutputKey"`
	Message            string `json:"message"`
}

type TextractResult struct {
	JobID              string   `json:"jobId"`
	OriginalFile       string   `json:"originalFile"`
	PagesProcessed     int      `json:"pagesProcessed"`
	TotalBlocks        int      `json:"totalBlocks"`
	TextLinesExtracted int      `json:"textLinesExtracted"`
	TextLines          []string `json:"textLines"`
	FullText           string   `json:"fullText"`
}

var (
	textractClient *textract.Client
	s3Client       *s3.Client
	outputBucket   string
)

func init() {
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatalf("Unable to load AWS SDK config: %v", err)
	}

	textractClient = textract.NewFromConfig(cfg)
	s3Client = s3.NewFromConfig(cfg)
	outputBucket = os.Getenv("OUTPUT_BUCKET")

	if outputBucket == "" {
		log.Fatal("OUTPUT_BUCKET environment variable is required")
	}
}

func handler(ctx context.Context, event InputEvent) (*OutputResponse, error) {
	log.Printf("Received event: %+v", event)

	if event.JobID == "" {
		return nil, fmt.Errorf("JobId is required")
	}

	if event.Status != "SUCCEEDED" {
		return &OutputResponse{
			StatusCode:   200,
			JobID:        event.JobID,
			OriginalFile: event.OriginalFile,
			Message:      fmt.Sprintf("Textract job did not succeed: %s", event.Status),
		}, nil
	}

	log.Printf("Fetching Textract results for JobId: %s", event.JobID)
	log.Printf("Original file: %s", event.OriginalFile)

	// Fetch all pages of Textract results
	var allBlocks []types.Block
	var nextToken *string
	pagesProcessed := 0

	for {
		input := &textract.GetDocumentAnalysisInput{
			JobId: aws.String(event.JobID),
		}

		if nextToken != nil {
			input.NextToken = nextToken
		}

		result, err := textractClient.GetDocumentAnalysis(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("failed to get document analysis: %w", err)
		}

		pagesProcessed++
		allBlocks = append(allBlocks, result.Blocks...)

		if result.NextToken == nil {
			break
		}

		nextToken = result.NextToken
		log.Printf("Fetched %d blocks, continuing with NextToken...", len(result.Blocks))
	}

	log.Printf("Total blocks retrieved: %d", len(allBlocks))

	// Extract text lines
	textLines := extractTextLines(allBlocks)
	fullText := strings.Join(textLines, "\n")

	// Print summary
	printSeparator()
	log.Println("TEXTRACT RESULTS SUMMARY")
	printSeparator()
	log.Printf("Job ID: %s", event.JobID)
	log.Printf("Original File: %s", event.OriginalFile)
	log.Printf("Pages Processed: %d", pagesProcessed)
	log.Printf("Total Blocks: %d", len(allBlocks))
	log.Printf("Text Lines Extracted: %d", len(textLines))
	printSeparator()

	// Print first 10 lines
	if len(textLines) > 0 {
		log.Println("\nFirst 10 lines of extracted text:")
		log.Println(strings.Repeat("-", 80))
		maxLines := 10
		if len(textLines) < maxLines {
			maxLines = len(textLines)
		}
		for i := 0; i < maxLines; i++ {
			log.Printf("%d. %s", i+1, textLines[i])
		}
		if len(textLines) > 10 {
			log.Printf("... and %d more lines", len(textLines)-10)
		}
	} else {
		log.Println("No text lines found in document")
	}

	printSeparator()

	// Save results to S3
	s3Key, err := saveToS3(ctx, TextractResult{
		JobID:              event.JobID,
		OriginalFile:       event.OriginalFile,
		PagesProcessed:     pagesProcessed,
		TotalBlocks:        len(allBlocks),
		TextLinesExtracted: len(textLines),
		TextLines:          textLines,
		FullText:           fullText,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to save results to S3: %w", err)
	}

	log.Printf("✅ Saved Textract results to S3: %s", s3Key)

	return &OutputResponse{
		StatusCode:         200,
		JobID:              event.JobID,
		OriginalFile:       event.OriginalFile,
		PagesProcessed:     pagesProcessed,
		TotalBlocks:        len(allBlocks),
		TextLinesExtracted: len(textLines),
		S3OutputKey:        s3Key,
		Message:            "Successfully fetched and saved Textract results to S3",
	}, nil
}

func saveToS3(ctx context.Context, result TextractResult) (string, error) {
	// Create S3 key: textract-results/{original-filename-without-extension}.json
	baseFileName := filepath.Base(result.OriginalFile)
	nameWithoutExt := strings.TrimSuffix(baseFileName, filepath.Ext(baseFileName))
	s3Key := fmt.Sprintf("textract-results/%s.json", nameWithoutExt)

	// Marshal to JSON
	jsonData, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal JSON: %w", err)
	}

	// Upload to S3
	_, err = s3Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(outputBucket),
		Key:         aws.String(s3Key),
		Body:        bytes.NewReader(jsonData),
		ContentType: aws.String("application/json"),
	})
	if err != nil {
		return "", fmt.Errorf("failed to upload to S3: %w", err)
	}

	return s3Key, nil
}

func extractTextLines(blocks []types.Block) []string {
	var lines []string

	for _, block := range blocks {
		if block.BlockType == types.BlockTypeLine {
			if block.Text != nil && *block.Text != "" {
				lines = append(lines, *block.Text)
			}
		}
	}

	return lines
}

func printSeparator() {
	log.Println(strings.Repeat("=", 80))
}

func main() {
	lambda.Start(handler)
}
