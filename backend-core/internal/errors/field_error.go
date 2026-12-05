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

	// FieldCodeNotSupportedForSource refuses a setting the tool's source kind cannot honour (M3b R14: no public MCP tools).
	FieldCodeNotSupportedForSource = "NOT_SUPPORTED_FOR_SOURCE"

	// FieldCodeForbidden marks a field the caller's role may not send at all (RBAC D11: a member's modelId and modelOverrides).
	FieldCodeForbidden = "FORBIDDEN"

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

// FieldForbidden answers FORBIDDEN for a request that names a field only the platform admin may set, in the same
// details shape as FieldError, so the client can tell which field was refused.
func FieldForbidden(field string) *AppError {
	return ErrForbidden.WithDetails(map[string]any{
		detailsKeyFields: []map[string]string{{fieldKeyName: field, fieldKeyCode: FieldCodeForbidden}},
	})
}

// FieldConflict reports a unique value that already exists, in the same details shape as FieldError.
func FieldConflict(field string) *AppError {
	return New(CodeConflict, WithDetails(map[string]any{
		detailsKeyFields: []map[string]string{{fieldKeyName: field, fieldKeyCode: FieldCodeTaken}},
	}))
}

// FieldErrors reports several fields at once, in the same details shape as FieldError. Each pair is {field, code}.
func FieldErrors(fields ...[2]string) *AppError {
	list := make([]map[string]string, 0, len(fields))
	for _, f := range fields {
		list = append(list, map[string]string{fieldKeyName: f[0], fieldKeyCode: f[1]})
	}
	return New(CodeValidationFailed, WithDetails(map[string]any{detailsKeyFields: list}))
}
