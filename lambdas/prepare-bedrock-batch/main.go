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
)

type InputEvent struct {
	MapResults []interface{} `json:"mapResults,omitempty"`
}

type OutputResponse struct {
	StatusCode     int    `json:"statusCode"`
	InputS3URI     string `json:"input_s3_uri"`
	OutputS3URI    string `json:"output_s3_uri"`
	ModelID        string `json:"model_id"`
	BedrockRoleARN string `json:"bedrock_role_arn"`
	RecordCount    int    `json:"record_count"`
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

// Bedrock batch inference JSONL record (Converse API format — works with Amazon Nova)
type BatchRecord struct {
	RecordID   string     `json:"recordId"`
	ModelInput ModelInput `json:"modelInput"`
}

type ModelInput struct {
	Messages        []NovaMessage   `json:"messages"`
	InferenceConfig InferenceConfig `json:"inferenceConfig"`
}

type NovaMessage struct {
	Role    string          `json:"role"`
	Content []NovaContent   `json:"content"`
}

type NovaContent struct {
	Text string `json:"text"`
}

type InferenceConfig struct {
	MaxTokens int `json:"maxTokens"`
}

var (
	s3Client       *s3.Client
	textractBucket string
	bedrockBucket  string
	modelID        string
	bedrockRoleARN string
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

4. **key_topics**: List 3-5 main topics covered in this document

5. **pricing_info**: If this is a pricing document, extract monthly/annual prices and discounts

6. **equipment_categories**: If this is a facilities document, list equipment categories

7. **amenities**: List of amenities mentioned

8. **contact_info**: Extract email, phone, and address if available

9. **summary**: Provide a 2-3 sentence summary of the document's main content

10. **searchable_keywords**: Generate 10-15 keywords that would help find this document

Document text:

<gym_document>
%s
</gym_document>

Return only valid JSON. No text outside the JSON structure:
{
  "document_type": "facilities",
  "gym_name": "FOLGADO GYM",
  "location": "Austin, TX",
  "key_topics": ["strength equipment", "cardio machines", "amenities"],
  "pricing_info": null,
  "equipment_categories": ["barbells", "dumbbells", "cardio"],
  "amenities": ["sauna", "ice bath", "yoga studio"],
  "contact_info": null,
  "summary": "Summary here.",
  "searchable_keywords": ["folgado gym", "austin gym", "strength training"]
}`

func init() {
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatalf("Unable to load AWS SDK config: %v", err)
	}

	s3Client = s3.NewFromConfig(cfg)
	textractBucket = os.Getenv("TEXTRACT_BUCKET")
	bedrockBucket = os.Getenv("BEDROCK_BUCKET")
	modelID = os.Getenv("BEDROCK_MODEL_ID")
	bedrockRoleARN = os.Getenv("BEDROCK_ROLE_ARN")

	if textractBucket == "" {
		log.Fatal("TEXTRACT_BUCKET environment variable is required")
	}
	if bedrockBucket == "" {
		log.Fatal("BEDROCK_BUCKET environment variable is required")
	}
	if modelID == "" {
		modelID = "amazon.nova-pro-v1:0"
	}

	log.Printf("Initialized: TEXTRACT_BUCKET=%s BEDROCK_BUCKET=%s MODEL=%s", textractBucket, bedrockBucket, modelID)
}

func handler(ctx context.Context, event InputEvent) (*OutputResponse, error) {
	log.Printf("PrepareBedrockBatch started - listing Textract results")

	listOutput, err := s3Client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(textractBucket),
		Prefix: aws.String("textract-results/"),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list S3 objects: %w", err)
	}
	if len(listOutput.Contents) == 0 {
		return nil, fmt.Errorf("no Textract results found in s3://%s/textract-results/", textractBucket)
	}

	log.Printf("Found %d Textract result files", len(listOutput.Contents))

	var jsonlLines [][]byte
	var recordIdx int

	for _, obj := range listOutput.Contents {
		if strings.HasSuffix(*obj.Key, "/") {
			continue
		}

		log.Printf("Reading: %s", *obj.Key)
		getOutput, err := s3Client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(textractBucket),
			Key:    obj.Key,
		})
		if err != nil {
			log.Printf("Error reading %s: %v", *obj.Key, err)
			continue
		}

		var result TextractResult
		if err := json.NewDecoder(getOutput.Body).Decode(&result); err != nil {
			log.Printf("Error parsing %s: %v", *obj.Key, err)
			getOutput.Body.Close()
			continue
		}
		getOutput.Body.Close()

		if result.FullText == "" {
			log.Printf("Skipping %s: no text content", result.OriginalFile)
			continue
		}

		recordIdx++
		prompt := fmt.Sprintf(PROMPT_TEMPLATE, result.FullText)

		record := BatchRecord{
			RecordID: fmt.Sprintf("%04d-%s", recordIdx, result.OriginalFile),
			ModelInput: ModelInput{
				Messages: []NovaMessage{{
					Role:    "user",
					Content: []NovaContent{{Text: prompt}},
				}},
				InferenceConfig: InferenceConfig{MaxTokens: 4096},
			},
		}

		line, err := json.Marshal(record)
		if err != nil {
			log.Printf("Error marshaling record for %s: %v", result.OriginalFile, err)
			continue
		}
		jsonlLines = append(jsonlLines, line)
	}

	if len(jsonlLines) == 0 {
		return nil, fmt.Errorf("no valid Textract results to process")
	}

	jsonlContent := bytes.Join(jsonlLines, []byte("\n"))

	inputKey := "batch-input/input.jsonl"
	_, err = s3Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bedrockBucket),
		Key:         aws.String(inputKey),
		Body:        bytes.NewReader(jsonlContent),
		ContentType: aws.String("application/jsonl"),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to upload JSONL to S3: %w", err)
	}

	inputS3URI := fmt.Sprintf("s3://%s/%s", bedrockBucket, inputKey)
	outputS3URI := fmt.Sprintf("s3://%s/batch-output/", bedrockBucket)

	log.Printf("✅ JSONL uploaded: %s (%d records)", inputS3URI, len(jsonlLines))

	return &OutputResponse{
		StatusCode:     200,
		InputS3URI:     inputS3URI,
		OutputS3URI:    outputS3URI,
		ModelID:        modelID,
		BedrockRoleARN: bedrockRoleARN,
		RecordCount:    len(jsonlLines),
	}, nil
}

func main() {
	lambda.Start(handler)
}
