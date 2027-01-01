package user

import (
	"context"
	"sort"
	"sync"
	"time"
)

type MemoryStore struct {
	mu     sync.RWMutex
	users  map[string]User
	groups map[string]map[string]struct{}
}

// NewMemoryStore は空のメモリ実装を作る。initialAdmin が空でなければ admin として入れる。
// 初期 admin はグループに所属しない。
func NewMemoryStore(initialAdmin string) *MemoryStore {
	s := &MemoryStore{
		users:  make(map[string]User),
		groups: make(map[string]map[string]struct{}),
	}
	if email := NormalizeEmail(initialAdmin); email != "" {
		now := time.Now().UTC()
		s.users[email] = User{Email: email, Role: RoleAdmin, CreatedAt: now, UpdatedAt: now}
	}
	return s
}

// sortedGroups は、email の所属グループを並べたスライスを返す。呼び出し側でロックを取ること。
func (s *MemoryStore) sortedGroups(email string) []string {
	out := make([]string, 0, len(s.groups[email]))
	for g := range s.groups[email] {
		out = append(out, g)
	}
	sort.Strings(out)
	return out
}

func (s *MemoryStore) Get(_ context.Context, email string) (User, error) {
	email = NormalizeEmail(email)
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[email]
	if !ok {
		return User{}, ErrNotFound
	}
	u.Groups = s.sortedGroups(email)
	return u, nil
}

func (s *MemoryStore) List(_ context.Context) ([]User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, 0, len(s.users))
	for email, u := range s.users {
		u.Groups = s.sortedGroups(email)
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

func (s *MemoryStore) Upsert(_ context.Context, email string, role Role) error {
	email = NormalizeEmail(email)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[email]
	if !ok {
		u = User{Email: email, CreatedAt: now}
	}
	u.Role = role
	u.UpdatedAt = now
	s.users[email] = u
	return nil
}

func (s *MemoryStore) Delete(_ context.Context, email string) error {
	email = NormalizeEmail(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[email]; !ok {
		return ErrNotFound
	}
	delete(s.users, email)
	// user_groups は ON DELETE CASCADE なので、所属も一緒に消える。
	delete(s.groups, email)
	return nil
}

func (s *MemoryStore) CountAdmins(_ context.Context) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, u := range s.users {
		if u.Role == RoleAdmin {
			n++
		}
	}
	return n, nil
}

func (s *MemoryStore) AddToGroup(_ context.Context, email, group string) error {
	email = NormalizeEmail(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[email]; !ok {
		return ErrNotFound
	}
	if s.groups[email] == nil {
		s.groups[email] = make(map[string]struct{})
	}
	s.groups[email][group] = struct{}{}
	return nil
}

func (s *MemoryStore) RemoveFromGroup(_ context.Context, email, group string) error {
	email = NormalizeEmail(email)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.groups[email][group]; !ok {
		return ErrNotFound
	}
	delete(s.groups[email], group)
	return nil
}

func (s *MemoryStore) IsMember(_ context.Context, email, group string) (bool, error) {
	email = NormalizeEmail(email)
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.groups[email][group]
	return ok, nil
}
