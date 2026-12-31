package stats

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Range ist ein Zeitraum in Tagen, der heute endet.
type Range struct{ From, To time.Time }

// Last liefert die letzten n Tage einschließlich heute.
func (s *Service) Last(n int) Range {
	now := s.now().In(s.loc)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return Range{to.AddDate(0, 0, 1-n), to}
}

// Day sind die Aufrufe eines Tages.
type Day struct {
	Day                                                      time.Time
	Views, SignedInViews, Visitors, SignedInVisitors         int64
	Requests, Bots, Errors, Loads, Typical, Slow, QuickShare int64
}

// AllViews zählt beide Gruppen zusammen.
func (d Day) AllViews() int64 { return d.Views + d.SignedInViews }

// AllVisitors zählt beide Gruppen zusammen.
func (d Day) AllVisitors() int64 { return d.Visitors + d.SignedInVisitors }

// Days liefert jeden Tag des Zeitraums, auch leere.
func (s *Service) Days(ctx context.Context, r Range) ([]Day, error) {
	if err := s.Flush(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT d::date,
			coalesce(a.views, 0), coalesce(m.views, 0), coalesce(a.visitors, 0), coalesce(m.visitors, 0),
			coalesce(t.browsers, 0), coalesce(t.bots, 0), coalesce(t.errors, 0),
			coalesce(l.n, 0), coalesce(l.typical, 0)::bigint, coalesce(l.slow, 0)::bigint, coalesce(l.quick, 0)::bigint
		FROM generate_series($1::date, $2::date, '1 day') d
		LEFT JOIN stat_days a ON a.day = d::date AND NOT a.signed_in
		LEFT JOIN stat_days m ON m.day = d::date AND m.signed_in
		LEFT JOIN stat_traffic t ON t.day = d::date
		LEFT JOIN (SELECT day, count(*) n, percentile_cont(0.5) WITHIN GROUP (ORDER BY total) typical, percentile_cont(0.95) WITHIN GROUP (ORDER BY total) slow,
				100 * count(*) FILTER (WHERE total < $3) / count(*) quick
			FROM stat_loads WHERE day BETWEEN $1 AND $2 GROUP BY day) l ON l.day = d::date
		ORDER BY d`, r.From, r.To, Quick)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Day])
}

// PageViews sind die Aufrufe einer Seite in einem Zeitraum.
type PageViews struct {
	PageID              int64
	Anonymous, SignedIn int64
}

// Pages nennt die gelesenen Seiten. Mit only steht eine Gruppe allein.
func (s *Service) Pages(ctx context.Context, r Range, only string, limit, offset int) (list []PageViews, total int, err error) {
	where := map[string]string{"anonym": "AND NOT signed_in", "angemeldet": "AND signed_in"}[only]
	if err := s.pool.QueryRow(ctx, `SELECT count(DISTINCT page_id) FROM stat_pages WHERE day BETWEEN $1 AND $2 `+where, r.From, r.To).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT page_id, coalesce(sum(views) FILTER (WHERE NOT signed_in), 0)::bigint, coalesce(sum(views) FILTER (WHERE signed_in), 0)::bigint
		FROM stat_pages WHERE day BETWEEN $1 AND $2 `+where+` GROUP BY page_id ORDER BY sum(views) DESC, page_id LIMIT $3 OFFSET $4`, r.From, r.To, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PageViews])
	return list, total, err
}

// Area fasst die Ladezeiten eines Bereichs zusammen. Die Schritte sind
// Durchschnitte und ergeben zusammen die ganze durchschnittliche Zeit.
type Area struct {
	Name                                string
	Loads, Typical, Slow, QuickShare    int64
	Connect, Server, Transfer, Building int64
}

// Areas liefert zuerst alle Bereiche zusammen (ohne Namen), dann jeden für sich.
func (s *Service) Areas(ctx context.Context, r Range) ([]Area, error) {
	rows, err := s.pool.Query(ctx, `SELECT coalesce(area, ''), count(*), percentile_cont(0.5) WITHIN GROUP (ORDER BY total)::bigint,
			percentile_cont(0.95) WITHIN GROUP (ORDER BY total)::bigint, 100 * count(*) FILTER (WHERE total < $3) / count(*),
			avg(connect)::bigint, avg(server)::bigint, avg(transfer)::bigint, avg(build)::bigint
		FROM stat_loads WHERE day BETWEEN $1 AND $2 GROUP BY GROUPING SETS ((), (area)) HAVING count(*) > 0
		ORDER BY grouping(area) DESC, count(*) DESC`, r.From, r.To, Quick)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Area])
}

// SlowLoad ist ein einzelner langsamer Aufruf.
type SlowLoad struct {
	At       time.Time
	SignedIn bool
	Area     string
	Path     string
	Load
}

// SlowLoads nennt die jüngsten langsamen Aufrufe.
func (s *Service) SlowLoads(ctx context.Context, r Range, limit int) ([]SlowLoad, error) {
	rows, err := s.pool.Query(ctx, `SELECT at, signed_in, area, path, connect, server, transfer, build, total
		FROM stat_loads WHERE total >= 1000 AND day BETWEEN $1 AND $2 ORDER BY at DESC LIMIT $3`, r.From, r.To, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (l SlowLoad, err error) {
		err = row.Scan(&l.At, &l.SignedIn, &l.Area, &l.Path, &l.Connect, &l.Server, &l.Transfer, &l.Build, &l.Total)
		return l, err
	})
}

// DatabaseSize ist der Platz, den die Datenbank belegt.
func (s *Service) DatabaseSize(ctx context.Context) (n int64, err error) {
	err = s.pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&n)
	return n, err
}
