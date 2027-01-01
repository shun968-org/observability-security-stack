package user

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgUserStore は UserStore の Postgres 実装。
type pgUserStore struct {
	pool *pgxpool.Pool
}

func (s *pgUserStore) Get(ctx context.Context, email string) (User, error) {
	email = NormalizeEmail(email)
	var u User
	var role string
	err := s.pool.QueryRow(ctx,
		`SELECT email, role, created_at, updated_at FROM users WHERE email = $1`, email,
	).Scan(&u.Email, &role, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.Role = Role(role)
	u.Groups, err = s.groupsOf(ctx, email)
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// groupsOf は、email の所属グループを並べて返す。
func (s *pgUserStore) groupsOf(ctx context.Context, email string) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT group_name FROM user_groups WHERE email = $1 ORDER BY group_name`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *pgUserStore) List(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT email, role, created_at, updated_at FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	index := map[string]int{}
	for rows.Next() {
		var u User
		var role string
		if err := rows.Scan(&u.Email, &role, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Role = Role(role)
		u.Groups = []string{}
		index[u.Email] = len(out)
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	groupRows, err := s.pool.Query(ctx,
		`SELECT email, group_name FROM user_groups ORDER BY email, group_name`)
	if err != nil {
		return nil, err
	}
	defer groupRows.Close()
	for groupRows.Next() {
		var email, g string
		if err := groupRows.Scan(&email, &g); err != nil {
			return nil, err
		}
		if i, ok := index[email]; ok {
			out[i].Groups = append(out[i].Groups, g)
		}
	}
	return out, groupRows.Err()
}

func (s *pgUserStore) Upsert(ctx context.Context, email string, role Role) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO users (email, role) VALUES ($1, $2)
		 ON CONFLICT (email) DO UPDATE SET role = EXCLUDED.role, updated_at = now()`,
		NormalizeEmail(email), string(role))
	return err
}

func (s *pgUserStore) Delete(ctx context.Context, email string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, NormalizeEmail(email))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *pgUserStore) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 'admin'`).Scan(&n)
	return n, err
}

func (s *pgUserStore) AddToGroup(ctx context.Context, email, group string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO user_groups (email, group_name) VALUES ($1, $2)
		 ON CONFLICT (email, group_name) DO NOTHING`,
		NormalizeEmail(email), group)
	return err
}

func (s *pgUserStore) RemoveFromGroup(ctx context.Context, email, group string) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM user_groups WHERE email = $1 AND group_name = $2`,
		NormalizeEmail(email), group)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *pgUserStore) IsMember(ctx context.Context, email, group string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM user_groups WHERE email = $1 AND group_name = $2)`,
		NormalizeEmail(email), group).Scan(&ok)
	return ok, err
}
