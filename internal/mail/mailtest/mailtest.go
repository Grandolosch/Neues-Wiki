// Package mailtest ist ein kleiner Postausgang für Tests.
package mailtest

import (
	"bufio"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	post "github.com/Grandolosch/Neues-Wiki/internal/mail"
)

// Mail ist eine angekommene Mail.
type Mail struct {
	To, Subject, Text string
	Header            mail.Header
}

// Server nimmt Mails an.
type Server struct {
	l    net.Listener
	mail chan Mail
}

// New startet einen Postausgang bis zum Ende des Tests.
func New(t *testing.T) *Server {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s := &Server{l, make(chan Mail, 100)}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

// Config sind die Angaben, mit denen das Wiki diesen Server erreicht.
func (s *Server) Config() post.Config {
	return post.Config{Host: "127.0.0.1", Port: s.l.Addr().(*net.TCPAddr).Port, Security: "keine", From: "wiki@example.com", FromName: "Wïki"}
}

func (s *Server) serve(c net.Conn) {
	defer c.Close()
	r := textproto.NewReader(bufio.NewReader(c))
	say := func(line string) { _, _ = io.WriteString(c, line+"\r\n") }
	say("220 bereit")
	to := ""
	for {
		line, err := r.ReadLine()
		if err != nil {
			return
		}
		switch cmd := strings.ToUpper(line); {
		case strings.HasPrefix(cmd, "RCPT TO:"):
			to = strings.Trim(line[8:], "<> ")
			say("250 ok")
		case cmd == "DATA":
			say("354 los")
			m, err := mail.ReadMessage(bufio.NewReader(r.DotReader()))
			if err != nil {
				say("554 " + err.Error())
				continue
			}
			text, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
			subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
			s.mail <- Mail{to, subject, string(text), m.Header}
			say("250 ok")
		case cmd == "QUIT":
			say("221 bis bald")
			return
		default:
			say("250 ok")
		}
	}
}

// Next wartet auf die nächste Mail.
func (s *Server) Next(t *testing.T) Mail {
	t.Helper()
	select {
	case m := <-s.mail:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("es kam keine Mail")
		return Mail{}
	}
}

// Quiet prüft, dass keine weitere Mail ankommt.
func (s *Server) Quiet(t *testing.T) {
	t.Helper()
	select {
	case m := <-s.mail:
		t.Errorf("unerwartete Mail an %s: %s", m.To, m.Subject)
	case <-time.After(300 * time.Millisecond):
	}
}
