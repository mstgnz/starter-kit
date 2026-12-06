package mail

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeSMTP is a minimal SMTP server on the loopback address.
type fakeSMTP struct {
	ext        []string // EHLO extension lines
	rejectRcpt string   // a RCPT naming this address gets 550
	silent     bool     // accept the connection and never greet

	wg   sync.WaitGroup // the accept loop and every served connection
	mu   sync.Mutex     // guards cmds, data and errs
	cmds []string
	data []string
	errs []error
}

// start listens until the test ends; the cleanup waits for every connection and fails
// the test on a server error that is not the client hanging up.
func (f *fakeSMTP) start(t *testing.T) (string, int) {
	t.Helper()
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ln.Close(); err != nil {
			t.Error(err)
		}
		f.wg.Wait()
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, err := range f.errs {
			t.Errorf("fake server: %v", err)
		}
	})
	f.wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return // the listener closed
			}
			f.wg.Go(func() { f.serve(conn) })
		}
	})
	return "127.0.0.1", ln.Addr().(*net.TCPAddr).Port
}

// note keeps a server error unless it only says the client went away.
func (f *fakeSMTP) note(err error) {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs = append(f.errs, err)
}

func (f *fakeSMTP) serve(conn net.Conn) {
	defer func() { f.note(conn.Close()) }()
	if f.silent {
		_, err := io.Copy(io.Discard, conn) // until the client gives up and closes
		f.note(err)
		return
	}
	r := bufio.NewReader(conn)
	say := func(lines ...string) bool {
		for _, s := range lines {
			if _, err := fmt.Fprintf(conn, "%s\r\n", s); err != nil {
				f.note(err)
				return false
			}
		}
		return true
	}
	if !say("220 fake ESMTP") {
		return
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			f.note(err)
			return
		}
		line = strings.TrimRight(line, "\r\n")
		f.mu.Lock()
		f.cmds = append(f.cmds, line)
		f.mu.Unlock()
		var reply []string
		verb, _, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			lines := append([]string{"fake"}, f.ext...)
			for i, l := range lines {
				sep := "-"
				if i == len(lines)-1 {
					sep = " "
				}
				reply = append(reply, "250"+sep+l)
			}
		case "AUTH":
			reply = []string{"235 accepted"}
		case "MAIL":
			reply = []string{"250 ok"}
		case "RCPT":
			reply = []string{"250 ok"}
			if f.rejectRcpt != "" && strings.Contains(line, f.rejectRcpt) {
				reply = []string{"550 no such user"}
			}
		case "DATA":
			if !say("354 go ahead") {
				return
			}
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					f.note(err)
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			f.mu.Lock()
			f.data = append(f.data, b.String())
			f.mu.Unlock()
			reply = []string{"250 queued"}
		case "QUIT":
			say("221 bye")
			return
		default:
			reply = []string{"502 not implemented"}
		}
		if !say(reply...) {
			return
		}
	}
}

