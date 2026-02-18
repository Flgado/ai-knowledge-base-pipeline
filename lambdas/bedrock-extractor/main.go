package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go/aws"
)

type InputEvent struct {
	JobName string `json:"jobName"`
	Status  string `json:"status"`
	JobArn  string `json:"jobArn"`
}

type OutputResponse struct {
	ProcessedCount int      `json:"processed_count"`
	BedrockJobID   string   `json:"bedrock_job_id"`
	Message        string   `json:"message"`
	Files          []string `json:"files"`
}

// Bedrock batch output format
type BedrockBatchResult struct {
	RecordID    string      `json:"recordId"`
	ModelOutput ModelOutput `json:"modelOutput"`
}

type ModelOutput struct {
	Output MessageOutput `json:"output"`
}

type MessageOutput struct {
	Message BedrockMessage `json:"message"`
}

type BedrockMessage struct {
	Content []ContentBlock `json:"content"`
}

type ContentBlock struct {
	Text string `json:"text"`
}

// Extracted gym document metadata
type GymMetadata struct {
	DocumentType        string          `json:"document_type"`
	GymName             string          `json:"gym_name"`
	Location            string          `json:"location"`
	KeyTopics           []string        `json:"key_topics"`
	PricingInfo         *PricingInfo    `json:"pricing_info,omitempty"`
	EquipmentCategories []string        `json:"equipment_categories,omitempty"`
	Amenities           []string        `json:"amenities,omitempty"`
	ContactInfo         *ContactInfo    `json:"contact_info,omitempty"`
	Summary             string          `json:"summary"`
	SearchableKeywords  []string        `json:"searchable_keywords"`
}

type PricingInfo struct {
	MonthlyPrice int      `json:"monthly_price,omitempty"`
	AnnualPrice  int      `json:"annual_price,omitempty"`
	Discounts    []string `json:"discounts,omitempty"`
}

type ContactInfo struct {
	Email   string `json:"email,omitempty"`
	Phone   string `json:"phone,omitempty"`
	Address string `json:"address,omitempty"`
}

// Bedrock Knowledge Base metadata format
type KnowledgeBaseMetadata struct {
	MetadataAttributes map[string]interface{} `json:"metadataAttributes"`
}

var (
	s3Client             *s3.Client
	inputBucket          string
	outputBucket         string
	bedrockResultsPrefix string
)

func init() {
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatalf("Unable to load AWS SDK config: %v", err)
	}

	s3Client = s3.NewFromConfig(cfg)
	inputBucket = os.Getenv("INPUT_BUCKET")
	outputBucket = os.Getenv("OUTPUT_BUCKET")
	bedrockResultsPrefix = os.Getenv("BEDROCK_BATCH_RESULTS_PREFIX")

	if inputBucket == "" || outputBucket == "" || bedrockResultsPrefix == "" {
		log.Fatal("INPUT_BUCKET, OUTPUT_BUCKET, and BEDROCK_BATCH_RESULTS_PREFIX environment variables are required")
	}

	log.Printf("Initialized with INPUT_BUCKET=%s, OUTPUT_BUCKET=%s, BEDROCK_RESULTS_PREFIX=%s", 
		inputBucket, outputBucket, bedrockResultsPrefix)
}

func handler(ctx context.Context, event InputEvent) (*OutputResponse, error) {
	log.Printf("Received event: %+v", event)

	// Extract job ID from ARN (last part after /)
	bedrockJobID := event.JobName
	if event.JobArn != "" {
		parts := strings.Split(event.JobArn, "/")
		if len(parts) > 0 {
			bedrockJobID = parts[len(parts)-1]
		}
	}

	log.Printf("Processing Bedrock job: %s", bedrockJobID)

	// Find the Bedrock output file in S3
	jsonlKey := fmt.Sprintf("%s/%s", bedrockResultsPrefix, bedrockJobID)
	
	log.Printf("Looking for Bedrock results with prefix: %s", jsonlKey)

	listOutput, err := s3Client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(inputBucket),
		Prefix: aws.String(jsonlKey),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list S3 objects: %w", err)
	}

	if len(listOutput.Contents) == 0 {
		return nil, fmt.Errorf("no results found for Bedrock job: %s", bedrockJobID)
	}

	// Get the first JSONL file
	var jsonlObjectKey string
	for _, obj := range listOutput.Contents {
		if strings.HasSuffix(*obj.Key, ".jsonl") || strings.HasSuffix(*obj.Key, ".out") {
			jsonlObjectKey = *obj.Key
			break
		}
	}

	if jsonlObjectKey == "" {
		return nil, fmt.Errorf("no JSONL output file found for job: %s", bedrockJobID)
	}

	log.Printf("Reading Bedrock results from: s3://%s/%s", inputBucket, jsonlObjectKey)

	// Download the JSONL file
	getOutput, err := s3Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(inputBucket),
		Key:    aws.String(jsonlObjectKey),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get Bedrock results: %w", err)
	}
	defer getOutput.Body.Close()

	jsonlContent, err := io.ReadAll(getOutput.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read Bedrock results: %w", err)
	}

	log.Printf("Read %d bytes of Bedrock results", len(jsonlContent))

	// Process each line of JSONL
	lines := strings.Split(string(jsonlContent), "\n")
	var processedFiles []string

	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		log.Printf("Processing line %d of %d", i+1, len(lines))

		var result BedrockBatchResult
		if err := json.Unmarshal([]byte(line), &result); err != nil {
			log.Printf("Warning: Failed to parse line %d: %v", i+1, err)
			continue
		}

		// Extract the model's text output
		if len(result.ModelOutput.Output.Message.Content) == 0 {
			log.Printf("Warning: No content in model output for record %s", result.RecordID)
			continue
		}

		modelText := result.ModelOutput.Output.Message.Content[0].Text

		// Parse the metadata from the model output
		metadata, err := parseGymMetadata(result.RecordID, modelText)
		if err != nil {
			log.Printf("Warning: Failed to parse metadata for record %s: %v", result.RecordID, err)
			continue
		}

		// Convert to Knowledge Base metadata format
		kbMetadata := convertToKnowledgeBaseMetadata(metadata)

		// Create metadata filename: {recordId}_results.txt.metadata.json
		metadataFilename := fmt.Sprintf("%s_results.txt.metadata.json", result.RecordID)

		// Upload metadata to S3
		if err := uploadMetadataToS3(ctx, metadataFilename, kbMetadata); err != nil {
			log.Printf("Warning: Failed to upload metadata for %s: %v", result.RecordID, err)
			continue
		}

		log.Printf("✅ Created metadata file: %s", metadataFilename)
		processedFiles = append(processedFiles, metadataFilename)
	}

	log.Printf("✅ Successfully processed %d documents", len(processedFiles))

	return &OutputResponse{
		ProcessedCount: len(processedFiles),
		BedrockJobID:   bedrockJobID,
		Files:          processedFiles,
		Message:        fmt.Sprintf("Successfully processed %d gym documents", len(processedFiles)),
	}, nil
}

