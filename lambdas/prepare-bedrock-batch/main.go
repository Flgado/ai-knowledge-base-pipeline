package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/google/uuid"
)

type InputEvent struct {
	MapResults []interface{} `json:"mapResults,omitempty"`
}

type OutputResponse struct {
	StatusCode   int    `json:"statusCode"`
	InputS3URI   string `json:"input_s3_uri"`
	OutputS3URI  string `json:"output_s3_uri"`
	JobName      string `json:"job_name"`
	NumDocuments int    `json:"num_documents"`
	Message      string `json:"message"`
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

type BedrockBatchRecord struct {
	RecordID   string            `json:"recordId"`
	ModelInput BedrockModelInput `json:"modelInput"`
}

type BedrockModelInput struct {
	Messages        []BedrockMessage `json:"messages"`
	InferenceConfig InferenceConfig  `json:"inferenceConfig"`
}

type BedrockMessage struct {
	Role    string           `json:"role"`
	Content []MessageContent `json:"content"`
}

type MessageContent struct {
	Text string `json:"text"`
}

type InferenceConfig struct {
	MaxTokens int `json:"maxTokens"`
}

var (
	s3Client             *s3.Client
	textractBucket       string
	bedrockBucket        string
	bedrockResultsPrefix string = "batch-output"
)

const PROMPT_TEMPLATE = `Analyze the following gym facility document from FOLGADO GYM and extract structured metadata for our knowledge base system.

Extract the following information from this gym document:

1. **document_type**: What type of gym document is this?
   - "facilities": Information about equipment, amenities, and physical space
   - "pricing": Membership pricing, packages, and payment options
   - "class_schedule": Class times, instructors, and program descriptions
   - "trainers": Personal trainer profiles, specializations, and availability
   - "policies": Cancellation policies, rules, and terms of service
   - "general_info": General gym information, contact details, hours

2. **gym_name**: The name of the gym (should be "FOLGADO GYM")

3. **location**: City and state information (e.g., "Austin, TX")

4. **key_topics**: List 3-5 main topics covered in this document (e.g., ["strength equipment", "cardio machines", "locker rooms"])

5. **pricing_info**: If this is a pricing document, extract:
   - Monthly membership price (just the number)
   - Annual membership price (just the number)
   - Any special discounts mentioned (e.g., "student", "military", "couples")

6. **equipment_categories**: If this is a facilities document, list equipment categories (e.g., ["barbells", "dumbbells", "cardio machines"])

7. **amenities**: List of amenities mentioned (e.g., ["sauna", "ice bath", "outdoor patio", "yoga studio"])

8. **contact_info**: Extract contact information if available:
   - Email address
   - Phone number
   - Physical address

9. **summary**: Provide a 2-3 sentence summary of the document's main content

10. **searchable_keywords**: Generate 10-15 keywords that would help find this document in a search (e.g., "membership prices", "squat racks", "personal training rates")

Document text follows:

<gym_document>
%s
</gym_document>

You must provide your response in valid JSON format. Here is the expected structure:

{
  "document_type": "facilities",
  "gym_name": "FOLGADO GYM",
  "location": "Austin, TX",
  "key_topics": ["strength equipment", "cardio machines", "amenities"],
  "pricing_info": {
    "monthly_price": 159,
    "annual_price": 1599,
    "discounts": ["student", "military"]
  },
  "equipment_categories": ["barbells", "dumbbells", "cardio"],
  "amenities": ["sauna", "ice bath", "yoga studio"],
  "contact_info": {
    "email": "info@folgadogym.com",
    "phone": "(512) 555-0187",
    "address": "2401 E 6th Street, Austin, TX 78702"
  },
  "summary": "This document provides comprehensive information about FOLGADO GYM's world-class facilities and equipment.",
  "searchable_keywords": ["folgado gym", "austin gym", "strength training", "power racks", "membership"]
}

Return only valid JSON matching the schema above. Do not include any text outside the JSON structure.`

func init() {
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatalf("Unable to load AWS SDK config: %v", err)
	}

	s3Client = s3.NewFromConfig(cfg)
	textractBucket = os.Getenv("TEXTRACT_BUCKET")
	bedrockBucket = os.Getenv("BEDROCK_BUCKET")

	if textractBucket == "" || bedrockBucket == "" {
		log.Fatal("TEXTRACT_BUCKET and BEDROCK_BUCKET environment variables are required")
	}

	log.Printf("Initialized with TEXTRACT_BUCKET=%s, BEDROCK_BUCKET=%s", textractBucket, bedrockBucket)
}

