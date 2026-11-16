package ragx

import (
	"context"
	"net/http"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const opDeleteOrg = "delete_org"

// DeleteOrg succeeds only after ragx has completed its purge. A 202 asks the durable job to retry.
func (c *Caller) DeleteOrg(ctx context.Context) error {
	id, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	cl, err := c.begin(ctx, opDeleteOrg, apptoken.ScopeOrgProvision, "", c.cfg.RequestTimeout)
	if err != nil {
		return err
	}
	defer cl.cancel()
	res, err := c.api.DeleteOrg(cl.ctx, id, nil, cl.editors...)
	if err == nil && res.StatusCode == http.StatusNotFound {
		defer res.Body.Close()
		c.logCall(cl, res.StatusCode, "", nil)
		return nil
	}
	if err := c.check(cl, res, err); err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusAccepted {
		return errors.ErrRagxUnavailable
	}
	return nil
}
