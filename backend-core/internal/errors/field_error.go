package errors

const (
	FieldCodeRequired = "REQUIRED"
	FieldCodeInvalid  = "INVALID"
	FieldCodeTaken    = "TAKEN"

	// Custom App manifest and tool settings (M3a).
	FieldCodeNotClosed           = "NOT_CLOSED"
	FieldCodeRemoteRef           = "REMOTE_REF"
	FieldCodeScopeKey            = "SCOPE_KEY"
	FieldCodeTooDeep             = "TOO_DEEP"
	FieldCodeTooLarge            = "TOO_LARGE"
	FieldCodeDuplicate           = "DUPLICATE"
	FieldCodeURLNotAllowed       = "URL_NOT_ALLOWED"
	FieldCodeNotPublicInManifest = "NOT_PUBLIC_IN_MANIFEST"
	FieldCodeTooManyTools        = "TOO_MANY_TOOLS"
	FieldCodeApprovalMissing     = "APPROVAL_MISSING"

	detailsKeyFields = "fields"
	fieldKeyName     = "field"
	fieldKeyCode     = "code"
)

// FieldError describes a field without echoing its submitted value, which may be a secret.
func FieldError(field, code string) *AppError {
	return New(CodeValidationFailed, WithDetails(map[string]any{
		detailsKeyFields: []map[string]string{{fieldKeyName: field, fieldKeyCode: code}},
	}))
}

// FieldConflict reports a unique value that already exists, in the same details shape as FieldError.
func FieldConflict(field string) *AppError {
	return New(CodeConflict, WithDetails(map[string]any{
		detailsKeyFields: []map[string]string{{fieldKeyName: field, fieldKeyCode: FieldCodeTaken}},
	}))
}
