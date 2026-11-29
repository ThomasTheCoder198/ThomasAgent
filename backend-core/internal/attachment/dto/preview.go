package dto

import "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"

type PreviewResponse struct {
	Mode      model.Mode `json:"mode"`
	Markdown  *string    `json:"markdown"`
	PageCount *int       `json:"pageCount"`
	Truncated bool       `json:"truncated"`
}

func NewPreviewResponse(p model.Preview) PreviewResponse {
	return PreviewResponse{Mode: p.Mode, Markdown: p.Markdown, PageCount: p.PageCount, Truncated: p.Truncated}
}