func parseGymMetadata(recordID, modelOutput string) (*GymMetadata, error) {
	// Clean up the output (remove extra newlines, trailing commas)
	cleaned := strings.ReplaceAll(modelOutput, "\n", " ")
	cleaned = regexp.MustCompile(`\r`).ReplaceAllString(cleaned, "")
	cleaned = regexp.MustCompile(`,\s*}`).ReplaceAllString(cleaned, "}")
	cleaned = regexp.MustCompile(`,\s*\]`).ReplaceAllString(cleaned, "]")

	// Try to extract JSON from the output (sometimes models wrap JSON in text)
	jsonRegex := regexp.MustCompile(`\{[\s\S]*\}`)
	matches := jsonRegex.FindString(cleaned)
	if matches != "" {
		cleaned = matches
	}

	var metadata GymMetadata
	if err := json.Unmarshal([]byte(cleaned), &metadata); err != nil {
		log.Printf("Error parsing JSON for record %s: %v", recordID, err)
		log.Printf("Cleaned output (first 500 chars): %s", cleaned[:min(500, len(cleaned))])
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	return &metadata, nil
}

func convertToKnowledgeBaseMetadata(gym *GymMetadata) *KnowledgeBaseMetadata {
	attributes := map[string]interface{}{
		"document_type": gym.DocumentType,
		"gym_name":      gym.GymName,
		"location":      gym.Location,
		"key_topics":    strings.Join(gym.KeyTopics, ", "),
		"summary":       gym.Summary,
		"keywords":      strings.Join(gym.SearchableKeywords, ", "),
	}

	if gym.PricingInfo != nil {
		if gym.PricingInfo.MonthlyPrice > 0 {
			attributes["monthly_price"] = gym.PricingInfo.MonthlyPrice
		}
		if gym.PricingInfo.AnnualPrice > 0 {
			attributes["annual_price"] = gym.PricingInfo.AnnualPrice
		}
		if len(gym.PricingInfo.Discounts) > 0 {
			attributes["discounts"] = strings.Join(gym.PricingInfo.Discounts, ", ")
		}
	}

	if len(gym.EquipmentCategories) > 0 {
		attributes["equipment"] = strings.Join(gym.EquipmentCategories, ", ")
	}

	if len(gym.Amenities) > 0 {
		attributes["amenities"] = strings.Join(gym.Amenities, ", ")
	}

	if gym.ContactInfo != nil {
		if gym.ContactInfo.Email != "" {
			attributes["contact_email"] = gym.ContactInfo.Email
		}
		if gym.ContactInfo.Phone != "" {
			attributes["contact_phone"] = gym.ContactInfo.Phone
		}
		if gym.ContactInfo.Address != "" {
			attributes["address"] = gym.ContactInfo.Address
		}
	}

	return &KnowledgeBaseMetadata{
		MetadataAttributes: attributes,
	}
}

func uploadMetadataToS3(ctx context.Context, filename string, metadata *KnowledgeBaseMetadata) error {
	metadataJSON, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal metadata: %w", err)
	}

	_, err = s3Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(outputBucket),
		Key:         aws.String(filename),
		Body:        bytes.NewReader(metadataJSON),
		ContentType: aws.String("application/json"),
	})
	if err != nil {
		return fmt.Errorf("failed to upload to S3: %w", err)
	}

	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func main() {
	lambda.Start(handler)
}
