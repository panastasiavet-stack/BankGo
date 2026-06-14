package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/beevik/etree"
	"github.com/golang-jwt/jwt/v5"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/openpgp"

	"bank-api/internal/config"
	"bank-api/internal/models"
	"bank-api/internal/repository"
)

type Mailer interface {
	Send(to, subject, html string) error
}

type RateProvider interface {
	KeyRate(ctx context.Context) (float64, error)
}

type BankService struct {
	repo   *repository.Repository
	cfg    config.Config
	mailer Mailer
	rates  RateProvider
	log    *logrus.Logger
}

func NewBankService(repo *repository.Repository, cfg config.Config, mailer Mailer, rates RateProvider, log *logrus.Logger) *BankService {
	return &BankService{repo: repo, cfg: cfg, mailer: mailer, rates: rates, log: log}
}

func (s *BankService) Register(ctx context.Context, email, username, password string) (models.User, error) {
	if err := models.ValidateRegister(email, username, password); err != nil {
		return models.User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return models.User{}, fmt.Errorf("не смогли захешировать пароль: %w", err)
	}
	return s.repo.CreateUser(ctx, strings.TrimSpace(email), strings.TrimSpace(username), string(hash))
}

func (s *BankService) Login(ctx context.Context, email, password string) (string, error) {
	user, err := s.repo.UserByEmail(ctx, strings.TrimSpace(email))
	if err != nil {
		return "", errors.New("email или пароль не подошли")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return "", errors.New("email или пароль не подошли")
	}
	return s.GenerateJWT(user.ID)
}

func (s *BankService) GenerateJWT(userID int64) (string, error) {
	claims := jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(userID, 10),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.cfg.JWTSecret))
}

func (s *BankService) ParseJWT(tokenString string) (int64, error) {
	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("неожиданный алгоритм подписи")
		}
		return []byte(s.cfg.JWTSecret), nil
	})
	if err != nil || !token.Valid {
		return 0, errors.New("токен не прошел проверку")
	}
	return strconv.ParseInt(claims.Subject, 10, 64)
}

func (s *BankService) CreateAccount(ctx context.Context, userID int64) (models.Account, error) {
	return s.repo.CreateAccount(ctx, userID, "40817810"+randomDigits(12))
}

func (s *BankService) Accounts(ctx context.Context, userID int64) ([]models.Account, error) {
	return s.repo.AccountsByUser(ctx, userID)
}

func (s *BankService) Deposit(ctx context.Context, userID, accountID, amount int64) (models.Account, error) {
	if amount <= 0 {
		return models.Account{}, errors.New("сумма должна быть больше нуля")
	}
	account, err := s.repo.Deposit(ctx, userID, accountID, amount, "Пополнение счета")
	if err != nil {
		return account, err
	}
	if user, userErr := s.repo.UserByID(ctx, userID); userErr == nil {
		_ = s.mailer.Send(user.Email, "Счет пополнен", fmt.Sprintf("На счет %s зачислено %.2f RUB", account.Number, rub(amount)))
	}
	return account, nil
}

func (s *BankService) Transfer(ctx context.Context, userID, fromAccountID, toAccountID, amount int64) error {
	if amount <= 0 {
		return errors.New("сумма должна быть больше нуля")
	}
	if fromAccountID == toAccountID {
		return errors.New("нельзя переводить на тот же счет")
	}
	err := s.repo.Transfer(ctx, userID, fromAccountID, toAccountID, amount)
	if err == nil {
		s.log.WithFields(logrus.Fields{"user_id": userID, "amount": amount}).Info("перевод выполнен")
		if user, userErr := s.repo.UserByID(ctx, userID); userErr == nil {
			_ = s.mailer.Send(user.Email, "Перевод выполнен", fmt.Sprintf("Перевели %.2f RUB со счета #%d на счет #%d", rub(amount), fromAccountID, toAccountID))
		}
	}
	return err
}

func (s *BankService) IssueCard(ctx context.Context, userID, accountID int64) (models.Card, error) {
	if _, err := s.repo.AccountByIDForUser(ctx, accountID, userID); err != nil {
		return models.Card{}, err
	}

	number := generateCardNumber()
	expiry := time.Now().AddDate(3, 0, 0).Format("01/2006")
	cvv := randomDigits(3)
	numberEnc, err := pgpEncrypt(number, s.cfg.PGPPassphrase)
	if err != nil {
		return models.Card{}, err
	}
	expiryEnc, err := pgpEncrypt(expiry, s.cfg.PGPPassphrase)
	if err != nil {
		return models.Card{}, err
	}
	cvvHash, err := bcrypt.GenerateFromPassword([]byte(cvv), bcrypt.DefaultCost)
	if err != nil {
		return models.Card{}, err
	}
	numberHMAC := computeHMAC(number, s.cfg.HMACSecret)
	card := models.Card{
		UserID:        userID,
		AccountID:     accountID,
		NumberEnc:     numberEnc,
		ExpiryEnc:     expiryEnc,
		CVVHash:       string(cvvHash),
		NumberHMAC:    numberHMAC,
		IntegrityHMAC: computeHMAC(numberEnc+"|"+expiryEnc+"|"+numberHMAC, s.cfg.HMACSecret),
		MaskedNumber:  maskCard(number),
		PlainNumber:   number,
		PlainExpiry:   expiry,
	}
	saved, err := s.repo.CreateCard(ctx, card)
	if err != nil {
		return models.Card{}, err
	}
	saved.PlainNumber = number
	saved.PlainExpiry = expiry
	return saved, nil
}

