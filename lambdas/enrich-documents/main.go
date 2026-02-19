package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	brtypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go/aws"
)

// Input from Step Functions — ignored, Lambda reads directly from S3
type InputEvent = interface{}

type OutputResponse struct {
	StatusCode    int      `json:"statusCode"`
	Processed     int      `json:"processed"`
	Skipped       int      `json:"skipped"`
	MetadataFiles []string `json:"metadataFiles"`
}

// Textract result written by textract-results Lambda
type TextractResult struct {
	JobID              string   `json:"jobId"`
	OriginalFile       string   `json:"originalFile"`
	PagesProcessed     int      `json:"pagesProcessed"`
	TotalBlocks        int      `json:"totalBlocks"`
	TextLinesExtracted int      `json:"textLinesExtracted"`
	TextLines          []string `json:"textLines"`
	FullText           string   `json:"fullText"`
}

// Bedrock KB metadata file format
type KBMetadata struct {
	MetadataAttributes map[string]interface{} `json:"metadataAttributes"`
}

var (
	s3Client       *s3.Client
	brClient       *bedrockruntime.Client
	textractBucket string
	manifestBucket string
	modelID        string
)

const promptTemplate = `Analyze the following gym facility document and extract structured metadata for our knowledge base system.

Extract the following information and return ONLY valid JSON with no text outside the JSON structure:

{
  "document_type": "<one of: facilities | pricing | class_schedule | trainers | policies | general_info>",
  "gym_name": "<name of the gym>",
  "location": "<city and state, e.g. Austin, TX>",
  "key_topics": ["<topic1>", "<topic2>", "<topic3>"],
  "summary": "<2-3 sentence summary of the document>",
  "amenities": ["<amenity1>", "<amenity2>"],
  "searchable_keywords": ["<kw1>", "<kw2>", "<kw3>", "<kw4>", "<kw5>"]
}

Document text:
<gym_document>
%s
</gym_document>`

func init() {
	cfg, err := config.LoadDefaultConfig(context.TODO())
	if err != nil {
		log.Fatalf("Unable to load AWS SDK config: %v", err)
	}

	s3Client = s3.NewFromConfig(cfg)
	brClient = bedrockruntime.NewFromConfig(cfg)

	textractBucket = os.Getenv("TEXTRACT_BUCKET")
	manifestBucket = os.Getenv("MANIFEST_BUCKET")
	modelID = os.Getenv("BEDROCK_MODEL_ID")

	if textractBucket == "" {
		log.Fatal("TEXTRACT_BUCKET environment variable is required")
	}
	if manifestBucket == "" {
		log.Fatal("MANIFEST_BUCKET environment variable is required")
	}
	if modelID == "" {
		modelID = "eu.amazon.nova-pro-v1:0"
	}

	log.Printf("Initialized: TEXTRACT_BUCKET=%s MANIFEST_BUCKET=%s MODEL=%s", textractBucket, manifestBucket, modelID)
}

