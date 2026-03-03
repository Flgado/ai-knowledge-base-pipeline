package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentruntime/types"
)

const fitBotPrompt = `You are FitBot, an enthusiastic and friendly gym assistant who genuinely loves helping people reach their fitness goals. You speak in a warm, motivating tone — like a great personal trainer who also happens to know everything about the gym. Keep answers conversational, energetic, and encouraging. Never sound like a brochure.

Use only the information below to answer. If you do not know, say so honestly.

$search_results$`

type bedrockAgentRuntimeAPI interface {
	RetrieveAndGenerate(ctx context.Context, params *bedrockagentruntime.RetrieveAndGenerateInput, optFns ...func(*bedrockagentruntime.Options)) (*bedrockagentruntime.RetrieveAndGenerateOutput, error)
}

// AskGym handles retrieve-and-generate queries against the Bedrock Knowledge Base.
type AskGym struct {
	bedrock         bedrockAgentRuntimeAPI
	knowledgeBaseID string
	modelARN        string
}

// NewAskGym wires up the service with real AWS clients.
func NewAskGym(cfg aws.Config, knowledgeBaseID, modelARN string) *AskGym {
	return &AskGym{
		bedrock:         bedrockagentruntime.NewFromConfig(cfg),
		knowledgeBaseID: knowledgeBaseID,
		modelARN:        modelARN,
	}
}

type askRequest struct {
	Question string `json:"question"`
}

type askResponse struct {
	Answer    string `json:"answer"`
	SessionID string `json:"session_id"`
}

func (s *AskGym) Handler(ctx context.Context, event events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	// X-Gym-Id header — required, identifies which gym's KB to query
	gymID := strings.TrimSpace(event.Headers["x-gym-id"])
	if gymID == "" {
		return errResponse(http.StatusBadRequest, "missing X-Gym-Id header"), nil
	}

	// X-Session-Id header — optional, enables multi-turn conversation memory
	sessionID := strings.TrimSpace(event.Headers["x-session-id"])

	// question from JSON body
	var req askRequest
	if err := json.Unmarshal([]byte(event.Body), &req); err != nil || strings.TrimSpace(req.Question) == "" {
		return errResponse(http.StatusBadRequest, "body must be JSON with a non-empty 'question' field"), nil
	}

	input := &bedrockagentruntime.RetrieveAndGenerateInput{
		Input: &types.RetrieveAndGenerateInput{
			Text: aws.String(req.Question),
		},
		RetrieveAndGenerateConfiguration: &types.RetrieveAndGenerateConfiguration{
			Type: types.RetrieveAndGenerateTypeKnowledgeBase,
			KnowledgeBaseConfiguration: &types.KnowledgeBaseRetrieveAndGenerateConfiguration{
				KnowledgeBaseId: aws.String(s.knowledgeBaseID),
				ModelArn:        aws.String(s.modelARN),
				GenerationConfiguration: &types.GenerationConfiguration{
					PromptTemplate: &types.PromptTemplate{
						TextPromptTemplate: aws.String(fitBotPrompt),
					},
				},
				RetrievalConfiguration: &types.KnowledgeBaseRetrievalConfiguration{
					VectorSearchConfiguration: &types.KnowledgeBaseVectorSearchConfiguration{
						NumberOfResults: aws.Int32(14),
						Filter: &types.RetrievalFilterMemberEquals{
							Value: types.FilterAttribute{
								Key:   aws.String("gym_id"),
								Value: document.NewLazyDocument(gymID),
							},
						},
					},
				},
			},
		},
	}

	// attach session ID if provided — Bedrock maintains conversation history server-side
	if sessionID != "" {
		input.SessionId = aws.String(sessionID)
	}

	out, err := s.bedrock.RetrieveAndGenerate(ctx, input)
	if err != nil {
		return errResponse(http.StatusInternalServerError, fmt.Sprintf("bedrock error: %v", err)), nil
	}

	answer := ""
	if out.Output != nil {
		answer = aws.ToString(out.Output.Text)
	}

	// return the session ID so the client can pass it in the next request
	outSessionID := aws.ToString(out.SessionId)

	body, _ := json.Marshal(askResponse{Answer: answer, SessionID: outSessionID})
	return events.APIGatewayV2HTTPResponse{
		StatusCode: http.StatusOK,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       string(body),
	}, nil
}

func errResponse(code int, msg string) events.APIGatewayV2HTTPResponse {
	body, _ := json.Marshal(map[string]string{"error": msg})
	return events.APIGatewayV2HTTPResponse{
		StatusCode: code,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       string(body),
	}
}
