package shared

// TextractResult is the JSON written to S3 by the textract-results Lambda
// and consumed by the enrich-documents Lambda.
type TextractResult struct {
	JobID              string   `json:"jobId"`
	OriginalFile       string   `json:"originalFile"`
	PagesProcessed     int      `json:"pagesProcessed"`
	TotalBlocks        int      `json:"totalBlocks"`
	TextLinesExtracted int      `json:"textLinesExtracted"`
	TextLines          []string `json:"textLines"`
	FullText           string   `json:"fullText"`
}

// KBMetadata is the .metadata.json format expected by Bedrock Knowledge Base
// alongside every document stored in S3.
type KBMetadata struct {
	MetadataAttributes map[string]interface{} `json:"metadataAttributes"`
}
