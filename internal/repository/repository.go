package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"bank-api/internal/models"
)

var ErrNotFound = errors.New("запись не найдена")
var ErrConflict = errors.New("такая запись уже есть")
var ErrForbidden = errors.New("нет доступа к ресурсу")
var ErrNotEnoughMoney = errors.New("недостаточно денег")

type Repository struct {
	db *sql.DB
}

type PaymentEvent struct {
	UserID    int64
	AccountID int64
	Amount    int64
	Penalty   int64
	Status    string
}

func New(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) CreateUser(ctx context.Context, email, username, passwordHash string) (models.User, error) {
	var u models.User
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO users(email, username, password_hash)
		VALUES ($1, $2, $3)
		RETURNING id, email, username, password_hash, created_at`,
		email, username, passwordHash,
	).Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return u, ErrConflict
		}
		return u, err
	}
	return u, nil
}

func (r *Repository) UserByEmail(ctx context.Context, email string) (models.User, error) {
	var u models.User
	err := r.db.QueryRowContext(ctx, `
		SELECT id, email, username, password_hash, created_at
		FROM users WHERE email = $1`, email,
	).Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (r *Repository) UserByID(ctx context.Context, userID int64) (models.User, error) {
	var u models.User
	err := r.db.QueryRowContext(ctx, `
		SELECT id, email, username, password_hash, created_at
		FROM users WHERE id = $1`, userID,
	).Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (r *Repository) CreateAccount(ctx context.Context, userID int64, number string) (models.Account, error) {
	var a models.Account
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO accounts(user_id, number, balance, currency)
		VALUES ($1, $2, 0, 'RUB')
		RETURNING id, user_id, number, balance, currency, created_at`,
		userID, number,
	).Scan(&a.ID, &a.UserID, &a.Number, &a.Balance, &a.Currency, &a.CreatedAt)
	return a, err
}

