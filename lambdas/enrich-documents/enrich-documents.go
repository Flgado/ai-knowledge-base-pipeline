package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	brtypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/Flgado/ai-knowledge-base-pipeline/shared"
)

type s3API interface {
	ListObjectsV2(ctx context.Context, params *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	GetObject(ctx context.Context, params *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

type bedrockConverseAPI interface {
	Converse(ctx context.Context, params *bedrockruntime.ConverseInput, optFns ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
}

// EnrichDocuments reads Textract output from S3, calls Nova Pro to extract
// structured metadata, and writes .metadata.json files for Bedrock KB ingestion.
type EnrichDocuments struct {
	s3             s3API
	bedrock        bedrockConverseAPI
	textractBucket string
	manifestBucket string
	modelID        string
}

// NewEnrichDocuments wires up the service with real AWS clients.
func NewEnrichDocuments(cfg aws.Config, textractBucket, manifestBucket, modelID string) *EnrichDocuments {
	return &EnrichDocuments{
		s3:             s3.NewFromConfig(cfg),
		bedrock:        bedrockruntime.NewFromConfig(cfg),
		textractBucket: textractBucket,
		manifestBucket: manifestBucket,
		modelID:        modelID,
	}
}

// InputEvent is ignored — the Lambda reads directly from S3.
type InputEvent = interface{}

// OutputResponse is returned to Step Functions as the state result.
type OutputResponse struct {
	StatusCode    int      `json:"statusCode"`
	Processed     int      `json:"processed"`
	Skipped       int      `json:"skipped"`
	MetadataFiles []string `json:"metadataFiles"`
}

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

func (s *EnrichDocuments) Handler(ctx context.Context, _ InputEvent) (*OutputResponse, error) {
	listOut, err := s.s3.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.textractBucket),
		Prefix: aws.String("textract-results/"),
	})
	if err != nil {
		return nil, fmt.Errorf("list textract results: %w", err)
	}
	if len(listOut.Contents) == 0 {
		return nil, fmt.Errorf("no textract results found in s3://%s/textract-results/", s.textractBucket)
	}

	var processed, skipped int
	var metadataFiles []string

	for _, obj := range listOut.Contents {
		if strings.HasSuffix(*obj.Key, "/") {
			continue
		}

		metaKey, err := s.processOne(ctx, *obj.Key)
		if err != nil {
			skipped++
			continue
		}
		processed++
		metadataFiles = append(metadataFiles, metaKey)
	}

	return &OutputResponse{
		StatusCode:    200,
		Processed:     processed,
		Skipped:       skipped,
		MetadataFiles: metadataFiles,
	}, nil
}

func (s *EnrichDocuments) processOne(ctx context.Context, s3Key string) (string, error) {
	getOut, err := s.s3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.textractBucket),
		Key:    aws.String(s3Key),
	})
	if err != nil {
		return "", fmt.Errorf("get %s: %w", s3Key, err)
	}
	defer getOut.Body.Close()

	var result shared.TextractResult
	if err := json.NewDecoder(getOut.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("parse %s: %w", s3Key, err)
	}

	if result.FullText == "" {
		return "", fmt.Errorf("no text in %s", result.OriginalFile)
	}

	novaMetadata, err := s.callNovaPro(ctx, result.FullText)
	if err != nil {
		return "", err
	}

	meta := s.buildMetadata(result.OriginalFile, novaMetadata)

	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal metadata: %w", err)
	}

	metaKey := result.OriginalFile + ".metadata.json"
	_, err = s.s3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.manifestBucket),
		Key:         aws.String(metaKey),
		Body:        strings.NewReader(string(metaBytes)),
		ContentType: aws.String("application/json"),
	})
	if err != nil {
		return "", fmt.Errorf("put metadata %s: %w", metaKey, err)
	}

	return metaKey, nil
}

func (s *EnrichDocuments) callNovaPro(ctx context.Context, text string) (map[string]interface{}, error) {
	prompt := fmt.Sprintf(promptTemplate, text)

	out, err := s.bedrock.Converse(ctx, &bedrockruntime.ConverseInput{
		ModelId: aws.String(s.modelID),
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
		return nil, fmt.Errorf("converse: %w", err)
	}

	raw := extractConverseText(out)
	if raw == "" {
		return nil, fmt.Errorf("empty model response")
	}

	var result map[string]interface{}
	if err := json.Unmarshal([]byte(stripJSONFences(raw)), &result); err != nil {
		return nil, fmt.Errorf("parse model json: %w", err)
	}

	return result, nil
}

// buildMetadata assembles the KB metadata attributes from the Nova Pro output.
// gym_id is derived deterministically from the S3 path (docs/{gym_id}/file.pdf)
// so it is never trusted from the model.
func (s *EnrichDocuments) buildMetadata(originalFile string, nova map[string]interface{}) shared.KBMetadata {
	attrs := make(map[string]interface{})

	for _, k := range []string{"document_type", "location"} {
		if v, _ := nova[k].(string); v != "" {
			attrs[k] = v
		}
	}

	parts := strings.Split(originalFile, "/")
	if len(parts) >= 3 {
		attrs["gym_id"] = parts[1]
	} else if v, _ := nova["gym_name"].(string); v != "" {
		attrs["gym_id"] = v
	}
	attrs["source_file"] = originalFile

	return shared.KBMetadata{MetadataAttributes: attrs}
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

func stripJSONFences(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, "{"); idx > 0 {
		s = s[idx:]
	}
	if idx := strings.LastIndex(s, "}"); idx >= 0 {
		s = s[:idx+1]
	}
	return s
}
