package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"traceable-commerce/services/api/internal/user"
)

type UserRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

func (r *UserRepository) GetByID(ctx context.Context, id string) (_ user.User, err error) {
	ctx, span := startSpan(ctx, "repository.user.get", "user")
	defer func() { endSpan(span, err) }()

	var u user.User
	err = r.pool.QueryRow(ctx,
		`SELECT id, name, email, points FROM users WHERE id = $1`, id,
	).Scan(&u.ID, &u.Name, &u.Email, &u.Points)
	if errors.Is(err, pgx.ErrNoRows) {
		return user.User{}, user.ErrNotFound
	}
	if err != nil {
		return user.User{}, fmt.Errorf("user: get user: %w", err)
	}
	return u, nil
}

func (r *UserRepository) List(ctx context.Context) (_ []user.User, err error) {
	ctx, span := startSpan(ctx, "repository.users.list", "user")
	defer func() { endSpan(span, err) }()

	rows, err := r.pool.Query(ctx,
		`SELECT id, name, email, points FROM users ORDER BY name`,
	)
	if err != nil {
		return nil, fmt.Errorf("user: list users: %w", err)
	}
	defer rows.Close()

	var users []user.User
	for rows.Next() {
		var u user.User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Points); err != nil {
			return nil, fmt.Errorf("user: scan user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("user: iterate users: %w", err)
	}
	return users, nil
}
