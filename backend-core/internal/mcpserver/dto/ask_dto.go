package dto

// AskInput is the argument object of the ask_agent tool. mcp.AddTool derives the tool's inputSchema from it, so the
// tags are the contract callers read; the schema is closed (go-sdk infers additionalProperties:false for a struct).
type AskInput struct {
	Question       string `json:"question" jsonschema:"The question to put to the Agent, in the language the answer should come in."`
	ConversationID string `json:"conversationId,omitempty" jsonschema:"The conversationId of an earlier answer, to continue that conversation. Omit it to start a new one."`
	Lang           string `json:"lang,omitempty" jsonschema:"Language of the status labels, vi or en. The answer follows the language of the question."`
}

// AskOutput is the structured result of ask_agent; its schema is the tool's outputSchema.
type AskOutput struct {
	Answer         string      `json:"answer" jsonschema:"The Agent's answer; [n] marks cite the entries of sources."`
	Sources        []AskSource `json:"sources" jsonschema:"The documents the answer cites."`
	ConversationID string      `json:"conversationId" jsonschema:"Send this back as conversationId to continue the conversation."`
	FlaggedClaims  int         `json:"flaggedClaims" jsonschema:"How many statements the citation check found unsupported by the sources."`
	RequestID      string      `json:"requestId" jsonschema:"Quote this when reporting a problem."`
}

// AskSource is all a caller learns about a cited document: its number in the answer, its title and its page. No
// excerpt, block, file or knowledge-base identifier leaves core.
type AskSource struct {
	N     int    `json:"n" jsonschema:"The number the answer cites as [n]."`
	Title string `json:"title" jsonschema:"The document's name."`
	Page  *int   `json:"page" jsonschema:"The page the passage is on; null when the document has no pages."`
}