func (f *fakeSMTP) sawCommand(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cmds {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func newSender(t *testing.T, host string, port int, mutate func(*SMTPConfig)) *SMTP {
	t.Helper()
	cfg := SMTPConfig{Host: host, Port: port, From: "Starter <no-reply@example.com>", TLS: TLSNone}
	if mutate != nil {
		mutate(&cfg)
	}
	s, err := NewSMTP(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSMTP_DeliversAPlainTextMessage(t *testing.T) {
	f := &fakeSMTP{ext: []string{"8BITMIME"}}
	host, port := f.start(t)
	s := newSender(t, host, port, nil)
	msg := Message{To: "Ayşe <ayse@example.org>", Subject: "Şifre sıfırlama", Text: "Hello,\n\nline two with ünicode\r\nend\n"}
	if err := s.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if f.sawCommand("AUTH") {
		t.Fatal("authenticated without a username")
	}
	if len(f.data) != 1 {
		t.Fatalf("%d messages received", len(f.data))
	}
	got, err := mail.ReadMessage(strings.NewReader(f.data[0]))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(got.Header.Get("Subject"))
	if err != nil || subject != msg.Subject {
		t.Fatalf("subject = %q, %v", subject, err)
	}
	to, err := got.Header.AddressList("To")
	if err != nil || to[0].Address != "ayse@example.org" || to[0].Name != "Ayşe" {
		t.Fatalf("to = %v, %v", to, err)
	}
	if !strings.HasSuffix(got.Header.Get("Message-Id"), "@example.com>") || got.Header.Get("Date") == "" {
		t.Fatalf("headers = %v", got.Header)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(got.Body))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "Hello,\r\n\r\nline two with ünicode\r\nend\r\n" {
		t.Fatalf("body = %q", body)
	}
}

func TestSMTP_AuthenticatesWhenAUsernameIsSet(t *testing.T) {
	f := &fakeSMTP{ext: []string{"AUTH PLAIN"}}
	host, port := f.start(t)
	s := newSender(t, host, port, func(c *SMTPConfig) { c.Username, c.Password = "user", "pass" })
	if err := s.Send(context.Background(), Message{To: "a@example.org", Subject: "s", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if !f.sawCommand("AUTH PLAIN") {
		t.Fatal("no AUTH sent")
	}
}

func TestSMTP_Failures(t *testing.T) {
	ctx := context.Background()

	t.Run("refuses header injection before dialling", func(t *testing.T) {
		s := newSender(t, "127.0.0.1", 1, nil)
		if err := s.Send(ctx, Message{To: "a@example.org", Subject: "hi\r\nBcc: x@evil.test"}); !errors.Is(err, ErrBadHeader) {
			t.Fatalf("err = %v", err)
		}
		if err := s.Send(ctx, Message{To: "not an address", Subject: "s"}); err == nil {
			t.Fatal("bad recipient accepted")
		}
	})
	t.Run("rcpt rejected", func(t *testing.T) {
		f := &fakeSMTP{rejectRcpt: "nobody@"}
		host, port := f.start(t)
		err := newSender(t, host, port, nil).Send(ctx, Message{To: "nobody@example.org", Subject: "s", Text: "t"})
		if err == nil || !strings.Contains(err.Error(), "rcpt") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("starttls required but not offered", func(t *testing.T) {
		f := &fakeSMTP{}
		host, port := f.start(t)
		s := newSender(t, host, port, func(c *SMTPConfig) { c.TLS = TLSStartTLS })
		if err := s.Send(ctx, Message{To: "a@example.org", Subject: "s"}); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
			t.Fatalf("err = %v", err)
		}
		if f.sawCommand("MAIL") {
			t.Fatal("sent in the clear after STARTTLS was missing")
		}
	})
	t.Run("implicit tls against a plain server", func(t *testing.T) {
		f := &fakeSMTP{}
		host, port := f.start(t)
		s := newSender(t, host, port, func(c *SMTPConfig) { c.TLS = TLSImplicit })
		if err := s.Send(ctx, Message{To: "a@example.org", Subject: "s"}); err == nil {
			t.Fatal("handshake with a plain server succeeded")
		}
	})
	t.Run("nothing listening", func(t *testing.T) {
		ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		if err := ln.Close(); err != nil {
			t.Fatal(err)
		}
		if err := newSender(t, "127.0.0.1", port, nil).Send(ctx, Message{To: "a@example.org", Subject: "s"}); err == nil {
			t.Fatal("dial to a closed port succeeded")
		}
	})
	t.Run("server never greets", func(t *testing.T) {
		f := &fakeSMTP{silent: true}
		host, port := f.start(t)
		short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		start := time.Now()
		if err := newSender(t, host, port, nil).Send(short, Message{To: "a@example.org", Subject: "s"}); err == nil {
			t.Fatal("a silent server got a message")
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("the context did not bound the send")
		}
	})
}

func TestNewSMTP_Validates(t *testing.T) {
	if _, err := NewSMTP(SMTPConfig{From: "not an address", TLS: TLSNone}); err == nil {
		t.Fatal("bad from accepted")
	}
	if _, err := NewSMTP(SMTPConfig{From: "a@example.com", TLS: "ssl"}); err == nil {
		t.Fatal("unknown TLS mode accepted")
	}
}

func TestMemory_KeepsACopy(t *testing.T) {
	var m Memory
	if err := m.Send(context.Background(), Message{To: "a@example.org"}); err != nil {
		t.Fatal(err)
	}
	got := m.Messages()
	got[0].To = "changed"
	if m.Messages()[0].To != "a@example.org" {
		t.Fatal("Messages exposes the internal slice")
	}
}