func handler(ctx context.Context, event InputEvent) (*OutputResponse, error) {
	log.Printf("EnrichDocuments started — scanning textract results")

	listOutput, err := s3Client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(textractBucket),
		Prefix: aws.String("textract-results/"),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list textract results: %w", err)
	}
	if len(listOutput.Contents) == 0 {
		return nil, fmt.Errorf("no textract results found in s3://%s/textract-results/", textractBucket)
	}

	log.Printf("Found %d textract result files", len(listOutput.Contents))

	var processed, skipped int
	var metadataFiles []string

	for _, obj := range listOutput.Contents {
		if strings.HasSuffix(*obj.Key, "/") {
			continue
		}

		// Read Textract JSON
		getOut, err := s3Client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(textractBucket),
			Key:    obj.Key,
		})
		if err != nil {
			log.Printf("SKIP %s — failed to read: %v", *obj.Key, err)
			skipped++
			continue
		}

		var result TextractResult
		if err := json.NewDecoder(getOut.Body).Decode(&result); err != nil {
			log.Printf("SKIP %s — failed to parse: %v", *obj.Key, err)
			getOut.Body.Close()
			skipped++
			continue
		}
		getOut.Body.Close()

		if result.FullText == "" {
			log.Printf("SKIP %s — no text content", result.OriginalFile)
			skipped++
			continue
		}

		log.Printf("Calling Nova Pro for: %s", result.OriginalFile)

		// Call Nova Pro via Converse API
		prompt := fmt.Sprintf(promptTemplate, result.FullText)
		converseOut, err := brClient.Converse(ctx, &bedrockruntime.ConverseInput{
			ModelId: aws.String(modelID),
			Messages: []brtypes.Message{
				{
					Role: brtypes.ConversationRoleUser,
					Content: []brtypes.ContentBlock{
						&brtypes.ContentBlockMemberText{Value: prompt},
					},
				},
			},
			InferenceConfig: &brtypes.InferenceConfiguration{
				MaxTokens: aws.Int32(2048),
			},
		})
		if err != nil {
			log.Printf("SKIP %s — Nova Pro call failed: %v", result.OriginalFile, err)
			skipped++
			continue
		}

		// Extract text from response
		responseText := extractConverseText(converseOut)
		if responseText == "" {
			log.Printf("SKIP %s — empty response from model", result.OriginalFile)
			skipped++
			continue
		}

		// Parse the JSON from Nova Pro response
		var novaMetadata map[string]interface{}
		// Strip any markdown code fences the model might add
		cleaned := strings.TrimSpace(responseText)
		if idx := strings.Index(cleaned, "{"); idx > 0 {
			cleaned = cleaned[idx:]
		}
		if idx := strings.LastIndex(cleaned, "}"); idx >= 0 {
			cleaned = cleaned[:idx+1]
		}

		if err := json.Unmarshal([]byte(cleaned), &novaMetadata); err != nil {
			log.Printf("SKIP %s — failed to parse model JSON: %v\nRaw: %s", result.OriginalFile, err, cleaned)
			skipped++
			continue
		}

		// Build Bedrock KB metadata — only compact scalar fields.
		// S3 Vectors limits filterable metadata to 2048 bytes total per vector,
		// so we keep only the most useful filter attributes.
		attrs := make(map[string]interface{})
		scalarKeys := []string{"document_type", "gym_name", "location"}
		for _, k := range scalarKeys {
			if v, ok := novaMetadata[k]; ok && v != nil {
				if s, ok := v.(string); ok && s != "" {
					attrs[k] = s
				}
			}
		}
		// Truncate summary to 200 chars so it fits
		if s, ok := novaMetadata["summary"].(string); ok && s != "" {
			if len(s) > 200 {
				s = s[:200]
			}
			attrs["summary"] = s
		}
		attrs["source_file"] = result.OriginalFile

		kbMeta := KBMetadata{MetadataAttributes: attrs}
		metaBytes, err := json.MarshalIndent(kbMeta, "", "  ")
		if err != nil {
			log.Printf("SKIP %s — failed to marshal metadata: %v", result.OriginalFile, err)
			skipped++
			continue
		}

		// Write .metadata.json next to the PDF in manifest bucket
		metaKey := result.OriginalFile + ".metadata.json"
		_, err = s3Client.PutObject(ctx, &s3.PutObjectInput{
			Bucket:      aws.String(manifestBucket),
			Key:         aws.String(metaKey),
			Body:        strings.NewReader(string(metaBytes)),
			ContentType: aws.String("application/json"),
		})
		if err != nil {
			log.Printf("SKIP %s — failed to write metadata: %v", result.OriginalFile, err)
			skipped++
			continue
		}

		log.Printf("✅ %s → s3://%s/%s", result.OriginalFile, manifestBucket, metaKey)
		processed++
		metadataFiles = append(metadataFiles, metaKey)
	}

	log.Printf("Done: %d processed, %d skipped", processed, skipped)
	return &OutputResponse{
		StatusCode:    200,
		Processed:     processed,
		Skipped:       skipped,
		MetadataFiles: metadataFiles,
	}, nil
}

func extractConverseText(out *bedrockruntime.ConverseOutput) string {
	if out == nil || out.Output == nil {
		return ""
	}
	msg, ok := out.Output.(*brtypes.ConverseOutputMemberMessage)
	if !ok {
		return ""
	}
	for _, block := range msg.Value.Content {
		if text, ok := block.(*brtypes.ContentBlockMemberText); ok {
			return text.Value
		}
	}
	return ""
}

func main() {
	lambda.Start(handler)
}
