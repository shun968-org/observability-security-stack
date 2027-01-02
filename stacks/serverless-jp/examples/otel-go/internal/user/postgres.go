package user

import (
	"context"
	"errors"

	"github.com/awslabs/aurora-dsql-connectors/go/pgx/occretry"
	"github.com/jackc/pgx/v5"
)

// pgUserStore は UserStore の Aurora DSQL(PostgreSQL 互換)実装。
// DSQL は外部キーとトリガーを使えないため、所属の削除は Delete で行い、
// updated_at は UPDATE の文で now() を入れる。
// DSQL は楽観的同時実行制御なので、競合(SQLSTATE 40001)は occretry が再試行する。
// 読んでから書く操作は、読み直しも含めてやり直せるようトランザクションにまとめる。
type pgUserStore struct {
	pool occretry.DB
}

func (s *pgUserStore) Get(ctx context.Context, email string) (User, error) {
	email = NormalizeEmail(email)
	var u User
	var role string
	err := s.pool.QueryRow(ctx,
		`SELECT email, role, created_at, updated_at FROM app.users WHERE email = $1`, email,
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
		`SELECT group_name FROM app.user_groups WHERE email = $1 ORDER BY group_name`, email)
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
		`SELECT email, role, created_at, updated_at FROM app.users ORDER BY email`)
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
		`SELECT email, group_name FROM app.user_groups ORDER BY email, group_name`)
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

// Upsert は、email のユーザがいればロールを変え、なければ登録する。
func (s *pgUserStore) Upsert(ctx context.Context, email string, role Role) error {
	email = NormalizeEmail(email)
	return s.pool.WithTransaction(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE app.users SET role = $2, updated_at = now() WHERE email = $1`,
			email, string(role))
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO app.users (email, role) VALUES ($1, $2)`, email, string(role))
		return err
	})
}

// Delete はユーザと所属を 1 つのトランザクションで消す。DSQL には ON DELETE CASCADE がない。
func (s *pgUserStore) Delete(ctx context.Context, email string) error {
	email = NormalizeEmail(email)
	return s.pool.WithTransaction(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM app.users WHERE email = $1`, email)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		_, err = tx.Exec(ctx, `DELETE FROM app.user_groups WHERE email = $1`, email)
		return err
	})
}

func (s *pgUserStore) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM app.users WHERE role = 'admin'`).Scan(&n)
	return n, err
}

func (s *pgUserStore) AddToGroup(ctx context.Context, email, group string) error {
	email = NormalizeEmail(email)
	return s.pool.WithTransaction(ctx, func(tx pgx.Tx) error {
		var exists, member bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM app.users WHERE email = $1),
			        EXISTS (SELECT 1 FROM app.user_groups WHERE email = $1 AND group_name = $2)`,
			email, group).Scan(&exists, &member); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		if member {
			return nil
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO app.user_groups (email, group_name) VALUES ($1, $2)`, email, group)
		return err
	})
}

func (s *pgUserStore) RemoveFromGroup(ctx context.Context, email, group string) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM app.user_groups WHERE email = $1 AND group_name = $2`,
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
		`SELECT EXISTS (SELECT 1 FROM app.user_groups WHERE email = $1 AND group_name = $2)`,
		NormalizeEmail(email), group).Scan(&ok)
	return ok, err
}