func handler(ctx context.Context, event InputEvent) (*OutputResponse, error) {
	log.Printf("Received event: %+v", event)

	// List all Textract results from S3
	log.Printf("Listing Textract results from s3://%s/textract-results/", textractBucket)

	listOutput, err := s3Client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(textractBucket),
		Prefix: aws.String("textract-results/"),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list S3 objects: %w", err)
	}

	if len(listOutput.Contents) == 0 {
		return nil, fmt.Errorf("no Textract results found in S3")
	}

	log.Printf("Found %d Textract result files", len(listOutput.Contents))

	// Read and process each Textract result
	var batchRecords []string
	for _, obj := range listOutput.Contents {
		// Skip directories
		if strings.HasSuffix(*obj.Key, "/") {
			continue
		}

		log.Printf("Reading Textract result: %s", *obj.Key)

		// Get the object from S3
		getOutput, err := s3Client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(textractBucket),
			Key:    obj.Key,
		})
		if err != nil {
			log.Printf("Error reading S3 object %s: %v", *obj.Key, err)
			continue
		}

		// Parse the Textract result
		var result TextractResult
		if err := json.NewDecoder(getOutput.Body).Decode(&result); err != nil {
			log.Printf("Error parsing Textract result %s: %v", *obj.Key, err)
			getOutput.Body.Close()
			continue
		}
		getOutput.Body.Close()

		if result.FullText == "" {
			log.Printf("Skipping %s: no text content", result.OriginalFile)
			continue
		}

		log.Printf("Processing %s (JobID: %s, %d characters)",
			result.OriginalFile, result.JobID, len(result.FullText))

		// Create prompt with the document text
		prompt := fmt.Sprintf(PROMPT_TEMPLATE, result.FullText)

		// Create Bedrock batch request record
		record := BedrockBatchRecord{
			RecordID: result.JobID,
			ModelInput: BedrockModelInput{
				Messages: []BedrockMessage{
					{
						Role: "user",
						Content: []MessageContent{
							{Text: prompt},
						},
					},
				},
				InferenceConfig: InferenceConfig{
					MaxTokens: 4096,
				},
			},
		}

		// Marshal to JSON
		recordJSON, err := json.Marshal(record)
		if err != nil {
			log.Printf("Error marshaling record for %s: %v", result.OriginalFile, err)
			continue
		}

		batchRecords = append(batchRecords, string(recordJSON))
		log.Printf("✅ Added record for %s to batch", result.OriginalFile)
	}

	if len(batchRecords) == 0 {
		return nil, fmt.Errorf("no valid Textract results to process")
	}

	// Create JSONL content (one JSON object per line)
	jsonlContent := strings.Join(batchRecords, "\n") + "\n"

	// Generate unique job name
	jobName := uuid.New().String()
	batchFileKey := fmt.Sprintf("batch/%s.jsonl", jobName)

	// Upload to S3
	log.Printf("Uploading batch file to s3://%s/%s", bedrockBucket, batchFileKey)
	_, err = s3Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bedrockBucket),
		Key:         aws.String(batchFileKey),
		Body:        bytes.NewReader([]byte(jsonlContent)),
		ContentType: aws.String("application/x-ndjson"),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to upload batch file to S3: %w", err)
	}

	inputS3URI := fmt.Sprintf("s3://%s/%s", bedrockBucket, batchFileKey)
	outputS3URI := fmt.Sprintf("s3://%s/%s/", bedrockBucket, bedrockResultsPrefix)

	log.Printf("✅ Bedrock batch file created successfully")
	log.Printf("   Job Name: %s", jobName)
	log.Printf("   Input URI: %s", inputS3URI)
	log.Printf("   Output URI: %s", outputS3URI)
	log.Printf("   Documents: %d", len(batchRecords))

	return &OutputResponse{
		StatusCode:   200,
		InputS3URI:   inputS3URI,
		OutputS3URI:  outputS3URI,
		JobName:      jobName,
		NumDocuments: len(batchRecords),
		Message:      fmt.Sprintf("Successfully created Bedrock batch file with %d gym documents", len(batchRecords)),
	}, nil
}

func main() {
	lambda.Start(handler)
}
