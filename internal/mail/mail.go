// Package mail verschickt die E-Mails des Wikis im Hintergrund.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Config beschreibt den Postausgang.
type Config struct {
	Host     string `json:"server"`
	Port     int    `json:"anschluss"`
	Security string `json:"sicherheit"` // starttls, tls oder keine
	User     string `json:"benutzer"`
	Password string `json:"passwort"`
	From     string `json:"absender"`
	FromName string `json:"absendername"`
}

// Ready meldet, ob ein Postausgang eingerichtet ist.
func (c Config) Ready() bool { return c.Host != "" }

// Check prüft die Angaben. Ein leerer Server schaltet den Versand ab.
func (c Config) Check() error {
	if !c.Ready() {
		return nil
	}
	if strings.ContainsAny(c.Host, " /\r\n\t") || c.Port < 1 || c.Port > 65535 {
		return errors.New("Server oder Anschluss ist ungültig.") //nolint:staticcheck // wird so angezeigt
	}
	if c.Security != "starttls" && c.Security != "tls" && c.Security != "keine" {
		return errors.New("Die Verschlüsselung ist ungültig.") //nolint:staticcheck // wird so angezeigt
	}
	if a, err := mail.ParseAddress(c.From); err != nil || a.Address != c.From {
		return errors.New("Die Absenderadresse ist ungültig.") //nolint:staticcheck // wird so angezeigt
	}
	return nil
}

// Message ist eine Mail an genau einen Empfänger.
type Message struct{ To, Subject, Text string }

type job struct {
	Message
	attempt int
}

// Nach einem Fehler folgen weitere Versuche in diesen Abständen.
var retries = []time.Duration{30 * time.Second, 5 * time.Minute, 30 * time.Minute}

// Mailer verschickt Mails nacheinander.
type Mailer struct {
	cfg    atomic.Pointer[Config]
	jobs   chan job
	failed atomic.Pointer[Failure]
}

// Failure ist der letzte Fehler beim Verschicken.
type Failure struct {
	Time time.Time
	Text string
}

// New legt einen Mailer ohne Postausgang an.
func New() *Mailer {
	m := &Mailer{jobs: make(chan job, 1000)}
	m.Configure(Config{})
	return m
}

// Configure wechselt den Postausgang.
func (m *Mailer) Configure(c Config) {
	m.cfg.Store(&c)
	m.failed.Store(nil)
}

// Config liefert den Postausgang.
func (m *Mailer) Config() Config { return *m.cfg.Load() }

// Ready meldet, ob Mails verschickt werden können.
func (m *Mailer) Ready() bool { return m.Config().Ready() }

// LastFailure liefert den letzten Fehler oder nil.
func (m *Mailer) LastFailure() *Failure { return m.failed.Load() }

// Queue reiht eine Mail ein. Ohne Postausgang geschieht nichts.
func (m *Mailer) Queue(msg Message) { m.put(job{Message: msg}) }

func (m *Mailer) put(j job) {
	if !m.Ready() {
		return
	}
	select {
	case m.jobs <- j:
	default:
		slog.Error("Zu viele wartende E-Mails, eine wurde verworfen", "betreff", j.Subject)
	}
}

// Run verschickt eingereihte Mails, bis ctx endet.
func (m *Mailer) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-m.jobs:
			err := Send(ctx, m.Config(), j.Message)
			if err == nil {
				m.failed.Store(nil)
				continue
			}
			m.failed.Store(&Failure{time.Now(), err.Error()})
			if j.attempt == len(retries) {
				slog.Error("E-Mail endgültig nicht verschickt", "betreff", j.Subject, "fehler", err)
				continue
			}
			slog.Warn("E-Mail nicht verschickt, neuer Versuch folgt", "betreff", j.Subject, "fehler", err)
			wait := retries[j.attempt]
			j.attempt++
			time.AfterFunc(wait, func() { m.put(j) })
		}
	}
}

// Send verschickt eine Mail sofort.
func Send(ctx context.Context, c Config, msg Message) error {
	if err := c.Check(); err != nil {
		return err
	}
	if !c.Ready() {
		return errors.New("es ist kein Postausgang eingerichtet")
	}
	body, err := build(c, msg, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	if c.Security == "tls" {
		conn, err = (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	if c.Security == "starttls" {
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("verschlüsselung mit STARTTLS: %w", err)
		}
	}
	if c.User != "" {
		// Ohne Verschlüsselung verweigert PlainAuth das Senden des Passworts.
		if err := client.Auth(smtp.PlainAuth("", c.User, c.Password, c.Host)); err != nil {
			return fmt.Errorf("anmeldung: %w", err)
		}
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	if err := client.Rcpt(msg.To); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = client.Quit() // die Mail ist schon angenommen
	return nil
}

func build(c Config, msg Message, now time.Time) ([]byte, error) {
	to, err := mail.ParseAddress(msg.To)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	domain := c.From[strings.LastIndexByte(c.From, '@')+1:]
	// Zeilenumbrüche im Betreff könnten weitere Kopfzeilen einschleusen.
	subject := strings.Join(strings.Fields(msg.Subject), " ")
	for _, h := range [][2]string{
		{"From", (&mail.Address{Name: c.FromName, Address: c.From}).String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
		{"Auto-Submitted", "auto-generated"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	if _, err := q.Write([]byte(strings.ReplaceAll(msg.Text, "\n", "\r\n") + "\r\n")); err != nil {
		return nil, err
	}
	return b.Bytes(), q.Close()
}
