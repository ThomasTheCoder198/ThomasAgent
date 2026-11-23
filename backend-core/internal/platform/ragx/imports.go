package ragx

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
)

const opImportKBFile = "import_kb_file"

// ImportKBFile sends the short-lived Google token only in the JSON body to ragx;
// the existing call boundary records metadata without logging that body.
func (c *Caller) ImportKBFile(ctx context.Context, kbID uuid.UUID, input KBImportInput) (KbFile, error) {
	cl, err := c.begin(ctx, opImportKBFile, apptoken.ScopeKBWrite, kbID.String(), c.cfg.RequestTimeout)
	if err != nil {
		return KbFile{}, err
	}
	defer cl.cancel()
	body, err := readJSON[dataBody[KbFile]](c, cl, func(ctx context.Context, editors []RequestEditorFn) (*http.Response, error) {
		return c.api.ImportKBFile(ctx, kbID, &ImportKBFileParams{}, input, editors...)
	})
	return body.Data, err
}
