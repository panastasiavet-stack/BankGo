package models

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

type User struct {
	ID           int64     `json:"id"`
	Email        string    `json:"email"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

type Account struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Number    string    `json:"number"`
	Balance   int64     `json:"balance_kopecks"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`
}

type Card struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"user_id"`
	AccountID     int64     `json:"account_id"`
	NumberEnc     string    `json:"-"`
	ExpiryEnc     string    `json:"-"`
	CVVHash       string    `json:"-"`
	NumberHMAC    string    `json:"number_hmac"`
	IntegrityHMAC string    `json:"integrity_hmac"`
	MaskedNumber  string    `json:"masked_number,omitempty"`
	PlainNumber   string    `json:"number,omitempty"`
	PlainExpiry   string    `json:"expiry,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type Transaction struct {
	ID            int64     `json:"id"`
	FromAccountID *int64    `json:"from_account_id,omitempty"`
	ToAccountID   *int64    `json:"to_account_id,omitempty"`
	UserID        int64     `json:"user_id"`
	Amount        int64     `json:"amount_kopecks"`
	Type          string    `json:"type"`
	Description   string    `json:"description"`
	CreatedAt     time.Time `json:"created_at"`
}

type Credit struct {
	ID             int64     `json:"id"`
	UserID         int64     `json:"user_id"`
	AccountID      int64     `json:"account_id"`
	Principal      int64     `json:"principal_kopecks"`
	RatePercent    float64   `json:"rate_percent"`
	TermMonths     int       `json:"term_months"`
	MonthlyPayment int64     `json:"monthly_payment_kopecks"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
}

type PaymentSchedule struct {
	ID              int64      `json:"id"`
	CreditID        int64      `json:"credit_id"`
	DueDate         time.Time  `json:"due_date"`
	Amount          int64      `json:"amount_kopecks"`
	PrincipalAmount int64      `json:"principal_amount_kopecks"`
	InterestAmount  int64      `json:"interest_amount_kopecks"`
	PenaltyAmount   int64      `json:"penalty_amount_kopecks"`
	PaidAt          *time.Time `json:"paid_at,omitempty"`
	Status          string     `json:"status"`
}

type MonthlyAnalytics struct {
	Income         int64            `json:"income_kopecks"`
	Expense        int64            `json:"expense_kopecks"`
	Net            int64            `json:"net_kopecks"`
	CreditLoad     int64            `json:"credit_load_kopecks"`
	CreditLoadRate float64          `json:"credit_load_rate"`
	ByType         map[string]int64 `json:"by_type_kopecks"`
}

var emailRE = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
var usernameRE = regexp.MustCompile(`^[a-zA-Z0-9_]{3,32}$`)

func ValidateRegister(email, username, password string) error {
	email = strings.TrimSpace(email)
	username = strings.TrimSpace(username)
	if !emailRE.MatchString(email) {
		return errors.New("email выглядит криво")
	}
	if !usernameRE.MatchString(username) {
		return errors.New("username должен быть 3-32 символа: буквы, цифры или _")
	}
	if len(password) < 8 {
		return errors.New("пароль слишком короткий, нужно минимум 8 символов")
	}
	return nil
}