func (r *Repository) AccountsByUser(ctx context.Context, userID int64) ([]models.Account, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, user_id, number, balance, currency, created_at
		FROM accounts WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []models.Account
	for rows.Next() {
		var a models.Account
		if err := rows.Scan(&a.ID, &a.UserID, &a.Number, &a.Balance, &a.Currency, &a.CreatedAt); err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

func (r *Repository) AccountByIDForUser(ctx context.Context, accountID, userID int64) (models.Account, error) {
	var a models.Account
	err := r.db.QueryRowContext(ctx, `
		SELECT id, user_id, number, balance, currency, created_at
		FROM accounts WHERE id = $1 AND user_id = $2`, accountID, userID,
	).Scan(&a.ID, &a.UserID, &a.Number, &a.Balance, &a.Currency, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrForbidden
	}
	return a, err
}

func (r *Repository) Deposit(ctx context.Context, userID, accountID, amount int64, description string) (models.Account, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return models.Account{}, err
	}
	defer rollbackQuiet(tx)

	a, err := accountByIDForUserTx(ctx, tx, accountID, userID)
	if err != nil {
		return a, err
	}
	err = tx.QueryRowContext(ctx, `
		UPDATE accounts SET balance = balance + $1 WHERE id = $2
		RETURNING id, user_id, number, balance, currency, created_at`,
		amount, accountID,
	).Scan(&a.ID, &a.UserID, &a.Number, &a.Balance, &a.Currency, &a.CreatedAt)
	if err != nil {
		return a, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO transactions(to_account_id, user_id, amount, type, description)
		VALUES ($1, $2, $3, 'deposit', $4)`, accountID, userID, amount, description); err != nil {
		return a, err
	}
	return a, tx.Commit()
}

func (r *Repository) Transfer(ctx context.Context, userID, fromAccountID, toAccountID, amount int64) error {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer rollbackQuiet(tx)

	var balance int64
	err = tx.QueryRowContext(ctx, `
		SELECT balance FROM accounts
		WHERE id = $1 AND user_id = $2
		FOR UPDATE`, fromAccountID, userID,
	).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if balance < amount {
		return ErrNotEnoughMoney
	}

	var toExists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE id = $1)`, toAccountID).Scan(&toExists); err != nil {
		return err
	}
	if !toExists {
		return ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET balance = balance - $1 WHERE id = $2`, amount, fromAccountID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET balance = balance + $1 WHERE id = $2`, amount, toAccountID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO transactions(from_account_id, to_account_id, user_id, amount, type, description)
		VALUES ($1, $2, $3, $4, 'transfer', 'Перевод между счетами')`,
		fromAccountID, toAccountID, userID, amount); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) CreateCard(ctx context.Context, card models.Card) (models.Card, error) {
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO cards(user_id, account_id, number_enc, expiry_enc, cvv_hash, number_hmac, integrity_hmac, masked_number)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, user_id, account_id, number_enc, expiry_enc, cvv_hash, number_hmac, integrity_hmac, masked_number, created_at`,
		card.UserID, card.AccountID, card.NumberEnc, card.ExpiryEnc, card.CVVHash, card.NumberHMAC, card.IntegrityHMAC, card.MaskedNumber,
	).Scan(&card.ID, &card.UserID, &card.AccountID, &card.NumberEnc, &card.ExpiryEnc, &card.CVVHash, &card.NumberHMAC, &card.IntegrityHMAC, &card.MaskedNumber, &card.CreatedAt)
	return card, err
}

func (r *Repository) CardsByUser(ctx context.Context, userID int64) ([]models.Card, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, user_id, account_id, number_enc, expiry_enc, cvv_hash, number_hmac, integrity_hmac, masked_number, created_at
		FROM cards WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cards []models.Card
	for rows.Next() {
		var c models.Card
		if err := rows.Scan(&c.ID, &c.UserID, &c.AccountID, &c.NumberEnc, &c.ExpiryEnc, &c.CVVHash, &c.NumberHMAC, &c.IntegrityHMAC, &c.MaskedNumber, &c.CreatedAt); err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

func (r *Repository) PayByCard(ctx context.Context, userID, cardID, amount int64, description string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackQuiet(tx)

	var accountID int64
	err = tx.QueryRowContext(ctx, `
		SELECT account_id FROM cards
		WHERE id = $1 AND user_id = $2`, cardID, userID,
	).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}

	var balance int64
	err = tx.QueryRowContext(ctx, `SELECT balance FROM accounts WHERE id = $1 FOR UPDATE`, accountID).Scan(&balance)
	if err != nil {
		return err
	}
	if balance < amount {
		return ErrNotEnoughMoney
	}
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET balance = balance - $1 WHERE id = $2`, amount, accountID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO transactions(from_account_id, user_id, amount, type, description)
		VALUES ($1, $2, $3, 'card_payment', $4)`,
		accountID, userID, amount, description); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) CreateCredit(ctx context.Context, credit models.Credit, schedule []models.PaymentSchedule) (models.Credit, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return credit, err
	}
	defer rollbackQuiet(tx)

	if _, err := accountByIDForUserTx(ctx, tx, credit.AccountID, credit.UserID); err != nil {
		return credit, err
	}

	err = tx.QueryRowContext(ctx, `
		INSERT INTO credits(user_id, account_id, principal, rate_percent, term_months, monthly_payment, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'active')
		RETURNING id, user_id, account_id, principal, rate_percent, term_months, monthly_payment, status, created_at`,
		credit.UserID, credit.AccountID, credit.Principal, credit.RatePercent, credit.TermMonths, credit.MonthlyPayment,
	).Scan(&credit.ID, &credit.UserID, &credit.AccountID, &credit.Principal, &credit.RatePercent, &credit.TermMonths, &credit.MonthlyPayment, &credit.Status, &credit.CreatedAt)
	if err != nil {
		return credit, err
	}

	for _, p := range schedule {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO payment_schedules(credit_id, due_date, amount, principal_amount, interest_amount, penalty_amount, status)
			VALUES ($1, $2, $3, $4, $5, 0, 'pending')`,
			credit.ID, p.DueDate, p.Amount, p.PrincipalAmount, p.InterestAmount); err != nil {
			return credit, err
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET balance = balance + $1 WHERE id = $2`, credit.Principal, credit.AccountID); err != nil {
		return credit, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO transactions(to_account_id, user_id, amount, type, description)
		VALUES ($1, $2, $3, 'credit', 'Зачисление кредита')`,
		credit.AccountID, credit.UserID, credit.Principal); err != nil {
		return credit, err
	}
	return credit, tx.Commit()
}

func (r *Repository) CreditSchedule(ctx context.Context, userID, creditID int64) ([]models.PaymentSchedule, error) {
	var owner int64
	if err := r.db.QueryRowContext(ctx, `SELECT user_id FROM credits WHERE id = $1`, creditID).Scan(&owner); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if owner != userID {
		return nil, ErrForbidden
	}
	return r.scheduleByCredit(ctx, creditID)
}

func (r *Repository) scheduleByCredit(ctx context.Context, creditID int64) ([]models.PaymentSchedule, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, credit_id, due_date, amount, principal_amount, interest_amount, penalty_amount, paid_at, status
		FROM payment_schedules WHERE credit_id = $1 ORDER BY due_date`, creditID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var schedule []models.PaymentSchedule
	for rows.Next() {
		var p models.PaymentSchedule
		if err := rows.Scan(&p.ID, &p.CreditID, &p.DueDate, &p.Amount, &p.PrincipalAmount, &p.InterestAmount, &p.PenaltyAmount, &p.PaidAt, &p.Status); err != nil {
			return nil, err
		}
		schedule = append(schedule, p)
	}
	return schedule, rows.Err()
}

func (r *Repository) MonthlyAnalytics(ctx context.Context, userID int64) (models.MonthlyAnalytics, error) {
	a := models.MonthlyAnalytics{ByType: make(map[string]int64)}
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN type IN ('deposit', 'credit') THEN amount ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN type IN ('transfer', 'card_payment', 'credit_payment') THEN amount ELSE 0 END), 0)
		FROM transactions
		WHERE user_id = $1 AND created_at >= date_trunc('month', now())`, userID,
	).Scan(&a.Income, &a.Expense)
	if err != nil {
		return a, err
	}
	a.Net = a.Income - a.Expense

	rows, err := r.db.QueryContext(ctx, `
		SELECT type, COALESCE(SUM(amount), 0)
		FROM transactions
		WHERE user_id = $1 AND created_at >= date_trunc('month', now())
		GROUP BY type
		ORDER BY type`, userID)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var txType string
		var amount int64
		if err := rows.Scan(&txType, &amount); err != nil {
			return a, err
		}
		a.ByType[txType] = amount
	}
	if err := rows.Err(); err != nil {
		return a, err
	}

	err = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(monthly_payment), 0)
		FROM credits WHERE user_id = $1 AND status = 'active'`, userID,
	).Scan(&a.CreditLoad)
	if err != nil {
		return a, err
	}
	if a.Income > 0 {
		a.CreditLoadRate = float64(a.CreditLoad) / float64(a.Income)
	}
	return a, nil
}

