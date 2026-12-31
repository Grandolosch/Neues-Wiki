package accounts

import (
	"fmt"
	"net/netip"
	"sync"
	"time"
)

const (
	freeFailures    = 5
	firstWait       = time.Minute
	longestWait     = 15 * time.Minute
	failuresPerLine = 40
	lineWindow      = 15 * time.Minute
	mailsPerHour    = 3
	accountsPerHour = 10
)

// limits bremst das Ausprobieren von Passwörtern und das Auslösen vieler
// E-Mails. Die Zähler leben nur im Speicher.
type limits struct {
	mu     sync.Mutex
	now    func() time.Time
	pairs  map[string]failures    // je Konto und Anschluss
	events map[string][]time.Time // Ereignisse in einem Zeitfenster
	swept  time.Time
}

type failures struct {
	count       int
	last, until time.Time
}

func newLimits() *limits {
	return &limits{now: time.Now, pairs: map[string]failures{}, events: map[string][]time.Time{}}
}

// line fasst einen Anschluss zusammen. Bei IPv6 gehört einem Anschluss ein
// ganzer Bereich von Adressen.
func line(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}
	ip = ip.Unmap()
	if ip.Is6() {
		p, _ := ip.WithZone("").Prefix(64)
		return p.String()
	}
	return ip.String()
}

// tryLogin zählt einen Versuch sofort als Fehlversuch, damit viele
// gleichzeitige Versuche die Grenze nicht umgehen. succeeded nimmt ihn zurück.
func (l *limits) tryLogin(email, addr string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep()
	now, net := l.now(), line(addr)
	pair := email + "\n" + net
	f := l.pairs[pair]
	if wait := f.until.Sub(now); wait > 0 {
		return tooMany(wait)
	}
	recent := within(l.events["login\n"+net], now.Add(-lineWindow))
	if len(recent) >= failuresPerLine {
		return tooMany(recent[0].Add(lineWindow).Sub(now))
	}
	f.count++
	f.last = now
	if over := f.count - freeFailures; over >= 0 {
		f.until = now.Add(min(longestWait, firstWait<<min(over, 10)))
	}
	l.pairs[pair] = f
	l.events["login\n"+net] = append(recent, now)
	return nil
}

func (l *limits) succeeded(email, addr string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	net := line(addr)
	delete(l.pairs, email+"\n"+net)
	if e := l.events["login\n"+net]; len(e) > 0 {
		l.events["login\n"+net] = e[:len(e)-1]
	}
}

// allow meldet, ob what in der letzten Stunde seltener als most vorkam.
func (l *limits) allow(what string, most int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep()
	now := l.now()
	recent := within(l.events[what], now.Add(-time.Hour))
	if len(recent) >= most {
		return false
	}
	l.events[what] = append(recent, now)
	return true
}

func within(events []time.Time, since time.Time) []time.Time {
	for len(events) > 0 && !events[0].After(since) {
		events = events[1:]
	}
	return events
}

// sweep vergisst ab und zu, was keine Rolle mehr spielt.
func (l *limits) sweep() {
	now := l.now()
	if now.Sub(l.swept) < time.Minute {
		return
	}
	l.swept = now
	for k, f := range l.pairs {
		if now.Sub(f.last) > time.Hour {
			delete(l.pairs, k)
		}
	}
	for k, e := range l.events {
		if len(within(e, now.Add(-time.Hour))) == 0 {
			delete(l.events, k)
		}
	}
}

func tooMany(wait time.Duration) error {
	minutes := int((wait + time.Minute - 1) / time.Minute)
	if minutes <= 1 {
		return Problem("Zu viele Fehlversuche. Bitte warte eine Minute.")
	}
	return Problem(fmt.Sprintf("Zu viele Fehlversuche. Bitte warte %d Minuten.", minutes))
}
