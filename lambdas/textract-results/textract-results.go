package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/textract"
	texttypes "github.com/aws/aws-sdk-go-v2/service/textract/types"

	"github.com/Flgado/ai-knowledge-base-pipeline/shared"
)

type textractAPI interface {
	GetDocumentAnalysis(ctx context.Context, params *textract.GetDocumentAnalysisInput, optFns ...func(*textract.Options)) (*textract.GetDocumentAnalysisOutput, error)
}

type s3PutAPI interface {
	PutObject(ctx context.Context, params *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

// TextractResults fetches the results of a completed Textract job and stores
// the extracted text as a JSON file in S3 for downstream enrichment.
type TextractResults struct {
	textract     textractAPI
	s3           s3PutAPI
	outputBucket string
}

// NewTextractResults wires up the service with real AWS clients.
func NewTextractResults(cfg aws.Config, outputBucket string) *TextractResults {
	return &TextractResults{
		textract:     textract.NewFromConfig(cfg),
		s3:           s3.NewFromConfig(cfg),
		outputBucket: outputBucket,
	}
}

// InputEvent matches the Parameters set in the FetchTextractResults SFN state.
type InputEvent struct {
	JobID        string `json:"JobId"`
	Status       string `json:"Status"`
	OriginalFile string `json:"OriginalFile"`
}

// OutputResponse is returned to Step Functions as the state result.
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

func (s *TextractResults) Handler(ctx context.Context, event InputEvent) (*OutputResponse, error) {
	if event.JobID == "" {
		return nil, fmt.Errorf("JobId is required")
	}

	if event.Status != "SUCCEEDED" {
		return &OutputResponse{
			StatusCode:   200,
			JobID:        event.JobID,
			OriginalFile: event.OriginalFile,
			Message:      fmt.Sprintf("textract job did not succeed: %s", event.Status),
		}, nil
	}

	blocks, apiCalls, err := s.fetchAllBlocks(ctx, event.JobID)
	if err != nil {
		return nil, err
	}

	lines := extractTextLines(blocks)
	result := shared.TextractResult{
		JobID:              event.JobID,
		OriginalFile:       event.OriginalFile,
		PagesProcessed:     apiCalls,
		TotalBlocks:        len(blocks),
		TextLinesExtracted: len(lines),
		TextLines:          lines,
		FullText:           strings.Join(lines, "\n"),
	}

	s3Key, err := s.saveToS3(ctx, result)
	if err != nil {
		return nil, fmt.Errorf("save to S3: %w", err)
	}

	return &OutputResponse{
		StatusCode:         200,
		JobID:              event.JobID,
		OriginalFile:       event.OriginalFile,
		PagesProcessed:     apiCalls,
		TotalBlocks:        len(blocks),
		TextLinesExtracted: len(lines),
		S3OutputKey:        s3Key,
		Message:            "successfully fetched and saved Textract results",
	}, nil
}

// fetchAllBlocks paginates through the Textract GetDocumentAnalysis response.
// Returns all blocks and the number of API calls made (one per result page).
func (s *TextractResults) fetchAllBlocks(ctx context.Context, jobID string) ([]texttypes.Block, int, error) {
	var blocks []texttypes.Block
	var nextToken *string
	apiCalls := 0

	for {
		in := &textract.GetDocumentAnalysisInput{JobId: aws.String(jobID)}
		if nextToken != nil {
			in.NextToken = nextToken
		}

		out, err := s.textract.GetDocumentAnalysis(ctx, in)
		if err != nil {
			return nil, 0, fmt.Errorf("get document analysis: %w", err)
		}

		apiCalls++
		blocks = append(blocks, out.Blocks...)

		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}

	return blocks, apiCalls, nil
}

func (s *TextractResults) saveToS3(ctx context.Context, result shared.TextractResult) (string, error) {
	base := filepath.Base(result.OriginalFile)
	key := fmt.Sprintf("textract-results/%s.json", strings.TrimSuffix(base, filepath.Ext(base)))

	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal: %w", err)
	}

	_, err = s.s3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.outputBucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(data),
		ContentType: aws.String("application/json"),
	})
	if err != nil {
		return "", fmt.Errorf("put object: %w", err)
	}

	return key, nil
}

func extractTextLines(blocks []texttypes.Block) []string {
	var lines []string
	for _, b := range blocks {
		if b.BlockType == texttypes.BlockTypeLine && b.Text != nil && *b.Text != "" {
			lines = append(lines, *b.Text)
		}
	}
	return lines
}