func (s *BankService) Cards(ctx context.Context, userID int64) ([]models.Card, error) {
	cards, err := s.repo.CardsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range cards {
		expected := computeHMAC(cards[i].NumberEnc+"|"+cards[i].ExpiryEnc+"|"+cards[i].NumberHMAC, s.cfg.HMACSecret)
		if !hmac.Equal([]byte(expected), []byte(cards[i].IntegrityHMAC)) {
			return nil, errors.New("данные карты выглядят подмененными")
		}
		number, err := pgpDecrypt(cards[i].NumberEnc, s.cfg.PGPPassphrase)
		if err != nil {
			return nil, err
		}
		expiry, err := pgpDecrypt(cards[i].ExpiryEnc, s.cfg.PGPPassphrase)
		if err != nil {
			return nil, err
		}
		if computeHMAC(number, s.cfg.HMACSecret) != cards[i].NumberHMAC {
			return nil, errors.New("HMAC номера карты не сошелся")
		}
		cards[i].PlainNumber = number
		cards[i].PlainExpiry = expiry
	}
	return cards, nil
}

func (s *BankService) PayByCard(ctx context.Context, userID, cardID, amount int64, merchant string) error {
	if amount <= 0 {
		return errors.New("сумма должна быть больше нуля")
	}
	if strings.TrimSpace(merchant) == "" {
		merchant = "Оплата картой"
	}
	if err := s.repo.PayByCard(ctx, userID, cardID, amount, merchant); err != nil {
		return err
	}
	if user, err := s.repo.UserByID(ctx, userID); err == nil {
		_ = s.mailer.Send(user.Email, "Оплата картой прошла", fmt.Sprintf("Списали %.2f RUB. Место оплаты: %s", rub(amount), merchant))
	}
	return nil
}

func (s *BankService) CreateCredit(ctx context.Context, userID, accountID, principal int64, termMonths int) (models.Credit, error) {
	if principal <= 0 {
		return models.Credit{}, errors.New("сумма кредита должна быть больше нуля")
	}
	if termMonths <= 0 || termMonths > 120 {
		return models.Credit{}, errors.New("срок кредита должен быть от 1 до 120 месяцев")
	}
	rate, err := s.rates.KeyRate(ctx)
	if err != nil {
		s.log.Warnf("ЦБ РФ не ответил, берем запасную ставку: %v", err)
		rate = 20
	}
	rate += s.cfg.BankRateMargin
	payment := annuityPayment(principal, rate, termMonths)
	schedule := buildSchedule(principal, rate, termMonths, payment)
	credit := models.Credit{
		UserID:         userID,
		AccountID:      accountID,
		Principal:      principal,
		RatePercent:    rate,
		TermMonths:     termMonths,
		MonthlyPayment: payment,
	}
	created, err := s.repo.CreateCredit(ctx, credit, schedule)
	if err == nil {
		if user, userErr := s.repo.UserByID(ctx, userID); userErr == nil {
			_ = s.mailer.Send(user.Email, "Кредит оформлен", fmt.Sprintf("Кредит на сумму %.2f RUB оформлен", rub(principal)))
		}
	}
	return created, err
}

func (s *BankService) CreditSchedule(ctx context.Context, userID, creditID int64) ([]models.PaymentSchedule, error) {
	return s.repo.CreditSchedule(ctx, userID, creditID)
}

func (s *BankService) Analytics(ctx context.Context, userID int64) (models.MonthlyAnalytics, error) {
	return s.repo.MonthlyAnalytics(ctx, userID)
}

func (s *BankService) PredictBalance(ctx context.Context, userID, accountID int64, days int) (int64, error) {
	if days < 1 || days > 365 {
		return 0, errors.New("прогноз можно строить от 1 до 365 дней")
	}
	return s.repo.PredictBalance(ctx, userID, accountID, days)
}

func (s *BankService) StartPaymentScheduler(stop <-chan struct{}, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			events, err := s.repo.ChargeDuePayments(ctx)
			cancel()
			if err != nil {
				s.log.Errorf("шедулер платежей споткнулся: %v", err)
				continue
			}
			if len(events) > 0 {
				s.log.Infof("шедулер обработал платежей: %d", len(events))
				s.notifyPaymentEvents(context.Background(), events)
			}
		case <-stop:
			return
		}
	}
}

