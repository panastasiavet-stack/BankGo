package service

import (
	"crypto/tls"
	"errors"

	"github.com/go-mail/mail/v2"
	"github.com/sirupsen/logrus"

	"bank-api/internal/config"
)

type SMTPMailer struct {
	cfg config.Config
	log *logrus.Logger
}

func NewSMTPMailer(cfg config.Config, log *logrus.Logger) *SMTPMailer {
	return &SMTPMailer{cfg: cfg, log: log}
}

func (m *SMTPMailer) Send(to, subject, html string) error {
	if m.cfg.SMTPHost == "" || to == "" {
		m.log.Debug("SMTP не настроен или получатель пустой, письмо пропускаем")
		return nil
	}
	msg := mail.NewMessage()
	msg.SetHeader("From", m.cfg.SMTPFrom)
	msg.SetHeader("To", to)
	msg.SetHeader("Subject", subject)
	msg.SetBody("text/html", html)

	dialer := mail.NewDialer(m.cfg.SMTPHost, m.cfg.SMTPPort, m.cfg.SMTPUser, m.cfg.SMTPPass)
	dialer.TLSConfig = &tls.Config{ServerName: m.cfg.SMTPHost, MinVersion: tls.VersionTLS12}
	if err := dialer.DialAndSend(msg); err != nil {
		m.log.Errorf("SMTP не отправил письмо: %v", err)
		return errors.New("письмо не отправилось")
	}
	return nil
}
