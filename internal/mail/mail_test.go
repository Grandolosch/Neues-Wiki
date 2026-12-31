package mail_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Grandolosch/Neues-Wiki/internal/mail"
	"github.com/Grandolosch/Neues-Wiki/internal/mail/mailtest"
)

func TestSend(t *testing.T) {
	inbox := mailtest.New(t)
	msg := mail.Message{To: "ada@example.com", Subject: "Grüße\r\nBcc: boese@example.com", Text: "Hällo\n.\nEnde " + strings.Repeat("x", 200)}
	if err := mail.Send(context.Background(), inbox.Config(), msg); err != nil {
		t.Fatal(err)
	}
	m := inbox.Next(t)
	if m.Header.Get("Bcc") != "" || m.Subject != "Grüße Bcc: boese@example.com" {
		t.Error("Kopfzeile eingeschleust:", m.Header)
	}
	if want := strings.ReplaceAll(msg.Text, "\n", "\r\n"); strings.TrimSpace(strings.ReplaceAll(m.Text, "\r\n", "\n")) != strings.ReplaceAll(want, "\r\n", "\n") {
		t.Errorf("%q", m.Text)
	}
	c := inbox.Config()
	c.Security = "starttls" // kann der Testserver nicht: lieber gar nicht senden als offen
	if err := mail.Send(context.Background(), c, msg); err == nil {
		t.Error("ohne Verschlüsselung gesendet")
	}
	inbox.Quiet(t)
}
