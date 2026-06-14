package service

import (
	"testing"

	"github.com/sirupsen/logrus"

	"bank-api/internal/config"
)

func TestGenerateCardNumberPassesLuhn(t *testing.T) {
	number := generateCardNumber()
	if len(number) != 16 {
		t.Fatalf("ожидали 16 цифр, получили %d", len(number))
	}

	sum := 0
	double := false
	for i := len(number) - 1; i >= 0; i-- {
		n := int(number[i] - '0')
		if double {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		double = !double
	}
	if sum%10 != 0 {
		t.Fatalf("номер %s не проходит алгоритм Луна", number)
	}
}

func TestAnnuityPayment(t *testing.T) {
	payment := annuityPayment(10000000, 24, 12)
	if payment <= 0 {
		t.Fatal("аннуитетный платеж должен быть положительным")
	}
	if payment < 900000 || payment > 1000000 {
		t.Fatalf("платеж выглядит странно: %d", payment)
	}
}

func TestJWTGenerationAndParsing(t *testing.T) {
	svc := NewBankService(nil, config.Config{JWTSecret: "test-secret"}, nil, nil, logrus.New())
	token, err := svc.GenerateJWT(42)
	if err != nil {
		t.Fatalf("JWT не сгенерился: %v", err)
	}
	userID, err := svc.ParseJWT(token)
	if err != nil {
		t.Fatalf("JWT не распарсился: %v", err)
	}
	if userID != 42 {
		t.Fatalf("ожидали userID=42, получили %d", userID)
	}
}

func TestPGPRoundTripAndHMAC(t *testing.T) {
	secret := "test-secret"
	encrypted, err := pgpEncrypt("2200123412341234", secret)
	if err != nil {
		t.Fatalf("PGP encrypt сломался: %v", err)
	}
	decrypted, err := pgpDecrypt(encrypted, secret)
	if err != nil {
		t.Fatalf("PGP decrypt сломался: %v", err)
	}
	if decrypted != "2200123412341234" {
		t.Fatalf("после расшифровки получили %q", decrypted)
	}

	if computeHMAC("payload", secret) == computeHMAC("payload", "another-secret") {
		t.Fatal("HMAC с разными секретами не должен совпадать")
	}
}

func TestParseKeyRate(t *testing.T) {
	raw := []byte(`<?xml version="1.0" encoding="utf-8"?>
<Envelope>
  <Body>
    <diffgram>
      <KeyRate>
        <KR>
          <Rate>16.50</Rate>
        </KR>
      </KeyRate>
    </diffgram>
  </Body>
</Envelope>`)

	rate, err := parseKeyRate(raw)
	if err != nil {
		t.Fatalf("ставка не распарсилась: %v", err)
	}
	if rate != 16.5 {
		t.Fatalf("ожидали 16.5, получили %v", rate)
	}
}
