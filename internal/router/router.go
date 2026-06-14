package router

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"bank-api/internal/config"
	"bank-api/internal/handlers"
	"bank-api/internal/service"
)

func New(h *handlers.Handler, bank *service.BankService, cfg config.Config) http.Handler {
	r := mux.NewRouter()
	r.Use(loggingMiddleware)

	r.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}).Methods(http.MethodGet)
	r.HandleFunc("/register", h.Register).Methods(http.MethodPost)
	r.HandleFunc("/login", h.Login).Methods(http.MethodPost)

	auth := r.PathPrefix("/").Subrouter()
	auth.Use(authMiddleware(bank))
	auth.HandleFunc("/accounts", h.CreateAccount).Methods(http.MethodPost)
	auth.HandleFunc("/accounts", h.Accounts).Methods(http.MethodGet)
	auth.HandleFunc("/accounts/deposit", h.Deposit).Methods(http.MethodPost)
	auth.HandleFunc("/accounts/{accountId}/predict", h.PredictBalance).Methods(http.MethodGet)
	auth.HandleFunc("/cards", h.IssueCard).Methods(http.MethodPost)
	auth.HandleFunc("/cards", h.Cards).Methods(http.MethodGet)
	auth.HandleFunc("/cards/pay", h.PayByCard).Methods(http.MethodPost)
	auth.HandleFunc("/transfer", h.Transfer).Methods(http.MethodPost)
	auth.HandleFunc("/credits", h.CreateCredit).Methods(http.MethodPost)
	auth.HandleFunc("/credits/{creditId}/schedule", h.CreditSchedule).Methods(http.MethodGet)
	auth.HandleFunc("/analytics", h.Analytics).Methods(http.MethodGet)

	return r
}

func authMiddleware(bank *service.BankService) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("Authorization")
			if header == "" {
				http.Error(w, "Authorization header required", http.StatusUnauthorized)
				return
			}
			token := strings.TrimPrefix(header, "Bearer ")
			if token == header {
				http.Error(w, "Bearer token required", http.StatusUnauthorized)
				return
			}
			userID, err := bank.ParseJWT(token)
			if err != nil {
				http.Error(w, "Invalid token", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(handlers.WithUserID(r.Context(), userID)))
		})
	}
}

func loggingMiddleware(next http.Handler) http.Handler {
	log := logrus.StandardLogger()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		log.WithFields(logrus.Fields{"method": r.Method, "path": r.URL.Path}).Debug("http request")
	})
}
