package errors

import (
	stderrors "errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNew_UsesCatalogStatusAndMessage(t *testing.T) {
	e := New(CodeNotFound)
	require.Equal(t, http.StatusNotFound, e.HTTPStatus())
	require.Equal(t, "Không tìm thấy tài nguyên.", e.LocalizedMessage(LangVI))
	require.Equal(t, "The resource was not found.", e.LocalizedMessage(LangEN))
}

func TestAppError_CustomMessageOverridesCatalog(t *testing.T) {
	e := New(CodeNotFound, WithMessage("Không tìm thấy KB"))
	require.Equal(t, "Không tìm thấy KB", e.LocalizedMessage(LangEN))
}

func TestToAppError_WrapsUnknownErrorsAsInternal(t *testing.T) {
	cause := stderrors.New("db exploded")
	e := ToAppError(cause)
	require.Equal(t, CodeInternalError, e.Code)
	require.ErrorIs(t, e, cause)
}

func TestNormalizePreservesNilErrorInterface(t *testing.T) {
	returned := Normalize(nil)
	require.NoError(t, returned)
	require.ErrorIs(t, Normalize(stderrors.New("database failed")), ErrInternalError)
}

func TestToAppError_FindsWrappedAppError(t *testing.T) {
	inner := New(CodeConflict)
	e := ToAppError(fmt.Errorf("save: %w", inner))
	require.Same(t, inner, e)
}

func TestAppError_UnknownCodeFallsBackToInternalHTTPStatus(t *testing.T) {
	e := New(Code("NOT_IN_CATALOG"))
	require.Equal(t, http.StatusInternalServerError, e.HTTPStatus())
}

func TestLangFromHeader_SelectsLanguage(t *testing.T) {
	require.Equal(t, LangEN, LangFromHeader("en-US,en;q=0.9"))
	require.Equal(t, LangVI, LangFromHeader("vi-VN"))
	require.Equal(t, LangVI, LangFromHeader(""))
}

func TestCodeFromErrorText(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		want Code
	}{
		"bare code":                    {string(CodeKbFileNotFound), CodeKbFileNotFound},
		"code with a cause":            {string(CodeRagxUnavailable) + ": ragx answered 503", CodeRagxUnavailable},
		"an AppError's own text":       {New(CodeDeadLetterNotFound, WithCause(stderrors.New("x"))).Error(), CodeDeadLetterNotFound},
		"internal error stays":         {string(CodeInternalError) + ": boom", CodeInternalError},
		"a code that is not cataloged": {"MADE_UP_CODE: boom", CodeInternalError},
		"free text":                    {"context deadline exceeded", CodeInternalError},
		"free text with a colon":       {"dial tcp 10.0.0.1:5432: connection refused", CodeInternalError},
		"empty":                        {"", CodeInternalError},
	} {
		t.Run(name, func(t *testing.T) { require.Equal(t, tc.want, CodeFromErrorText(tc.text)) })
	}
}
