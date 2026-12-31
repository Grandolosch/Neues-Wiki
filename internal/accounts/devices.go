package accounts

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const maxDevices = 20

// Device ist ein Programm, das mit einem eigenen Schlüssel im Namen eines
// Kontos arbeitet.
type Device struct {
	ID      int64
	Name    string
	Created time.Time
	Used    *time.Time
}

// Devices nennt die Geräte eines Kontos, das neueste zuerst.
func (s *Service) Devices(ctx context.Context, user int64) ([]Device, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, created, used FROM devices WHERE user_id = $1 ORDER BY id DESC`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Device])
}

// AddDevice legt ein Gerät an. Der Schlüssel lässt sich später nicht mehr
// anzeigen.
func (s *Service) AddDevice(ctx context.Context, user int64, name string) (secret string, err error) {
	if name, err = checkName("Der Name", name); err != nil {
		return "", err
	}
	secret, hash := newSecret()
	err = s.locked(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM devices WHERE user_id = $1`, user).Scan(&n); err != nil {
			return err
		}
		if n >= maxDevices {
			return Problem("Mehr als 20 Geräte sind nicht möglich. Entferne zuerst eines, das du nicht mehr brauchst.")
		}
		_, err := tx.Exec(ctx, `INSERT INTO devices (user_id, name, hash) VALUES ($1, $2, $3)`, user, name, hash)
		return err
	})
	return secret, err
}

// DropDevice entwertet den Schlüssel eines eigenen Geräts.
func (s *Service) DropDevice(ctx context.Context, user, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM devices WHERE user_id = $1 AND id = $2`, user, id)
	return err
}

// LookupDevice sucht das Konto zu einem Geräteschlüssel. Gilt er nicht, kommt
// nil zurück.
func (s *Service) LookupDevice(ctx context.Context, secret string) (*Session, error) {
	if len(secret) != 43 {
		return nil, nil
	}
	hash := secretHash(secret)
	a := &Session{}
	var stale bool
	err := s.pool.QueryRow(ctx, `SELECT `+userColumns+`, coalesce(d.used < now() - interval '1 hour', true)
		FROM devices d JOIN users u ON u.id = d.user_id WHERE d.hash = $1`, hash).Scan(append(a.fields(), &stale)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if a.MustConfirm && !a.Confirmed && s.Settings().Confirm {
		return nil, nil
	}
	if stale {
		_, err = s.pool.Exec(ctx, `UPDATE devices SET used = now() WHERE hash = $1`, hash)
	}
	return a, err
}
