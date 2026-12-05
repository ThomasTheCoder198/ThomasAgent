package repository

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// pgUniqueViolation is the SQLSTATE of a unique constraint failure.
const pgUniqueViolation = "23505"

// UserRepo stores users of the tenant in ctx.
type UserRepo interface {
	// CountAdmins counts platform admins only: members must never stop the owner bootstrap.
	CountAdmins(ctx context.Context) (int, error)
	// CreateUser inserts a platform admin, the only kind that has a password.
	CreateUser(ctx context.Context, email, passwordHash string) (model.User, error)
	// InsertMember inserts a password-less member; an empty googleSub leaves it unbound until the first Google sign-in.
	InsertMember(ctx context.Context, email, displayName, googleSub string) (model.User, error)
	// FindUserByEmail returns the user and the stored Argon2id password hash, which is empty for members.
	FindUserByEmail(ctx context.Context, email string) (model.User, string, error)
	// FindUserByGoogleSubAcrossTenants is the Google sign-in entry point: the verified sub, not a tenant, selects the user.
	FindUserByGoogleSubAcrossTenants(ctx context.Context, sub string) (model.User, bool, error)
	// BindGoogleSub gives a member with no Google account (never signed in, or cleared by a removal) the verified sub.
	// ErrConflict means the member already has one, or the sub belongs to another user.
	BindGoogleSub(ctx context.Context, userID uuid.UUID, sub string) error
}

type userRepo struct {
	db postgres.DBTX
}

// NewUserRepo works on a pool or on a transaction.
func NewUserRepo(db postgres.DBTX) UserRepo {
	return &userRepo{db: db}
}

func (r *userRepo) CountAdmins(ctx context.Context) (int, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	var count int
	if err = r.db.QueryRow(ctx, `SELECT count(*) FROM users WHERE tenant_id = $1 AND kind = $2`, tenantID, model.KindPlatformAdmin).Scan(&count); err != nil {
		return 0, fmt.Errorf("count admins: %w", err)
	}
	return count, nil
}

func (r *userRepo) CreateUser(ctx context.Context, email, passwordHash string) (model.User, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.User{}, err
	}
	user := model.User{Email: email, Kind: model.KindPlatformAdmin}
	err = r.db.QueryRow(ctx, `INSERT INTO users (tenant_id, email, password_hash, kind) VALUES ($3, $1, $2, $4)
		ON CONFLICT (tenant_id, email) DO NOTHING RETURNING id, display_name`,
		email, passwordHash, tenantID, model.KindPlatformAdmin).Scan(&user.ID, &user.DisplayName)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.User{}, errors.ErrConflict
	}
	if err != nil {
		return model.User{}, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}

func (r *userRepo) InsertMember(ctx context.Context, email, displayName, googleSub string) (model.User, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.User{}, err
	}
	user := model.User{Email: email, DisplayName: displayName, Kind: model.KindMember}
	var sub *string
	if googleSub != "" {
		sub = &googleSub
	}
	err = r.db.QueryRow(ctx, `INSERT INTO users (tenant_id, email, display_name, kind, google_sub) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING RETURNING id`,
		tenantID, email, displayName, model.KindMember, sub).Scan(&user.ID)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.User{}, errors.ErrConflict
	}
	if err != nil {
		return model.User{}, fmt.Errorf("insert member: %w", err)
	}
	user.GoogleSub = sub
	return user, nil
}

func (r *userRepo) FindUserByEmail(ctx context.Context, email string) (model.User, string, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.User{}, "", err
	}
	var user model.User
	var passwordHash *string
	err = r.db.QueryRow(ctx, `SELECT id, email, display_name, kind, google_sub, password_hash FROM users WHERE email = $1 AND tenant_id = $2`, email, tenantID).
		Scan(&user.ID, &user.Email, &user.DisplayName, &user.Kind, &user.GoogleSub, &passwordHash)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.User{}, "", errors.ErrNotFound
	}
	if err != nil {
		return model.User{}, "", fmt.Errorf("find user: %w", err)
	}
	if passwordHash == nil {
		return user, "", nil
	}
	return user, *passwordHash, nil
}

func (r *userRepo) FindUserByGoogleSubAcrossTenants(ctx context.Context, sub string) (model.User, bool, error) {
	var user model.User
	err := r.db.QueryRow(ctx, `SELECT id, email, display_name, kind, google_sub FROM users WHERE google_sub = $1`, sub).
		Scan(&user.ID, &user.Email, &user.DisplayName, &user.Kind, &user.GoogleSub)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.User{}, false, nil
	}
	if err != nil {
		return model.User{}, false, fmt.Errorf("find user by google sub: %w", err)
	}
	return user, true, nil
}

func (r *userRepo) BindGoogleSub(ctx context.Context, userID uuid.UUID, sub string) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `UPDATE users SET google_sub = $3 WHERE id = $1 AND tenant_id = $2 AND kind = $4 AND google_sub IS NULL`,
		userID, tenantID, sub, model.KindMember)
	var pgErr *pgconn.PgError
	if stderrors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
		return errors.ErrConflict
	}
	if err != nil {
		return fmt.Errorf("bind google sub: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrConflict
	}
	return nil
}
