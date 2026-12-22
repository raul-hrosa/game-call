package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	// ErrRoomNotFound: não existe sala com o slug pedido.
	ErrRoomNotFound = errors.New("sala não encontrada")
	// ErrRoomExists: já existe sala com o slug pedido.
	ErrRoomExists = errors.New("já existe uma sala com esse endereço")
)

// Room é uma sala criada pelo administrador.
type Room struct {
	Slug            string
	Name            string
	MaxParticipants int // 0 = sem limite
	Open            bool
	CreatedAt       time.Time
	ActiveSessions  int // sessões abertas; só preenchido por ListRooms

	passwordHash string
}

// CheckPassword diz se pw é a senha da sala.
func (r Room) CheckPassword(pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(r.passwordHash), []byte(pw)) == nil
}

// dummyHash serve para gastar o mesmo tempo quando a sala não existe.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy"), bcrypt.DefaultCost)

// BurnPasswordCheck gasta o tempo de uma conferência de senha. Quem consulta
// uma sala inexistente a chama para não revelar, pelo tempo, quais salas existem.
func BurnPasswordCheck(pw string) { _ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw)) }

// RoomUpdate lista o que mudar numa sala; campo nulo não muda.
type RoomUpdate struct {
	Name            *string
	Password        *string
	MaxParticipants *int
	Open            *bool
}

const roomColumns = `slug, name, password_hash, max_participants, open, created_at`

func scanRoom(row scanner) (Room, error) {
	var (
		r       Room
		open    int
		created int64
	)
	if err := row.Scan(&r.Slug, &r.Name, &r.passwordHash, &r.MaxParticipants, &open, &created); err != nil {
		return Room{}, err
	}
	r.Open = open != 0
	r.CreatedAt = time.UnixMilli(created)
	return r, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CreateRoom cria uma sala aberta. Devolve ErrRoomExists se o slug já existe.
func (s *Store) CreateRoom(ctx context.Context, slug, name, password string, maxParticipants int) (Room, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return Room{}, err
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO rooms (slug, name, password_hash, max_participants, open, created_at)
		VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT(slug) DO NOTHING`,
		slug, name, string(hash), maxParticipants, time.Now().UnixMilli())
	if err != nil {
		return Room{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Room{}, err
	} else if n == 0 {
		return Room{}, ErrRoomExists
	}
	return s.GetRoom(ctx, slug)
}

// EnsureRoom cria a sala se ainda não existir (não altera uma existente).
func (s *Store) EnsureRoom(ctx context.Context, slug, name, password string) error {
	_, err := s.CreateRoom(ctx, slug, name, password, 0)
	if errors.Is(err, ErrRoomExists) {
		return nil
	}
	return err
}

// GetRoom devolve a sala, ou ErrRoomNotFound.
func (s *Store) GetRoom(ctx context.Context, slug string) (Room, error) {
	r, err := scanRoom(s.db.QueryRowContext(ctx, `SELECT `+roomColumns+` FROM rooms WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return Room{}, ErrRoomNotFound
	}
	return r, err
}

// ListRooms devolve todas as salas, da mais nova para a mais antiga, com o
// número de sessões abertas de cada uma.
func (s *Store) ListRooms(ctx context.Context) ([]Room, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+roomColumns+`,
		  (SELECT count(*) FROM sessions x WHERE x.room = rooms.slug AND x.left_at IS NULL)
		FROM rooms ORDER BY created_at DESC, slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Room
	for rows.Next() {
		var (
			r       Room
			open    int
			created int64
		)
		if err := rows.Scan(&r.Slug, &r.Name, &r.passwordHash, &r.MaxParticipants, &open, &created, &r.ActiveSessions); err != nil {
			return nil, err
		}
		r.Open = open != 0
		r.CreatedAt = time.UnixMilli(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// RoomSlugs devolve o slug de todas as salas.
func (s *Store) RoomSlugs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug FROM rooms ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		out = append(out, slug)
	}
	return out, rows.Err()
}

// RoomExists diz se há sala com o slug.
func (s *Store) RoomExists(ctx context.Context, slug string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM rooms WHERE slug = ?`, slug).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// UpdateRoom aplica u e devolve a sala atualizada, ou ErrRoomNotFound.
func (s *Store) UpdateRoom(ctx context.Context, slug string, u RoomUpdate) (Room, error) {
	var hash *string
	if u.Password != nil {
		h, err := bcrypt.GenerateFromPassword([]byte(*u.Password), bcrypt.DefaultCost)
		if err != nil {
			return Room{}, err
		}
		hs := string(h)
		hash = &hs
	}
	var open *int
	if u.Open != nil {
		v := boolInt(*u.Open)
		open = &v
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE rooms SET
		  name = COALESCE(?, name),
		  password_hash = COALESCE(?, password_hash),
		  max_participants = COALESCE(?, max_participants),
		  open = COALESCE(?, open)
		WHERE slug = ?`, u.Name, hash, u.MaxParticipants, open, slug)
	if err != nil {
		return Room{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Room{}, err
	} else if n == 0 {
		return Room{}, ErrRoomNotFound
	}
	return s.GetRoom(ctx, slug)
}

// DeleteRoom apaga a sala e o chat dela (o histórico das sessões fica). ErrRoomNotFound se não existe.
func (s *Store) DeleteRoom(ctx context.Context, slug string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rooms WHERE slug = ?`, slug)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrRoomNotFound
	}
	// o chat da sala apagada vai junto (o histórico das sessões fica)
	_, err = s.db.ExecContext(ctx, `DELETE FROM chat_messages WHERE room = ?`, slug)
	return err
}
