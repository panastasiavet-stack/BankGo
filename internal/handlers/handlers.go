package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"bank-api/internal/repository"
	"bank-api/internal/service"
)

type Handler struct {
	bank *service.BankService
	log  *logrus.Logger
}

func New(bank *service.BankService, log *logrus.Logger) *Handler {
	return &Handler{bank: bank, log: log}
}

type registerRequest struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type moneyRequest struct {
	AccountID int64 `json:"account_id"`
	Amount    int64 `json:"amount_kopecks"`
}

type transferRequest struct {
	FromAccountID int64 `json:"from_account_id"`
	ToAccountID   int64 `json:"to_account_id"`
	Amount        int64 `json:"amount_kopecks"`
}

type cardRequest struct {
	AccountID int64 `json:"account_id"`
}

type cardPaymentRequest struct {
	CardID   int64  `json:"card_id"`
	Amount   int64  `json:"amount_kopecks"`
	Merchant string `json:"merchant"`
}

type creditRequest struct {
	AccountID  int64 `json:"account_id"`
	Principal  int64 `json:"principal_kopecks"`
	TermMonths int   `json:"term_months"`
}

func (r registerRequest) validate() error {
	if strings.TrimSpace(r.Email) == "" {
		return errors.New("email обязателен")
	}
	if strings.TrimSpace(r.Username) == "" {
		return errors.New("username обязателен")
	}
	if r.Password == "" {
		return errors.New("password обязателен")
	}
	return nil
}

func (r loginRequest) validate() error {
	if strings.TrimSpace(r.Email) == "" || r.Password == "" {
		return errors.New("email и password обязательны")
	}
	return nil
}

func (r moneyRequest) validate() error {
	if r.AccountID <= 0 {
		return errors.New("account_id должен быть положительным числом")
	}
	return validateAmount(r.Amount)
}

func (r transferRequest) validate() error {
	if r.FromAccountID <= 0 || r.ToAccountID <= 0 {
		return errors.New("from_account_id и to_account_id должны быть положительными")
	}
	if r.FromAccountID == r.ToAccountID {
		return errors.New("нельзя переводить на тот же счет")
	}
	return validateAmount(r.Amount)
}

func (r cardRequest) validate() error {
	if r.AccountID <= 0 {
		return errors.New("account_id должен быть положительным числом")
	}
	return nil
}

func (r cardPaymentRequest) validate() error {
	if r.CardID <= 0 {
		return errors.New("card_id должен быть положительным числом")
	}
	if len(strings.TrimSpace(r.Merchant)) > 120 {
		return errors.New("merchant слишком длинный, оставь до 120 символов")
	}
	return validateAmount(r.Amount)
}

func (r creditRequest) validate() error {
	if r.AccountID <= 0 {
		return errors.New("account_id должен быть положительным числом")
	}
	if r.Principal < 10000 {
		return errors.New("principal_kopecks должен быть не меньше 10000")
	}
	if r.TermMonths < 1 || r.TermMonths > 120 {
		return errors.New("term_months должен быть от 1 до 120")
	}
	return nil
}

func validateAmount(amount int64) error {
	if amount <= 0 {
		return errors.New("amount_kopecks должен быть больше нуля")
	}
	if amount > 1_000_000_000_00 {
		return errors.New("amount_kopecks слишком большой для одной операции")
	}
	return nil
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	user, err := h.bank.Register(r.Context(), req.Email, req.Username, req.Password)
	if err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	token, err := h.bank.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		writeError(w, err, http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (h *Handler) CreateAccount(w http.ResponseWriter, r *http.Request) {
	account, err := h.bank.CreateAccount(r.Context(), userID(r))
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, account)
}

func (h *Handler) Accounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.bank.Accounts(r.Context(), userID(r))
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (h *Handler) Deposit(w http.ResponseWriter, r *http.Request) {
	var req moneyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	account, err := h.bank.Deposit(r.Context(), userID(r), req.AccountID, req.Amount)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, account)
}

func (h *Handler) Transfer(w http.ResponseWriter, r *http.Request) {
	var req transferRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	err := h.bank.Transfer(r.Context(), userID(r), req.FromAccountID, req.ToAccountID, req.Amount)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) IssueCard(w http.ResponseWriter, r *http.Request) {
	var req cardRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	card, err := h.bank.IssueCard(r.Context(), userID(r), req.AccountID)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, card)
}

func (h *Handler) Cards(w http.ResponseWriter, r *http.Request) {
	cards, err := h.bank.Cards(r.Context(), userID(r))
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cards)
}

func (h *Handler) PayByCard(w http.ResponseWriter, r *http.Request) {
	var req cardPaymentRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	err := h.bank.PayByCard(r.Context(), userID(r), req.CardID, req.Amount, req.Merchant)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) CreateCredit(w http.ResponseWriter, r *http.Request) {
	var req creditRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	credit, err := h.bank.CreateCredit(r.Context(), userID(r), req.AccountID, req.Principal, req.TermMonths)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, credit)
}

func (h *Handler) CreditSchedule(w http.ResponseWriter, r *http.Request) {
	creditID, err := strconv.ParseInt(mux.Vars(r)["creditId"], 10, 64)
	if err != nil {
		writeErrorText(w, "creditId должен быть числом", http.StatusBadRequest)
		return
	}
	if creditID <= 0 {
		writeErrorText(w, "creditId должен быть положительным числом", http.StatusBadRequest)
		return
	}
	schedule, err := h.bank.CreditSchedule(r.Context(), userID(r), creditID)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, schedule)
}

func (h *Handler) Analytics(w http.ResponseWriter, r *http.Request) {
	analytics, err := h.bank.Analytics(r.Context(), userID(r))
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, analytics)
}

func (h *Handler) PredictBalance(w http.ResponseWriter, r *http.Request) {
	accountID, err := strconv.ParseInt(mux.Vars(r)["accountId"], 10, 64)
	if err != nil {
		writeErrorText(w, "accountId должен быть числом", http.StatusBadRequest)
		return
	}
	if accountID <= 0 {
		writeErrorText(w, "accountId должен быть положительным числом", http.StatusBadRequest)
		return
	}
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil {
		writeErrorText(w, "query-параметр days обязателен и должен быть числом", http.StatusBadRequest)
		return
	}
	balance, err := h.bank.PredictBalance(r.Context(), userID(r), accountID, days)
	if err != nil {
		writeRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"predicted_balance_kopecks": balance})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeErrorText(w, "JSON не распарсился, проверь тело запроса", http.StatusBadRequest)
		return false
	}
	return true
}

func writeRepoError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrForbidden):
		writeError(w, err, http.StatusForbidden)
	case errors.Is(err, repository.ErrNotFound):
		writeError(w, err, http.StatusNotFound)
	case errors.Is(err, repository.ErrConflict):
		writeError(w, err, http.StatusConflict)
	case errors.Is(err, repository.ErrNotEnoughMoney):
		writeError(w, err, http.StatusBadRequest)
	default:
		writeError(w, err, http.StatusBadRequest)
	}
}

func writeError(w http.ResponseWriter, err error, status int) {
	writeErrorText(w, err.Error(), status)
}

func writeErrorText(w http.ResponseWriter, message string, status int) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