func (r *Repository) PredictBalance(ctx context.Context, userID, accountID int64, days int) (int64, error) {
	a, err := r.AccountByIDForUser(ctx, accountID, userID)
	if err != nil {
		return 0, err
	}
	var planned int64
	err = r.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(ps.amount + ps.penalty_amount), 0)
		FROM payment_schedules ps
		JOIN credits c ON c.id = ps.credit_id
		WHERE c.account_id = $1
		  AND c.user_id = $2
		  AND ps.status = 'pending'
		  AND ps.due_date <= now() + ($3::int * interval '1 day')`,
		accountID, userID, days,
	).Scan(&planned)
	return a.Balance - planned, err
}

func (r *Repository) ChargeDuePayments(ctx context.Context) ([]PaymentEvent, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollbackQuiet(tx)

	rows, err := tx.QueryContext(ctx, `
		SELECT ps.id, ps.credit_id, ps.amount, ps.penalty_amount, c.account_id, c.user_id
		FROM payment_schedules ps
		JOIN credits c ON c.id = ps.credit_id
		WHERE ps.status = 'pending' AND ps.due_date <= now()
		ORDER BY ps.due_date
		FOR UPDATE OF ps`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type duePayment struct {
		id, creditID, amount, penalty, accountID, userID int64
	}
	var due []duePayment
	for rows.Next() {
		var p duePayment
		if err := rows.Scan(&p.id, &p.creditID, &p.amount, &p.penalty, &p.accountID, &p.userID); err != nil {
			return nil, err
		}
		due = append(due, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	var events []PaymentEvent
	for _, p := range due {
		total := p.amount + p.penalty
		var balance int64
		if err := tx.QueryRowContext(ctx, `SELECT balance FROM accounts WHERE id = $1 FOR UPDATE`, p.accountID).Scan(&balance); err != nil {
			return events, err
		}
		if balance >= total {
			if _, err := tx.ExecContext(ctx, `UPDATE accounts SET balance = balance - $1 WHERE id = $2`, total, p.accountID); err != nil {
				return events, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE payment_schedules SET status = 'paid', paid_at = now() WHERE id = $1`, p.id); err != nil {
				return events, err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO transactions(from_account_id, user_id, amount, type, description)
				VALUES ($1, $2, $3, 'credit_payment', 'Автосписание платежа по кредиту')`,
				p.accountID, p.userID, total); err != nil {
				return events, err
			}
			events = append(events, PaymentEvent{UserID: p.userID, AccountID: p.accountID, Amount: total, Status: "paid"})
			continue
		}
		penalty := (p.amount + p.penalty) / 10
		if penalty < 1 {
			penalty = 1
		}
		if _, err := tx.ExecContext(ctx, `UPDATE payment_schedules SET penalty_amount = penalty_amount + $1 WHERE id = $2`, penalty, p.id); err != nil {
			return events, err
		}
		events = append(events, PaymentEvent{UserID: p.userID, AccountID: p.accountID, Penalty: penalty, Status: "penalty"})
	}

	return events, tx.Commit()
}

func accountByIDForUserTx(ctx context.Context, tx *sql.Tx, accountID, userID int64) (models.Account, error) {
	var a models.Account
	err := tx.QueryRowContext(ctx, `
		SELECT id, user_id, number, balance, currency, created_at
		FROM accounts WHERE id = $1 AND user_id = $2`, accountID, userID,
	).Scan(&a.ID, &a.UserID, &a.Number, &a.Balance, &a.Currency, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrForbidden
	}
	return a, err
}

func rollbackQuiet(tx *sql.Tx) {
	_ = tx.Rollback()
}

func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505"
}

func WrapDBError(action string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", action, err)
}