func (s *BankService) notifyPaymentEvents(ctx context.Context, events []repository.PaymentEvent) {
	for _, event := range events {
		user, err := s.repo.UserByID(ctx, event.UserID)
		if err != nil {
			continue
		}
		switch event.Status {
		case "paid":
			_ = s.mailer.Send(user.Email, "Платеж по кредиту списан", fmt.Sprintf("Со счета #%d списано %.2f RUB", event.AccountID, rub(event.Amount)))
		case "penalty":
			_ = s.mailer.Send(user.Email, "Начислен штраф по кредиту", fmt.Sprintf("На счет #%d начислен штраф %.2f RUB: денег на платеж не хватило", event.AccountID, rub(event.Penalty)))
		}
	}
}

func annuityPayment(principal int64, annualRate float64, months int) int64 {
	monthlyRate := annualRate / 100 / 12
	p := float64(principal)
	payment := p * monthlyRate * math.Pow(1+monthlyRate, float64(months)) / (math.Pow(1+monthlyRate, float64(months)) - 1)
	return int64(math.Round(payment))
}

func buildSchedule(principal int64, annualRate float64, months int, payment int64) []models.PaymentSchedule {
	rest := principal
	monthlyRate := annualRate / 100 / 12
	var schedule []models.PaymentSchedule
	for i := 1; i <= months; i++ {
		interest := int64(math.Round(float64(rest) * monthlyRate))
		principalPart := payment - interest
		if i == months {
			principalPart = rest
			payment = principalPart + interest
		}
		rest -= principalPart
		schedule = append(schedule, models.PaymentSchedule{
			DueDate:         time.Now().AddDate(0, i, 0),
			Amount:          payment,
			PrincipalAmount: principalPart,
			InterestAmount:  interest,
		})
	}
	return schedule
}

func pgpEncrypt(value, passphrase string) (string, error) {
	var buf bytes.Buffer
	writer, err := openpgp.SymmetricallyEncrypt(&buf, []byte(passphrase), nil, nil)
	if err != nil {
		return "", err
	}
	if _, err := writer.Write([]byte(value)); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf.Bytes()), nil
}

func pgpDecrypt(value, passphrase string) (string, error) {
	raw, err := hex.DecodeString(value)
	if err != nil {
		return "", err
	}
	md, err := openpgp.ReadMessage(bytes.NewReader(raw), nil, func(keys []openpgp.Key, symmetric bool) ([]byte, error) {
		return []byte(passphrase), nil
	}, nil)
	if err != nil {
		return "", err
	}
	plain, err := io.ReadAll(md.UnverifiedBody)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func computeHMAC(data, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(data))
	return hex.EncodeToString(h.Sum(nil))
}

func generateCardNumber() string {
	prefix := "2200"
	body := prefix + randomDigits(11)
	check := luhnCheckDigit(body)
	return body + strconv.Itoa(check)
}

func luhnCheckDigit(number string) int {
	sum := 0
	alt := true
	for i := len(number) - 1; i >= 0; i-- {
		n := int(number[i] - '0')
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return (10 - sum%10) % 10
}

func randomDigits(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		x, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			b.WriteByte('0')
			continue
		}
		b.WriteString(x.String())
	}
	return b.String()
}

func maskCard(number string) string {
	if len(number) < 10 {
		return number
	}
	return number[:6] + "******" + number[len(number)-4:]
}

func rub(kopecks int64) float64 {
	return float64(kopecks) / 100
}

type CBRClient struct {
	client *http.Client
}

func NewCBRClient(client *http.Client) *CBRClient {
	return &CBRClient{client: client}
}

func (c *CBRClient) KeyRate(ctx context.Context) (float64, error) {
	body := buildSOAPRequest()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://www.cbr.ru/DailyInfoWebServ/DailyInfo.asmx", strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/soap+xml; charset=utf-8")
	req.Header.Set("SOAPAction", "http://web.cbr.ru/KeyRate")
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	return parseKeyRate(raw)
}

func buildSOAPRequest() string {
	fromDate := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	toDate := time.Now().Format("2006-01-02")
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope">
  <soap12:Body>
    <KeyRate xmlns="http://web.cbr.ru/">
      <fromDate>%s</fromDate>
      <ToDate>%s</ToDate>
    </KeyRate>
  </soap12:Body>
</soap12:Envelope>`, fromDate, toDate)
}

func parseKeyRate(raw []byte) (float64, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(raw); err != nil {
		return 0, err
	}
	nodes := doc.FindElements("//diffgram/KeyRate/KR")
	if len(nodes) == 0 {
		return 0, errors.New("ЦБ не вернул ключевую ставку")
	}
	rateNode := nodes[0].FindElement("./Rate")
	if rateNode == nil {
		return 0, errors.New("в ответе ЦБ нет поля Rate")
	}
	rateText := strings.ReplaceAll(rateNode.Text(), ",", ".")
	return strconv.ParseFloat(rateText, 64)
}
